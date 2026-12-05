package events

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/chowpet/prospect-api/internal/port"
	"github.com/chowpet/prospect-api/internal/usecase"
)

// Publisher publica comandos para o agent no stream chowpet.agent (contrato em chowpet-contracts).
type Publisher struct {
	Redis  *redis.Client
	Stream string // chowpet.agent
}

func (p *Publisher) SolicitarContato(ctx context.Context, c port.ContatoSolicitado) error {
	data := map[string]any{"lead_id": c.LeadID, "tipo": c.Tipo, "wa_id": c.WaID, "nome": c.Nome}
	if c.Categoria != "" {
		data["categoria"] = c.Categoria
	}
	return p.publish(ctx, "lead.contato_solicitado", data)
}

func (p *Publisher) publish(ctx context.Context, tipo string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	env, err := json.Marshal(usecase.Envelope{
		ID: uuid.NewString(), Type: tipo, Version: 1, OccurredAt: time.Now().UTC(),
		Source: "prospect-api", Data: raw,
	})
	if err != nil {
		return err
	}
	return p.Redis.XAdd(ctx, &redis.XAddArgs{
		Stream: p.Stream, MaxLen: 100_000, Approx: true, Values: map[string]any{"event": string(env)},
	}).Err()
}

var _ port.AgentCommands = (*Publisher)(nil)
