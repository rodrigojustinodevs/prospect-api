package usecase

import (
	"context"
	"fmt"
	"strings"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

type Leads struct {
	Repo  port.LeadRepository
	Fonte port.FonteProspeccao
	Queue port.JobQueue
	Clock port.Clock
}

func (uc *Leads) Listar(ctx context.Context, f port.LeadFilter) ([]domain.Lead, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	if f.Etapa != "" && !f.Etapa.Valid() {
		return nil, &domain.ValidationError{Field: "etapa", Reason: "desconhecida"}
	}
	if f.Tipo != "" && f.Tipo != domain.TipoB2B && f.Tipo != domain.TipoB2C {
		return nil, &domain.ValidationError{Field: "tipo", Reason: "desconhecido"}
	}
	return uc.Repo.List(ctx, f)
}

type AtualizarLeadInput struct {
	Etapa *domain.Etapa
	Notas *string
}

func (uc *Leads) Atualizar(ctx context.Context, id string, in AtualizarLeadInput) (*domain.Lead, error) {
	l, err := uc.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Etapa != nil {
		if err := l.MoverPara(*in.Etapa); err != nil {
			return nil, err
		}
	}
	if in.Notas != nil {
		n := strings.TrimSpace(*in.Notas)
		if len(n) > 2000 {
			return nil, &domain.ValidationError{Field: "notas", Reason: "máximo 2000 caracteres"}
		}
		l.Notas = n
	}
	if err := uc.Repo.Update(ctx, l); err != nil {
		return nil, err
	}
	return l, nil
}

// SolicitarEnriquecimento enfileira o Place Details (SKU caro) só para leads B2B com place_id.
func (uc *Leads) SolicitarEnriquecimento(ctx context.Context, id string) error {
	l, err := uc.Repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if l.PlaceID == "" {
		return &domain.ValidationError{Field: "lead", Reason: "sem place_id para enriquecer"}
	}
	return uc.Queue.EnqueueEnriquecer(ctx, id)
}

// Enriquecer roda no worker.
func (uc *Leads) Enriquecer(ctx context.Context, id string) error {
	l, err := uc.Repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if l.EnriquecidoEm != nil || l.PlaceID == "" {
		return nil
	}
	d, err := uc.Fonte.Detalhes(ctx, l.PlaceID)
	if err != nil {
		return fmt.Errorf("fonte.detalhes: %w", err)
	}
	l.Telefone = domain.NormalizarTelefoneBR(d.Telefone)
	l.Site = d.Site
	l.Avaliacao = d.Avaliacao
	l.TotalAvaliacoes = d.TotalAvaliacoes
	now := uc.Clock.Now()
	l.EnriquecidoEm = &now
	return uc.Repo.Update(ctx, l)
}
