// Package events consome o Redis Stream chowpet.events (contrato em chowpet-contracts).
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/chowpet/prospect-api/internal/usecase"
)

type Handler func(ctx context.Context, e usecase.Envelope) error

type Consumer struct {
	Redis      *redis.Client
	Stream     string // chowpet.events
	Group      string // prospect-api
	Name       string // hostname do container
	DLQ        string // chowpet.events.dlq
	MaxDeliver int64  // após N entregas sem sucesso → DLQ
	ClaimIdle  time.Duration
	Batch      int64
	Handle     Handler
	Log        *slog.Logger
}

func (c *Consumer) ensureGroup(ctx context.Context) error {
	err := c.Redis.XGroupCreateMkStream(ctx, c.Stream, c.Group, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return err
	}
	return nil
}

// Run bloqueia até ctx ser cancelado.
func (c *Consumer) Run(ctx context.Context) error {
	if err := c.ensureGroup(ctx); err != nil {
		return fmt.Errorf("xgroup create: %w", err)
	}
	claimTick := time.NewTicker(c.ClaimIdle)
	defer claimTick.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-claimTick.C:
			c.reclaim(ctx)
		default:
		}
		res, err := c.Redis.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: c.Group, Consumer: c.Name, Streams: []string{c.Stream, ">"},
			Count: c.Batch, Block: 5 * time.Second,
		}).Result()
		if errors.Is(err, redis.Nil) || errors.Is(err, context.Canceled) {
			continue
		}
		if err != nil {
			c.Log.Error("events: xreadgroup", "err", err)
			time.Sleep(time.Second)
			continue
		}
		for _, s := range res {
			for _, m := range s.Messages {
				c.handle(ctx, m, 1)
			}
		}
	}
}

// reclaim pega mensagens pendentes de consumidores mortos/falhas e reprocessa (ou manda à DLQ).
func (c *Consumer) reclaim(ctx context.Context) {
	pend, err := c.Redis.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: c.Stream, Group: c.Group, Idle: c.ClaimIdle, Start: "-", End: "+", Count: c.Batch,
	}).Result()
	if err != nil || len(pend) == 0 {
		return
	}
	ids := make([]string, 0, len(pend))
	deliveries := make(map[string]int64, len(pend))
	for _, p := range pend {
		ids = append(ids, p.ID)
		deliveries[p.ID] = p.RetryCount
	}
	msgs, err := c.Redis.XClaim(ctx, &redis.XClaimArgs{
		Stream: c.Stream, Group: c.Group, Consumer: c.Name, MinIdle: c.ClaimIdle, Messages: ids,
	}).Result()
	if err != nil {
		c.Log.Error("events: xclaim", "err", err)
		return
	}
	for _, m := range msgs {
		c.handle(ctx, m, deliveries[m.ID]+1)
	}
}

func (c *Consumer) handle(ctx context.Context, m redis.XMessage, delivery int64) {
	raw, _ := m.Values["event"].(string)
	var e usecase.Envelope
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		c.deadLetter(ctx, m, "json: "+err.Error())
		return
	}
	log := c.Log.With("msg_id", m.ID, "event_id", e.ID, "type", e.Type, "delivery", delivery)

	err := c.Handle(ctx, e)
	switch {
	case err == nil:
		c.ack(ctx, m.ID)
	case errors.Is(err, usecase.ErrEventoInvalido):
		log.Warn("events: inválido → DLQ", "err", err)
		c.deadLetter(ctx, m, err.Error())
	case delivery >= c.MaxDeliver:
		log.Error("events: tentativas esgotadas → DLQ", "err", err)
		c.deadLetter(ctx, m, err.Error())
	default:
		// Sem ACK: fica pendente e volta via reclaim após ClaimIdle.
		log.Error("events: falha, será reprocessado", "err", err)
	}
}

func (c *Consumer) ack(ctx context.Context, id string) {
	if err := c.Redis.XAck(ctx, c.Stream, c.Group, id).Err(); err != nil {
		c.Log.Error("events: xack", "msg_id", id, "err", err)
	}
}

func (c *Consumer) deadLetter(ctx context.Context, m redis.XMessage, reason string) {
	err := c.Redis.XAdd(ctx, &redis.XAddArgs{
		Stream: c.DLQ, MaxLen: 10_000, Approx: true,
		Values: map[string]any{"event": m.Values["event"], "reason": reason, "original_id": m.ID},
	}).Err()
	if err != nil {
		c.Log.Error("events: dlq xadd", "msg_id", m.ID, "err", err)
		return // não dá ACK se não conseguiu guardar na DLQ
	}
	c.ack(ctx, m.ID)
}
