//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"

	"github.com/chowpet/prospect-api/internal/domain"
)

// make test-integration  (sobe postgis via docker compose -f docker-compose.test.yml)
func TestIntegration_ZonaELeads(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Pool.Exec(ctx, `TRUNCATE zonas, leads, buscas, eventos_processados CASCADE`)

	poly := domain.Polygon{{{-38.505, -3.745}, {-38.485, -3.745}, {-38.485, -3.725}, {-38.505, -3.725}, {-38.505, -3.745}}}
	z, _ := domain.NovaZona("Aldeota", "Fortaleza", poly)
	zr := &ZonaRepo{DB: db}
	if err := zr.Create(ctx, z); err != nil {
		t.Fatal(err)
	}
	if z.AreaKm2 < 4.5 || z.AreaKm2 > 5.2 {
		t.Fatalf("area PostGIS = %f", z.AreaKm2)
	}

	lr := &LeadRepo{DB: db}
	l := &domain.Lead{Tipo: domain.TipoB2B, Origem: domain.OrigemGooglePlaces, Etapa: domain.EtapaNovo,
		Nome: "Pet A", PlaceID: "p1", ZonaID: z.ID, Local: &domain.Point{Lng: -38.49, Lat: -3.73}}
	created, err := lr.UpsertPlace(ctx, l)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	_ = l.MoverPara(domain.EtapaContatado)
	if err := lr.Update(ctx, l); err != nil {
		t.Fatal(err)
	}
	again := &domain.Lead{Tipo: domain.TipoB2B, Origem: domain.OrigemGooglePlaces, Etapa: domain.EtapaNovo,
		Nome: "Pet A (novo nome)", PlaceID: "p1", ZonaID: z.ID}
	created, err = lr.UpsertPlace(ctx, again)
	if err != nil || created || again.Etapa != domain.EtapaContatado {
		t.Fatalf("upsert deve preservar etapa: created=%v etapa=%s err=%v", created, again.Etapa, err)
	}

	pr := &ProcessedRepo{DB: db}
	err = db.Do(ctx, func(ctx context.Context) error {
		first, err := pr.MarkProcessed(ctx, "00000000-0000-0000-0000-000000000001", "lead.capturado")
		if err != nil || !first {
			t.Fatalf("first=%v err=%v", first, err)
		}
		return context.Canceled // força rollback
	})
	if err == nil {
		t.Fatal("esperava erro")
	}
	first, _ := pr.MarkProcessed(ctx, "00000000-0000-0000-0000-000000000001", "lead.capturado")
	if !first {
		t.Fatal("rollback deveria ter desfeito a marcação")
	}
}
