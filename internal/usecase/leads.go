package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

type Leads struct {
	Repo  port.LeadRepository
	Fonte port.FonteProspeccao
	Queue port.JobQueue
	Clock port.Clock
	Agent port.AgentCommands
}

// brt: fuso das datas escritas nas notas (Brasil sem horário de verão desde 2019; a imagem não tem tzdata).
var brt = time.FixedZone("BRT", -3*3600)

func dataNota(t time.Time) string { return t.In(brt).Format("02/01/2006") }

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

// Criar cadastra um lead manualmente. Recusa telefone (ou wa_id, em B2C) já cadastrado.
func (uc *Leads) Criar(ctx context.Context, in domain.NovoLeadInput) (*domain.Lead, error) {
	l, err := domain.NovoLeadManual(in)
	if err != nil {
		return nil, err
	}
	if dup, err := uc.Repo.FindByTelefone(ctx, l.Telefone); err == nil {
		return nil, fmt.Errorf("%w: telefone já cadastrado no lead %s (%s)", domain.ErrConflict, dup.ID, dup.Nome)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if l.WaID != "" {
		if dup, err := uc.Repo.GetByWaID(ctx, l.WaID); err == nil {
			return nil, fmt.Errorf("%w: WhatsApp já cadastrado no lead %s (%s)", domain.ErrConflict, dup.ID, dup.Nome)
		} else if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}
	if err := uc.Repo.Create(ctx, l); err != nil {
		return nil, err
	}
	return l, nil
}

type AtualizarLeadInput struct {
	Etapa          *domain.Etapa
	Notas          *string
	OptInMarketing *bool // registro manual no painel (B2C): o cliente autorizou/recusou mensagens
	Edicao         domain.EdicaoLead
}

func (uc *Leads) Atualizar(ctx context.Context, id string, in AtualizarLeadInput) (*domain.Lead, error) {
	l, err := uc.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	telAntes := l.Telefone
	if err := l.Editar(in.Edicao); err != nil {
		return nil, err
	}
	if l.Telefone != "" && l.Telefone != telAntes {
		if err := uc.telefoneLivre(ctx, l); err != nil {
			return nil, err
		}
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
	if in.OptInMarketing != nil {
		if l.Tipo != domain.TipoB2C {
			return nil, &domain.ValidationError{Field: "opt_in_marketing", Reason: "só para leads b2c"}
		}
		agora := uc.Clock.Now()
		aceito := *in.OptInMarketing
		l.OptInMarketing, l.OptInEm = &aceito, &agora
		acao := "autorizou"
		if !aceito {
			acao = "recusou"
		}
		l.AnotarNoTopo(dataNota(agora) + ": opt-in registrado no painel (cliente " + acao + " receber mensagens)")
	}
	if err := uc.Repo.Update(ctx, l); err != nil {
		return nil, err
	}
	return l, nil
}

// telefoneLivre recusa telefone (ou wa_id, em B2C) que já pertence a outro lead.
func (uc *Leads) telefoneLivre(ctx context.Context, l *domain.Lead) error {
	if dup, err := uc.Repo.FindByTelefone(ctx, l.Telefone); err == nil && dup.ID != l.ID {
		return fmt.Errorf("%w: telefone já cadastrado no lead %s (%s)", domain.ErrConflict, dup.ID, dup.Nome)
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if l.WaID != "" {
		if dup, err := uc.Repo.GetByWaID(ctx, l.WaID); err == nil && dup.ID != l.ID {
			return fmt.Errorf("%w: WhatsApp já cadastrado no lead %s (%s)", domain.ErrConflict, dup.ID, dup.Nome)
		} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	return nil
}

// SolicitarContatoAgente move o lead para "contatado" e pede para a Charlote iniciar a conversa.
// Publica só depois do commit: o agent responde em milissegundos e o worker precisa enxergar a etapa
// já gravada ao aplicar lead.contato_resultado. Se o Redis falhar, desfaz a mudança.
func (uc *Leads) SolicitarContatoAgente(ctx context.Context, id string) (*domain.Lead, error) {
	if uc.Agent == nil {
		return nil, errors.New("agent não configurado")
	}
	l, err := uc.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	antes := *l
	if err := l.SolicitarContatoAgente(); err != nil {
		return nil, err
	}
	l.AnotarNoTopo(dataNota(uc.Clock.Now()) + ": 1º contato pedido à Charlote")
	if err := uc.Repo.Update(ctx, l); err != nil {
		return nil, err
	}
	err = uc.Agent.SolicitarContato(ctx, port.ContatoSolicitado{
		LeadID: l.ID, Tipo: l.Tipo, WaID: l.WaIDContato(), Nome: l.Nome, Categoria: l.Categoria,
	})
	if err != nil {
		if rbErr := uc.Repo.Update(context.WithoutCancel(ctx), &antes); rbErr != nil {
			return nil, fmt.Errorf("publicar lead.contato_solicitado: %w (e ao desfazer: %v)", err, rbErr)
		}
		return nil, fmt.Errorf("publicar lead.contato_solicitado: %w", err)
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
