package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
)

func env(id, typ string, at time.Time, data any) Envelope {
	b, _ := json.Marshal(data)
	return Envelope{ID: id, Type: typ, Version: 1, OccurredAt: at, Source: "agent", Data: b}
}

func newEventos() (*Eventos, *memLeads) {
	ls := newMemLeads()
	return &Eventos{UoW: noTxUoW{}, Processed: &memProcessed{m: map[string]bool{}}, Leads: ls}, ls
}

func TestEventos_FluxoCompletoEIdempotencia(t *testing.T) {
	uc, ls := newEventos()
	ctx := context.Background()
	t0 := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	wa := "5585999990000"

	steps := []Envelope{
		env("e1", "lead.capturado", t0, map[string]any{"wa_id": wa, "origem": "ctwa", "ctwa_clid": "clid1", "ad_id": "ad1", "nome_perfil": "Ana"}),
		env("e2", "lead.qualificado", t0.Add(time.Minute), map[string]any{"wa_id": wa, "cep": "60150-160", "perfil_pet": map[string]any{"especie": "cao", "nome": "Thor", "porte": "grande"}}),
		env("e3", "lead.optin_alterado", t0.Add(2*time.Minute), map[string]any{"wa_id": wa, "aceito": true}),
		env("e4", "lead.convertido", t0.Add(3*time.Minute), map[string]any{"wa_id": wa, "order_id": "1001", "valor_centavos": 28990}),
	}
	for _, e := range steps {
		if err := uc.Processar(ctx, e); err != nil {
			t.Fatalf("%s: %v", e.Type, err)
		}
	}
	// Reentrega do mesmo convertido não pode virar "recorrente".
	if err := uc.Processar(ctx, steps[3]); err != nil {
		t.Fatal(err)
	}
	l, _ := ls.GetByWaID(ctx, wa)
	if l.Etapa != domain.EtapaComprador {
		t.Fatalf("etapa = %s, want comprador", l.Etapa)
	}
	if l.Origem != domain.OrigemCTWA || l.Atribuicao == nil || l.Atribuicao.CtwaClid != "clid1" {
		t.Fatalf("atribuição perdida: %+v", l)
	}
	if l.Nome != "Ana" || l.CEP != "60150160" || l.PerfilPet == nil || l.PerfilPet.Nome != "Thor" {
		t.Fatalf("dados: %+v", l)
	}
	if l.OptInMarketing == nil || !*l.OptInMarketing {
		t.Fatal("optin")
	}

	// Segunda compra (evento novo) → recorrente.
	_ = uc.Processar(ctx, env("e5", "lead.convertido", t0.Add(time.Hour), map[string]any{"wa_id": wa, "order_id": "1002", "valor_centavos": 100}))
	l, _ = ls.GetByWaID(ctx, wa)
	if l.Etapa != domain.EtapaRecorrente {
		t.Fatalf("etapa = %s, want recorrente", l.Etapa)
	}
}

func TestEventos_OptinForaDeOrdem(t *testing.T) {
	uc, ls := newEventos()
	ctx := context.Background()
	wa := "5585988887777"
	t0 := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	_ = uc.Processar(ctx, env("a", "lead.optin_alterado", t0.Add(time.Minute), map[string]any{"wa_id": wa, "aceito": false}))
	_ = uc.Processar(ctx, env("b", "lead.optin_alterado", t0, map[string]any{"wa_id": wa, "aceito": true})) // atrasado
	l, _ := ls.GetByWaID(ctx, wa)
	if l.OptInMarketing == nil || *l.OptInMarketing {
		t.Fatal("opt-out mais recente deve prevalecer")
	}
}

func TestEventos_Invalidos(t *testing.T) {
	uc, _ := newEventos()
	ctx := context.Background()
	cases := []Envelope{
		{ID: "x1", Type: "lead.capturado", Version: 2, Data: []byte(`{}`)},
		{ID: "x2", Type: "pedido.criado", Version: 1, Data: []byte(`{}`)},
		env("x3", "lead.capturado", time.Now(), map[string]any{"wa_id": "abc"}),
		env("x4", "lead.optin_alterado", time.Now(), map[string]any{"wa_id": "5585999990000"}),
	}
	for _, e := range cases {
		if err := uc.Processar(ctx, e); !errors.Is(err, ErrEventoInvalido) {
			t.Errorf("%s: esperava ErrEventoInvalido, got %v", e.ID, err)
		}
	}
}
