package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

// Envelope espelha chowpet-contracts/events/schemas/envelope.schema.json.
type Envelope struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Version    int             `json:"version"`
	OccurredAt time.Time       `json:"occurred_at"`
	Source     string          `json:"source"`
	Data       json.RawMessage `json:"data"`
}

// ErrEventoInvalido: payload que nunca vai passar (vai para DLQ, sem retry).
var ErrEventoInvalido = errors.New("evento inválido")

type Eventos struct {
	UoW       port.UnitOfWork
	Processed port.ProcessedEvents
	Leads     port.LeadRepository
}

func (uc *Eventos) Processar(ctx context.Context, e Envelope) error {
	if e.ID == "" || e.Version != 1 {
		return fmt.Errorf("%w: id vazio ou versão %d não suportada", ErrEventoInvalido, e.Version)
	}
	var handler func(context.Context, Envelope) error
	switch e.Type {
	case "lead.capturado":
		handler = uc.capturado
	case "lead.qualificado":
		handler = uc.qualificado
	case "lead.optin_alterado":
		handler = uc.optin
	case "lead.convertido":
		handler = uc.convertido
	case "lead.contato_resultado":
		handler = uc.contatoResultado
	default:
		return fmt.Errorf("%w: tipo %q", ErrEventoInvalido, e.Type)
	}
	// Marca + aplica na mesma transação: exatamente-uma-vez sobre entrega at-least-once.
	return uc.UoW.Do(ctx, func(ctx context.Context) error {
		first, err := uc.Processed.MarkProcessed(ctx, e.ID, e.Type)
		if err != nil || !first {
			return err
		}
		return handler(ctx, e)
	})
}

func decode[T any](e Envelope) (T, error) {
	var v T
	if err := json.Unmarshal(e.Data, &v); err != nil {
		return v, fmt.Errorf("%w: data: %v", ErrEventoInvalido, err)
	}
	return v, nil
}

func validWaID(s string) bool {
	if len(s) < 10 || len(s) > 15 {
		return false
	}
	return strings.Trim(s, "0123456789") == ""
}

func (uc *Eventos) loadOrNew(ctx context.Context, waID string) (*domain.Lead, error) {
	if !validWaID(waID) {
		return nil, fmt.Errorf("%w: wa_id", ErrEventoInvalido)
	}
	l, err := uc.Leads.GetByWaID(ctx, waID)
	if errors.Is(err, domain.ErrNotFound) {
		return &domain.Lead{
			Tipo:     domain.TipoB2C,
			Origem:   domain.OrigemOrganico,
			Etapa:    domain.EtapaNovo,
			Nome:     "+" + waID,
			WaID:     waID,
			Telefone: "+" + waID,
		}, nil
	}
	return l, err
}

func (uc *Eventos) capturado(ctx context.Context, e Envelope) error {
	d, err := decode[struct {
		WaID       string `json:"wa_id"`
		NomePerfil string `json:"nome_perfil"`
		Origem     string `json:"origem"`
		CtwaClid   string `json:"ctwa_clid"`
		AdID       string `json:"ad_id"`
		AdHeadline string `json:"ad_headline"`
	}](e)
	if err != nil {
		return err
	}
	l, err := uc.loadOrNew(ctx, d.WaID)
	if err != nil {
		return err
	}
	isNew := l.ID == ""
	if o := domain.Origem(d.Origem); isNew && o.Valid() {
		l.Origem = o // first-touch: origem só é definida na criação
	}
	if d.NomePerfil != "" && (isNew || strings.HasPrefix(l.Nome, "+")) {
		l.Nome = d.NomePerfil
	}
	if l.Atribuicao == nil && (d.CtwaClid != "" || d.AdID != "") {
		l.Atribuicao = &domain.AtribuicaoCTWA{CtwaClid: d.CtwaClid, AdID: d.AdID, AdHeadline: d.AdHeadline}
	}
	return uc.Leads.UpsertWaID(ctx, l)
}

