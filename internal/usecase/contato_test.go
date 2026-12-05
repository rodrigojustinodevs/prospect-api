package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
)

const leadUUID = "7b0c1a52-9d1e-4f6a-8c2b-3e5d6f7a8b9c"

func newContato(l domain.Lead) (*Leads, *memLeads, *memAgent) {
	ls := newMemLeads()
	l.ID = leadUUID
	ls.byID[l.ID] = &l
	ag := &memAgent{}
	clock := fixedClock{time.Date(2026, 11, 28, 2, 0, 0, 0, time.UTC)} // 27/11 em BRT
	return &Leads{Repo: ls, Clock: clock, Agent: ag}, ls, ag
}

func TestSolicitarContatoAgente_PublicaEMove(t *testing.T) {
	uc, ls, ag := newContato(domain.Lead{
		Tipo: domain.TipoB2B, Etapa: domain.EtapaNovo, Nome: "Pet Feliz", Telefone: "+5585999990000",
		Categoria: domain.CatPetShop,
	})
	l, err := uc.SolicitarContatoAgente(context.Background(), leadUUID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Etapa != domain.EtapaContatado || !strings.HasPrefix(l.Notas, "27/11/2026: 1º contato pedido à Charlote") {
		t.Fatalf("lead: etapa=%s notas=%q", l.Etapa, l.Notas)
	}
	if len(ag.cmds) != 1 || ag.cmds[0].WaID != "5585999990000" || ag.cmds[0].Nome != "Pet Feliz" || ag.cmds[0].Categoria != domain.CatPetShop {
		t.Fatalf("comando: %+v", ag.cmds)
	}
	if got, _ := ls.Get(context.Background(), leadUUID); got.Etapa != domain.EtapaContatado {
		t.Fatal("não persistiu")
	}
	// Segundo clique: já está contatado, não publica de novo.
	if _, err := uc.SolicitarContatoAgente(context.Background(), leadUUID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("2º pedido: %v", err)
	}
	if len(ag.cmds) != 1 {
		t.Fatal("publicou duas vezes")
	}
}

func TestSolicitarContatoAgente_FalhaNoRedisDesfaz(t *testing.T) {
	uc, ls, ag := newContato(domain.Lead{Tipo: domain.TipoB2B, Etapa: domain.EtapaNovo, Nome: "X", Telefone: "+558532241000"})
	ag.err = errors.New("redis fora")
	if _, err := uc.SolicitarContatoAgente(context.Background(), leadUUID); err == nil {
		t.Fatal("esperava erro")
	}
	if got, _ := ls.Get(context.Background(), leadUUID); got.Etapa != domain.EtapaNovo || got.Notas != "" {
		t.Fatalf("rollback: %+v", got)
	}
}

func TestSolicitarContatoAgente_B2CSemOptin(t *testing.T) {
	uc, _, ag := newContato(domain.Lead{Tipo: domain.TipoB2C, Etapa: domain.EtapaNovo, Nome: "Ana", WaID: "5585999990000"})
	if _, err := uc.SolicitarContatoAgente(context.Background(), leadUUID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("esperava validação, got %v", err)
	}
	if len(ag.cmds) != 0 {
		t.Fatal("não deveria publicar")
	}
}

func TestEventos_ContatoResultado(t *testing.T) {
	uc, ls := newEventos()
	ctx := context.Background()
	t0 := time.Date(2026, 11, 28, 13, 0, 0, 0, time.UTC)
	ls.byID[leadUUID] = &domain.Lead{ID: leadUUID, Tipo: domain.TipoB2B, Etapa: domain.EtapaContatado, Notas: "antiga"}

	ok := env("r1", "lead.contato_resultado", t0, map[string]any{"lead_id": leadUUID, "enviado": true, "template": "chowpet_parceria_b2b"})
	if err := uc.Processar(ctx, ok); err != nil {
		t.Fatal(err)
	}
	l, _ := ls.Get(ctx, leadUUID)
	if l.Etapa != domain.EtapaContatado || l.Notas != "28/11/2026: Charlote enviou o 1º contato (template chowpet_parceria_b2b)\nantiga" {
		t.Fatalf("enviado: etapa=%s notas=%q", l.Etapa, l.Notas)
	}

	falha := env("r2", "lead.contato_resultado", t0, map[string]any{"lead_id": leadUUID, "enviado": false, "motivo": "número sem WhatsApp"})
	if err := uc.Processar(ctx, falha); err != nil {
		t.Fatal(err)
	}
	l, _ = ls.Get(ctx, leadUUID)
	if l.Etapa != domain.EtapaNovo || !strings.HasPrefix(l.Notas, "28/11/2026: Charlote NÃO conseguiu enviar o 1º contato: número sem WhatsApp") {
		t.Fatalf("falha: etapa=%s notas=%q", l.Etapa, l.Notas)
	}

	for _, d := range []map[string]any{{"lead_id": "x", "enviado": true}, {"lead_id": leadUUID}, {"lead_id": "00000000-0000-0000-0000-000000000000", "enviado": true}} {
		if err := uc.Processar(ctx, env("bad"+time.Now().String(), "lead.contato_resultado", t0, d)); !errors.Is(err, ErrEventoInvalido) {
			t.Errorf("%v: esperava inválido, got %v", d, err)
		}
	}
}

func TestAtualizar_OptInManualLiberaContato(t *testing.T) {
	uc, _, ag := newContato(domain.Lead{Tipo: domain.TipoB2C, Etapa: domain.EtapaNovo, Nome: "Ana", WaID: "5585999990000"})
	ctx := context.Background()
	sim := true
	l, err := uc.Atualizar(ctx, leadUUID, AtualizarLeadInput{OptInMarketing: &sim})
	if err != nil {
		t.Fatal(err)
	}
	if l.OptInMarketing == nil || !*l.OptInMarketing || l.OptInEm == nil || !strings.Contains(l.Notas, "opt-in registrado no painel (cliente autorizou") {
		t.Fatalf("opt-in: %+v", l)
	}
	if _, err := uc.SolicitarContatoAgente(ctx, leadUUID); err != nil || len(ag.cmds) != 1 {
		t.Fatalf("contato depois do opt-in: err=%v cmds=%d", err, len(ag.cmds))
	}
}

func TestAtualizar_OptInSoB2C(t *testing.T) {
	uc, _, _ := newContato(domain.Lead{Tipo: domain.TipoB2B, Etapa: domain.EtapaNovo, Nome: "X", Telefone: "+558532241000"})
	sim := true
	if _, err := uc.Atualizar(context.Background(), leadUUID, AtualizarLeadInput{OptInMarketing: &sim}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("b2b: %v", err)
	}
}

func TestAtualizar_EdicaoRecusaTelefoneDeOutroLead(t *testing.T) {
	uc, ls, _ := newContato(domain.Lead{Tipo: domain.TipoB2C, Etapa: domain.EtapaNovo, Nome: "Ana", Telefone: "+5585999990000", WaID: "5585999990000"})
	ls.byID["outro"] = &domain.Lead{ID: "outro", Tipo: domain.TipoB2B, Nome: "Pet X", Telefone: "+5585988887777"}
	ctx := context.Background()
	tel := "(85) 98888-7777"
	if _, err := uc.Atualizar(ctx, leadUUID, AtualizarLeadInput{Edicao: domain.EdicaoLead{Telefone: &tel}}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("esperava conflito, got %v", err)
	}
	mesmo, nome := "85 99999-0000", "Ana Paula"
	l, err := uc.Atualizar(ctx, leadUUID, AtualizarLeadInput{Edicao: domain.EdicaoLead{Telefone: &mesmo, Nome: &nome}})
	if err != nil || l.Nome != "Ana Paula" {
		t.Fatalf("o próprio telefone não é conflito: %v", err)
	}
}

func TestEventos_ContatoResultadoJanela24h(t *testing.T) {
	uc, ls := newEventos()
	ls.byID[leadUUID] = &domain.Lead{ID: leadUUID, Tipo: domain.TipoB2C, Etapa: domain.EtapaContatado}
	e := env("j1", "lead.contato_resultado", time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC),
		map[string]any{"lead_id": leadUUID, "enviado": true, "template": "chowpet_contato_b2c", "canal": "janela_24h"})
	if err := uc.Processar(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	l, _ := ls.Get(context.Background(), leadUUID)
	if l.Notas != "29/11/2026: Charlote enviou o 1º contato (mensagem livre: o contato tinha escrito nas últimas 24h)" {
		t.Fatalf("notas = %q", l.Notas)
	}
}
