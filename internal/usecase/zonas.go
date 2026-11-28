// Package usecase orquestra domínio + portas. Sem HTTP, SQL ou SDKs aqui.
package usecase

import (
	"context"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

type Zonas struct {
	Repo port.ZonaRepository
}

func (uc *Zonas) Criar(ctx context.Context, nome, cidade string, poly domain.Polygon) (*domain.Zona, error) {
	z, err := domain.NovaZona(nome, cidade, poly)
	if err != nil {
		return nil, err
	}
	if err := uc.Repo.Create(ctx, z); err != nil {
		return nil, err
	}
	return z, nil
}

func (uc *Zonas) Listar(ctx context.Context) ([]domain.Zona, error) { return uc.Repo.List(ctx) }
