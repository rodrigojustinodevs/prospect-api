package postgres

import (
	"context"

	"github.com/chowpet/prospect-api/internal/domain"
)

type BuscaRepo struct{ DB *DB }

func (r *BuscaRepo) Create(ctx context.Context, b *domain.Busca) error {
	return mapErr(r.DB.q(ctx).QueryRow(ctx, `
		INSERT INTO buscas (zona_id, categoria, status) VALUES ($1, $2, $3)
		RETURNING id, criada_em`, b.ZonaID, b.Categoria, b.Status,
	).Scan(&b.ID, &b.CriadaEm))
}

func (r *BuscaRepo) Get(ctx context.Context, id string) (*domain.Busca, error) {
	var b domain.Busca
	err := r.DB.q(ctx).QueryRow(ctx, `
		SELECT id, zona_id, categoria, status, celulas_total, celulas_feitas, leads_novos, erro, criada_em, concluida_em
		FROM buscas WHERE id = $1`, id,
	).Scan(&b.ID, &b.ZonaID, &b.Categoria, &b.Status, &b.CelulasTotal, &b.CelulasFeitas,
		&b.LeadsNovos, &b.Erro, &b.CriadaEm, &b.ConcluidaEm)
	if err != nil {
		return nil, mapErr(err)
	}
	return &b, nil
}

func (r *BuscaRepo) Update(ctx context.Context, b *domain.Busca) error {
	tag, err := r.DB.q(ctx).Exec(ctx, `
		UPDATE buscas SET status = $2, celulas_total = $3, celulas_feitas = $4, leads_novos = $5,
		       erro = $6, concluida_em = $7
		WHERE id = $1`,
		b.ID, b.Status, b.CelulasTotal, b.CelulasFeitas, b.LeadsNovos, b.Erro, b.ConcluidaEm)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// IncrementProgress é atômico: várias goroutines do worker chamam em paralelo.
func (r *BuscaRepo) IncrementProgress(ctx context.Context, id string, celulas, leadsNovos int) error {
	_, err := r.DB.q(ctx).Exec(ctx, `
		UPDATE buscas SET celulas_feitas = celulas_feitas + $2, leads_novos = leads_novos + $3
		WHERE id = $1`, id, celulas, leadsNovos)
	return mapErr(err)
}
