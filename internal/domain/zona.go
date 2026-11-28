package domain

import (
	"strings"
	"time"
)

// MaxAreaZonaKm2 limita o custo de uma busca (nº de células ∝ área).
const MaxAreaZonaKm2 = 60.0

type Zona struct {
	ID       string
	Nome     string
	Cidade   string
	Poligono Polygon
	AreaKm2  float64
	CriadaEm time.Time
}

func NovaZona(nome, cidade string, poly Polygon) (*Zona, error) {
	nome, cidade = strings.TrimSpace(nome), strings.TrimSpace(cidade)
	if len(nome) < 2 || len(nome) > 120 {
		return nil, invalid("nome", "entre 2 e 120 caracteres")
	}
	if cidade == "" {
		return nil, invalid("cidade", "obrigatória")
	}
	if err := poly.Validate(); err != nil {
		return nil, err
	}
	area := poly.AreaKm2()
	if area > MaxAreaZonaKm2 {
		return nil, invalid("poligono", "área acima do limite; divida em bairros menores")
	}
	return &Zona{Nome: nome, Cidade: cidade, Poligono: poly, AreaKm2: area}, nil
}

type StatusBusca string

const (
	BuscaPendente   StatusBusca = "pendente"
	BuscaExecutando StatusBusca = "executando"
	BuscaConcluida  StatusBusca = "concluida"
	BuscaFalhou     StatusBusca = "falhou"
)

type Busca struct {
	ID            string
	ZonaID        string
	Categoria     Categoria
	Status        StatusBusca
	CelulasTotal  int
	CelulasFeitas int
	LeadsNovos    int
	Erro          string
	CriadaEm      time.Time
	ConcluidaEm   *time.Time
}
