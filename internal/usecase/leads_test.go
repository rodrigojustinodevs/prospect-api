package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
)

func TestCriarLead_RecusaDuplicado(t *testing.T) {
	ctx := context.Background()
	ls := newMemLeads()
	uc := &Leads{Repo: ls, Queue: &memQueue{}, Clock: fixedClock{time.Now()}}

	l, err := uc.Criar(ctx, domain.NovoLeadInput{Tipo: domain.TipoB2B, Nome: "Pet Feliz", Telefone: "(85) 3224-1000", Categoria: domain.CatPetShop})
	if err != nil || l.ID == "" {
		t.Fatalf("criar: %+v %v", l, err)
	}
	// Mesmo número em outro formato → conflito.
	if _, err := uc.Criar(ctx, domain.NovoLeadInput{Tipo: domain.TipoB2B, Nome: "Outro", Telefone: "+55 85 3224-1000"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("telefone duplicado: %v", err)
	}
	// B2C cujo wa_id já veio do WhatsApp (evento) → conflito.
	_ = ls.UpsertWaID(ctx, &domain.Lead{Tipo: domain.TipoB2C, WaID: "5585999990000", Nome: "Ana"})
	if _, err := uc.Criar(ctx, domain.NovoLeadInput{Tipo: domain.TipoB2C, Nome: "Ana", Telefone: "85 99999-0000"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("wa_id duplicado: %v", err)
	}
	if _, err := uc.Criar(ctx, domain.NovoLeadInput{Tipo: domain.TipoB2B, Nome: "X"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("validação: %v", err)
	}
}
