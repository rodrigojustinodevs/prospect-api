package postgres

import (
	"context"

	"github.com/chowpet/prospect-api/internal/adapter/geojson"
	"github.com/chowpet/prospect-api/internal/domain"
)

type ZonaRepo struct{ DB *DB }

func (r *ZonaRepo) Create(ctx context.Context, z *domain.Zona) error {
	gj, err := geojson.MarshalPolygon(z.Poligono)
	if err != nil {
		return err
	}
	err = r.DB.q(ctx).QueryRow(ctx, `
		WITH g AS (SELECT ST_SetSRID(ST_GeomFromGeoJSON($3), 4326) AS geom)
		INSERT INTO zonas (nome, cidade, poligono, area_km2)
		SELECT $1, $2, g.geom, ST_Area(g.geom::geography) / 1e6 FROM g
		RETURNING id, area_km2, criada_em`,
		z.Nome, z.Cidade, gj,
	).Scan(&z.ID, &z.AreaKm2, &z.CriadaEm)
	return mapErr(err)
}

const zonaCols = `id, nome, cidade, ST_AsGeoJSON(poligono), area_km2, criada_em`

func scanZona(row interface{ Scan(...any) error }) (*domain.Zona, error) {
	var z domain.Zona
	var gj string
	if err := row.Scan(&z.ID, &z.Nome, &z.Cidade, &gj, &z.AreaKm2, &z.CriadaEm); err != nil {
		return nil, mapErr(err)
	}
	p, err := geojson.UnmarshalPolygon(gj)
	if err != nil {
		return nil, err
	}
	z.Poligono = p
	return &z, nil
}

func (r *ZonaRepo) Get(ctx context.Context, id string) (*domain.Zona, error) {
	return scanZona(r.DB.q(ctx).QueryRow(ctx, `SELECT `+zonaCols+` FROM zonas WHERE id = $1`, id))
}

func (r *ZonaRepo) List(ctx context.Context) ([]domain.Zona, error) {
	rows, err := r.DB.q(ctx).Query(ctx, `SELECT `+zonaCols+` FROM zonas ORDER BY cidade, nome`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []domain.Zona{}
	for rows.Next() {
		z, err := scanZona(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *z)
	}
	return out, rows.Err()
}
