package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

type BuscaConfig struct {
	CellSizeM   float64 // tamanho inicial da célula (m)
	MaxDepth    int     // subdivisões quando a fonte satura
	Concurrency int     // células em paralelo
}

func DefaultBuscaConfig() BuscaConfig {
	return BuscaConfig{CellSizeM: 1500, MaxDepth: 3, Concurrency: 4}
}

type Buscas struct {
	Zonas  port.ZonaRepository
	Buscas port.BuscaRepository
	Leads  port.LeadRepository
	Fonte  port.FonteProspeccao
	Queue  port.JobQueue
	Clock  port.Clock
	Cfg    BuscaConfig
	Log    *slog.Logger
}

// Iniciar cria a busca e a enfileira.
func (uc *Buscas) Iniciar(ctx context.Context, zonaID string, cat domain.Categoria) (*domain.Busca, error) {
	if !cat.Valid() {
		return nil, &domain.ValidationError{Field: "categoria", Reason: "desconhecida"}
	}
	if _, err := uc.Zonas.Get(ctx, zonaID); err != nil {
		return nil, err
	}
	b := &domain.Busca{ZonaID: zonaID, Categoria: cat, Status: domain.BuscaPendente}
	if err := uc.Buscas.Create(ctx, b); err != nil {
		return nil, err
	}
	if err := uc.Queue.EnqueueBusca(ctx, b.ID); err != nil {
		return nil, fmt.Errorf("enqueue busca: %w", err)
	}
	return b, nil
}

func (uc *Buscas) Obter(ctx context.Context, id string) (*domain.Busca, error) {
	return uc.Buscas.Get(ctx, id)
}

// Executar roda no worker. Idempotente: reexecutar só faz upserts.
func (uc *Buscas) Executar(ctx context.Context, buscaID string) (err error) {
	b, err := uc.Buscas.Get(ctx, buscaID)
	if err != nil {
		return err
	}
	if b.Status == domain.BuscaConcluida {
		return nil
	}
	z, err := uc.Zonas.Get(ctx, b.ZonaID)
	if err != nil {
		return err
	}

	cells := domain.GridCells(z.Poligono, uc.Cfg.CellSizeM)
	b.Status, b.CelulasTotal, b.CelulasFeitas, b.LeadsNovos, b.Erro = domain.BuscaExecutando, len(cells), 0, 0, ""
	if err := uc.Buscas.Update(ctx, b); err != nil {
		return err
	}

	defer func() {
		final, gerr := uc.Buscas.Get(context.WithoutCancel(ctx), buscaID)
		if gerr != nil {
			uc.Log.Error("busca: reload final", "busca_id", buscaID, "err", gerr)
			return
		}
		now := uc.Clock.Now()
		final.ConcluidaEm = &now
		if err != nil {
			final.Status, final.Erro = domain.BuscaFalhou, err.Error()
		} else {
			final.Status = domain.BuscaConcluida
		}
		if uerr := uc.Buscas.Update(context.WithoutCancel(ctx), final); uerr != nil {
			uc.Log.Error("busca: update final", "busca_id", buscaID, "err", uerr)
		}
	}()

	run := &buscaRun{uc: uc, zona: z, busca: b, query: b.Categoria.Query()}
	g, gctx := newGroup(ctx, uc.Cfg.Concurrency)
	for _, c := range cells {
		g.Go(func() error {
			novos, err := run.cell(gctx, c, 0)
			if err != nil {
				return err
			}
			return uc.Buscas.IncrementProgress(gctx, buscaID, 1, novos)
		})
	}
	return g.Wait()
}

type buscaRun struct {
	uc    *Buscas
	zona  *domain.Zona
	busca *domain.Busca
	query string
	seen  sync.Map // place_id → struct{}: células vizinhas retornam o mesmo lugar
}

func (r *buscaRun) cell(ctx context.Context, c domain.BBox, depth int) (int, error) {
	results, saturated, err := r.uc.Fonte.Buscar(ctx, r.query, c)
	if err != nil {
		return 0, fmt.Errorf("fonte.buscar: %w", err)
	}
	if saturated && depth < r.uc.Cfg.MaxDepth {
		total := 0
		for _, sub := range c.Subdivide() {
			if !sub.Intersects(r.zona.Poligono) {
				continue
			}
			n, err := r.cell(ctx, sub, depth+1)
			if err != nil {
				return total, err
			}
			total += n
		}
		return total, nil
	}
	if saturated {
		r.uc.Log.Warn("busca: célula saturada na profundidade máxima", "busca_id", r.busca.ID, "cell", c)
	}

	novos := 0
	for _, p := range results {
		if p.Status == "CLOSED_PERMANENTLY" || !r.zona.Poligono.Contains(p.Local) {
			continue
		}
		if _, dup := r.seen.LoadOrStore(p.PlaceID, struct{}{}); dup {
			continue
		}
		loc := p.Local
		l := &domain.Lead{
			Tipo:      domain.TipoB2B,
			Origem:    domain.OrigemGooglePlaces,
			Etapa:     domain.EtapaNovo,
			Nome:      p.Nome,
			Categoria: r.busca.Categoria,
			Endereco:  p.Endereco,
			PlaceID:   p.PlaceID,
			Local:     &loc,
			ZonaID:    r.zona.ID,
		}
		created, err := r.uc.Leads.UpsertPlace(ctx, l)
		if err != nil {
			return novos, fmt.Errorf("upsert lead %s: %w", p.PlaceID, err)
		}
		if created {
			novos++
		}
	}
	return novos, nil
}
