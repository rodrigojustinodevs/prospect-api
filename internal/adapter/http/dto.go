package http

import (
	"time"

	"github.com/chowpet/prospect-api/internal/adapter/geojson"
	"github.com/chowpet/prospect-api/internal/domain"
)

// DTOs espelham chowpet-contracts/openapi/prospect-api.yaml.

type zonaInput struct {
	Nome     string          `json:"nome"`
	Cidade   string          `json:"cidade"`
	Poligono geojson.Polygon `json:"poligono"`
}

type zonaDTO struct {
	ID       string          `json:"id"`
	Nome     string          `json:"nome"`
	Cidade   string          `json:"cidade"`
	Poligono geojson.Polygon `json:"poligono"`
	AreaKm2  float64         `json:"area_km2"`
	CriadaEm time.Time       `json:"criada_em"`
}

func toZonaDTO(z domain.Zona) zonaDTO {
	return zonaDTO{z.ID, z.Nome, z.Cidade, geojson.FromPolygon(z.Poligono), z.AreaKm2, z.CriadaEm}
}

type buscaDTO struct {
	ID            string     `json:"id"`
	ZonaID        string     `json:"zona_id"`
	Categoria     string     `json:"categoria"`
	Status        string     `json:"status"`
	CelulasTotal  int        `json:"celulas_total"`
	CelulasFeitas int        `json:"celulas_feitas"`
	LeadsNovos    int        `json:"leads_novos"`
	Erro          string     `json:"erro,omitempty"`
	CriadaEm      time.Time  `json:"criada_em"`
	ConcluidaEm   *time.Time `json:"concluida_em,omitempty"`
}

func toBuscaDTO(b domain.Busca) buscaDTO {
	return buscaDTO{b.ID, b.ZonaID, string(b.Categoria), string(b.Status), b.CelulasTotal,
		b.CelulasFeitas, b.LeadsNovos, b.Erro, b.CriadaEm, b.ConcluidaEm}
}

type leadDTO struct {
	ID              string         `json:"id"`
	Tipo            string         `json:"tipo"`
	Origem          string         `json:"origem"`
	Etapa           string         `json:"etapa"`
	Nome            string         `json:"nome"`
	Categoria       string         `json:"categoria,omitempty"`
	Telefone        string         `json:"telefone,omitempty"`
	WaID            string         `json:"wa_id,omitempty"`
	Site            string         `json:"site,omitempty"`
	Endereco        string         `json:"endereco,omitempty"`
	PlaceID         string         `json:"place_id,omitempty"`
	Local           *geojson.Point `json:"local,omitempty"`
	ZonaID          string         `json:"zona_id,omitempty"`
	Avaliacao       *float64       `json:"avaliacao,omitempty"`
	TotalAvaliacoes *int           `json:"total_avaliacoes,omitempty"`
	Notas           string         `json:"notas,omitempty"`
	EnriquecidoEm   *time.Time     `json:"enriquecido_em,omitempty"`
	OptInMarketing  *bool          `json:"opt_in_marketing,omitempty"`
	OptInEm         *time.Time     `json:"opt_in_em,omitempty"`
	CriadoEm        time.Time      `json:"criado_em"`
	AtualizadoEm    time.Time      `json:"atualizado_em"`
}

func toLeadDTO(l domain.Lead) leadDTO {
	d := leadDTO{
		ID: l.ID, Tipo: string(l.Tipo), Origem: string(l.Origem), Etapa: string(l.Etapa), Nome: l.Nome,
		Categoria: string(l.Categoria), Telefone: l.Telefone, WaID: l.WaID, Site: l.Site, Endereco: l.Endereco,
		PlaceID: l.PlaceID, ZonaID: l.ZonaID, Avaliacao: l.Avaliacao, TotalAvaliacoes: l.TotalAvaliacoes,
		Notas: l.Notas, EnriquecidoEm: l.EnriquecidoEm, CriadoEm: l.CriadoEm, AtualizadoEm: l.AtualizadoEm,
		OptInMarketing: l.OptInMarketing, OptInEm: l.OptInEm,
	}
	if l.Local != nil {
		p := geojson.FromPoint(*l.Local)
		d.Local = &p
	}
	return d
}

type leadInput struct {
	Tipo      string `json:"tipo"`
	Nome      string `json:"nome"`
	Telefone  string `json:"telefone"`
	Categoria string `json:"categoria"`
	Endereco  string `json:"endereco"`
	ZonaID    string `json:"zona_id"`
	Notas     string `json:"notas"`
}

type leadPatch struct {
	Etapa          *domain.Etapa `json:"etapa"`
	Notas          *string       `json:"notas"`
	OptInMarketing *bool         `json:"opt_in_marketing"`
	Nome           *string       `json:"nome"`
	Telefone       *string       `json:"telefone"`
	Categoria      *string       `json:"categoria"`
	Endereco       *string       `json:"endereco"`
	Site           *string       `json:"site"`
	ZonaID         *string       `json:"zona_id"`
}
