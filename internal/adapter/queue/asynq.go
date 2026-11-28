// Package queue implementa port.JobQueue com hibiken/asynq (Redis).
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"

	"github.com/chowpet/prospect-api/internal/port"
)

const (
	TypeBuscaExecutar  = "busca:executar"
	TypeLeadEnriquecer = "lead:enriquecer"

	QueueBuscas     = "buscas"
	QueueEnriquecer = "enriquecer"
)

type payload struct {
	ID string `json:"id"`
}

type Client struct{ C *asynq.Client }

var _ port.JobQueue = (*Client)(nil)

func NewClient(redisOpt asynq.RedisConnOpt) *Client { return &Client{C: asynq.NewClient(redisOpt)} }

func (c *Client) Close() error { return c.C.Close() }

func (c *Client) enqueue(ctx context.Context, typ, queue, id string, opts ...asynq.Option) error {
	b, _ := json.Marshal(payload{ID: id})
	opts = append(opts, asynq.Queue(queue), asynq.TaskID(typ+":"+id))
	_, err := c.C.EnqueueContext(ctx, asynq.NewTask(typ, b), opts...)
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil // já enfileirado/em execução: idempotente
	}
	return err
}

func (c *Client) EnqueueBusca(ctx context.Context, buscaID string) error {
	return c.enqueue(ctx, TypeBuscaExecutar, QueueBuscas, buscaID, asynq.MaxRetry(3), asynq.Timeout(30*time.Minute))
}

func (c *Client) EnqueueEnriquecer(ctx context.Context, leadID string) error {
	return c.enqueue(ctx, TypeLeadEnriquecer, QueueEnriquecer, leadID, asynq.MaxRetry(5), asynq.Timeout(time.Minute))
}

// Handlers liga os tipos de tarefa aos casos de uso.
type Handlers struct {
	ExecutarBusca  func(ctx context.Context, id string) error
	EnriquecerLead func(ctx context.Context, id string) error
}

func (h Handlers) Mux() *asynq.ServeMux {
	mux := asynq.NewServeMux()
	mux.HandleFunc(TypeBuscaExecutar, wrap(h.ExecutarBusca))
	mux.HandleFunc(TypeLeadEnriquecer, wrap(h.EnriquecerLead))
	return mux
}

func wrap(fn func(ctx context.Context, id string) error) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		var p payload
		if err := json.Unmarshal(t.Payload(), &p); err != nil || p.ID == "" {
			return fmt.Errorf("payload inválido: %w", asynq.SkipRetry)
		}
		return fn(ctx, p.ID)
	}
}