func (uc *Eventos) qualificado(ctx context.Context, e Envelope) error {
	d, err := decode[struct {
		WaID      string           `json:"wa_id"`
		CEP       string           `json:"cep"`
		PerfilPet domain.PerfilPet `json:"perfil_pet"`
	}](e)
	if err != nil {
		return err
	}
	l, err := uc.loadOrNew(ctx, d.WaID)
	if err != nil {
		return err
	}
	p := d.PerfilPet
	l.PerfilPet = &p
	if d.CEP != "" {
		if cep, err := domain.NormalizarCEP(d.CEP); err == nil {
			l.CEP = cep
		}
	}
	if l.Etapa == domain.EtapaNovo || l.Etapa == domain.EtapaContatado {
		_ = l.MoverPara(domain.EtapaQualificado)
	}
	return uc.Leads.UpsertWaID(ctx, l)
}

func (uc *Eventos) optin(ctx context.Context, e Envelope) error {
	d, err := decode[struct {
		WaID   string `json:"wa_id"`
		Aceito *bool  `json:"aceito"`
	}](e)
	if err != nil {
		return err
	}
	if d.Aceito == nil {
		return fmt.Errorf("%w: aceito obrigatório", ErrEventoInvalido)
	}
	l, err := uc.loadOrNew(ctx, d.WaID)
	if err != nil {
		return err
	}
	// Eventos fora de ordem: só aplica se for mais recente que o último registrado.
	if l.OptInEm != nil && e.OccurredAt.Before(*l.OptInEm) {
		return nil
	}
	at := e.OccurredAt.UTC()
	l.OptInMarketing, l.OptInEm = d.Aceito, &at
	return uc.Leads.UpsertWaID(ctx, l)
}

func (uc *Eventos) convertido(ctx context.Context, e Envelope) error {
	d, err := decode[struct {
		WaID string `json:"wa_id"`
	}](e)
	if err != nil {
		return err
	}
	l, err := uc.loadOrNew(ctx, d.WaID)
	if err != nil {
		return err
	}
	l.Converter()
	return uc.Leads.UpsertWaID(ctx, l)
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// contatoResultado registra nas notas o resultado do 1º contato feito pela Charlote.
// Se não foi enviado, o lead volta para "novo" para poder ser contatado de novo.
func (uc *Eventos) contatoResultado(ctx context.Context, e Envelope) error {
	d, err := decode[struct {
		LeadID   string `json:"lead_id"`
		Enviado  *bool  `json:"enviado"`
		Template string `json:"template"`
		Canal    string `json:"canal"`
		Motivo   string `json:"motivo"`
	}](e)
	if err != nil {
		return err
	}
	if !uuidRe.MatchString(d.LeadID) || d.Enviado == nil {
		return fmt.Errorf("%w: lead_id e enviado obrigatórios", ErrEventoInvalido)
	}
	l, err := uc.Leads.Get(ctx, d.LeadID)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("%w: lead %s não existe", ErrEventoInvalido, d.LeadID)
	}
	if err != nil {
		return err
	}
	data := dataNota(e.OccurredAt)
	if *d.Enviado {
		nota := data + ": Charlote enviou o 1º contato"
		switch {
		case d.Canal == "janela_24h":
			nota += " (mensagem livre: o contato tinha escrito nas últimas 24h)"
		case d.Template != "":
			nota += " (template " + d.Template + ")"
		}
		l.AnotarNoTopo(nota)
	} else {
		motivo := strings.TrimSpace(d.Motivo)
		if motivo == "" {
			motivo = "motivo não informado"
		}
		l.AnotarNoTopo(data + ": Charlote NÃO conseguiu enviar o 1º contato: " + motivo)
		if l.Etapa == domain.EtapaContatado {
			_ = l.MoverPara(domain.EtapaNovo)
		}
	}
	return uc.Leads.Update(ctx, l)
}
