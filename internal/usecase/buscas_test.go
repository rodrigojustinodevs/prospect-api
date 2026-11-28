package usecase

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

func pt(lng, lat float64) domain.Point { return domain.Point{Lng: lng, Lat: lat} }

var zonaPoly = domain.Polygon{{
	pt(-38.505, -3.745), pt(-38.485, -3.745), pt(-38.485, -3.725), pt(-38.505, -3.725), pt(-38.505, -3.745),
}}

func setup(f *fakeFonte) (*Buscas, *memBuscas, *memLeads, string) {
	zonas := &memZonas{m: map[string]*domain.Zona{}}
	z, _ := domain.NovaZona("Aldeota", "Fortaleza", zonaPoly)
	_ = zonas.Create(context.Background(), z)
	bs := &memBuscas{m: map[string]domain.Busca{}}
	ls := newMemLeads()
	uc := &Buscas{
		Zonas: zonas, Buscas: bs, Leads: ls, Fonte: f, Queue: &memQueue{},
		Clock: fixedClock{time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)},
		Cfg:   BuscaConfig{CellSizeM: 1000, MaxDepth: 3, Concurrency: 3}, Log: discard,
	}
	return uc, bs, ls, z.ID
}

func TestExecutarBusca_FiltraDeduplicaESubdivide(t *testing.T) {
	var places []port.PlaceResult
	// 30 pet shops concentrados num quarteirão (força saturação com cap=5).
	for i := range 30 {
		places = append(places, port.PlaceResult{
			PlaceID: fmt.Sprintf("p%d", i), Nome: fmt.Sprintf("Pet %d", i), Status: "OPERATIONAL",
			Local: domain.Point{Lng: -38.4990 + float64(i%6)*0.0006, Lat: -3.7390 + float64(i/6)*0.0006},
		})
	}
	places = append(places,
		port.PlaceResult{PlaceID: "fora", Local: domain.Point{Lng: -38.47, Lat: -3.735}, Status: "OPERATIONAL"},
		port.PlaceResult{PlaceID: "fechado", Local: domain.Point{Lng: -38.495, Lat: -3.730}, Status: "CLOSED_PERMANENTLY"},
	)
	f := &fakeFonte{places: places, cap: 5}
	uc, bs, ls, zonaID := setup(f)

	b, err := uc.Iniciar(context.Background(), zonaID, domain.CatPetShop)
	if err != nil {
		t.Fatal(err)
	}
	if err := uc.Executar(context.Background(), b.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := bs.Get(context.Background(), b.ID)
	if got.Status != domain.BuscaConcluida || got.ConcluidaEm == nil {
		t.Fatalf("status = %s", got.Status)
	}
	if got.CelulasFeitas != got.CelulasTotal || got.CelulasTotal == 0 {
		t.Fatalf("progresso %d/%d", got.CelulasFeitas, got.CelulasTotal)
	}
	if _, ok := ls.byPlace["fora"]; ok {
		t.Fatal("lugar fora do polígono foi salvo")
	}
	if _, ok := ls.byPlace["fechado"]; ok {
		t.Fatal("lugar fechado foi salvo")
	}
	if got.LeadsNovos != len(ls.byID) || got.LeadsNovos < 25 {
		t.Fatalf("leads novos = %d (salvos %d); subdivisão deveria recuperar a maioria dos 30", got.LeadsNovos, len(ls.byID))
	}
	if f.calls <= got.CelulasTotal {
		t.Fatal("esperava chamadas extras por subdivisão")
	}

	// Reexecução (retry do worker) não duplica.
	got.Status = domain.BuscaExecutando
	_ = bs.Update(context.Background(), got)
	before := len(ls.byID)
	if err := uc.Executar(context.Background(), b.ID); err != nil {
		t.Fatal(err)
	}
	again, _ := bs.Get(context.Background(), b.ID)
	if len(ls.byID) != before || again.LeadsNovos != 0 {
		t.Fatalf("retry criou leads: %d → %d (novos=%d)", before, len(ls.byID), again.LeadsNovos)
	}
}

func TestExecutarBusca_FalhaMarcaStatus(t *testing.T) {
	f := &fakeFonte{err: errors.New("quota")}
	uc, bs, _, zonaID := setup(f)
	b, _ := uc.Iniciar(context.Background(), zonaID, domain.CatVeterinario)
	if err := uc.Executar(context.Background(), b.ID); err == nil {
		t.Fatal("esperava erro")
	}
	got, _ := bs.Get(context.Background(), b.ID)
	if got.Status != domain.BuscaFalhou || got.Erro == "" {
		t.Fatalf("status=%s erro=%q", got.Status, got.Erro)
	}
}

func TestIniciarBusca_Validacoes(t *testing.T) {
	uc, _, _, zonaID := setup(&fakeFonte{})
	if _, err := uc.Iniciar(context.Background(), zonaID, "padaria"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("categoria inválida: %v", err)
	}
	if _, err := uc.Iniciar(context.Background(), "nao-existe", domain.CatPetShop); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("zona inexistente: %v", err)
	}
}

func TestEnriquecer(t *testing.T) {
	ls := newMemLeads()
	l := &domain.Lead{Tipo: domain.TipoB2B, Etapa: domain.EtapaNovo, PlaceID: "p1"}
	_, _ = ls.UpsertPlace(context.Background(), l)
	q := &memQueue{}
	uc := &Leads{Repo: ls, Fonte: &fakeFonte{}, Queue: q, Clock: fixedClock{time.Now()}}
	if err := uc.SolicitarEnriquecimento(context.Background(), l.ID); err != nil || len(q.enriquecer) != 1 {
		t.Fatalf("enqueue: %v %v", err, q.enriquecer)
	}
	if err := uc.Enriquecer(context.Background(), l.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := ls.Get(context.Background(), l.ID)
	if got.Telefone != "+558532241000" || got.EnriquecidoEm == nil || got.Avaliacao == nil {
		t.Fatalf("lead não enriquecido: %+v", got)
	}
}
