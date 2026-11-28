package domain

import (
	"regexp"
	"strings"
	"time"
)

type (
	TipoLead  string
	Origem    string
	Etapa     string
	Categoria string
)

const (
	TipoB2B TipoLead = "b2b"
	TipoB2C TipoLead = "b2c"
)

const (
	OrigemGooglePlaces       Origem = "google_places"
	OrigemInstagramHashtag   Origem = "instagram_hashtag"
	OrigemInstagramDiscovery Origem = "instagram_discovery"
	OrigemCTWA               Origem = "ctwa"
	OrigemInstagramDM        Origem = "instagram_dm"
	OrigemSite               Origem = "site"
	OrigemQRCode             Origem = "qrcode"
	OrigemOrganico           Origem = "organico"
)

const (
	EtapaNovo        Etapa = "novo"
	EtapaContatado   Etapa = "contatado"
	EtapaQualificado Etapa = "qualificado"
	EtapaCarrinho    Etapa = "carrinho"
	EtapaParceiro    Etapa = "parceiro"
	EtapaComprador   Etapa = "comprador"
	EtapaRecorrente  Etapa = "recorrente"
	EtapaDescartado  Etapa = "descartado"
)

const (
	CatPetShop     Categoria = "pet_shop"
	CatVeterinario Categoria = "veterinario"
	CatBanhoETosa  Categoria = "banho_e_tosa"
	CatHotelPet    Categoria = "hotel_pet"
	CatAdestrador  Categoria = "adestrador"
	CatCondominio  Categoria = "condominio"
)

// Query textual usada nas fontes de busca, por categoria.
var categoriaQuery = map[Categoria]string{
	CatPetShop:     "pet shop",
	CatVeterinario: "clínica veterinária",
	CatBanhoETosa:  "banho e tosa",
	CatHotelPet:    "hotel para cachorro",
	CatAdestrador:  "adestrador de cães",
	CatCondominio:  "condomínio residencial",
}

func (c Categoria) Valid() bool   { _, ok := categoriaQuery[c]; return ok }
func (c Categoria) Query() string { return categoriaQuery[c] }

func (o Origem) Valid() bool {
	switch o {
	case OrigemGooglePlaces, OrigemInstagramHashtag, OrigemInstagramDiscovery, OrigemCTWA,
		OrigemInstagramDM, OrigemSite, OrigemQRCode, OrigemOrganico:
		return true
	}
	return false
}

// Funil: transições permitidas por tipo de lead. Descartar é sempre permitido; reabrir volta a "novo".
var transicoes = map[TipoLead]map[Etapa][]Etapa{
	TipoB2B: {
		EtapaNovo:       {EtapaContatado},
		EtapaContatado:  {EtapaParceiro, EtapaNovo},
		EtapaParceiro:   {EtapaContatado},
		EtapaDescartado: {EtapaNovo},
	},
	TipoB2C: {
		EtapaNovo:        {EtapaQualificado, EtapaCarrinho, EtapaComprador},
		EtapaQualificado: {EtapaCarrinho, EtapaComprador},
		EtapaCarrinho:    {EtapaComprador, EtapaQualificado},
		EtapaComprador:   {EtapaRecorrente},
		EtapaRecorrente:  {},
		EtapaDescartado:  {EtapaNovo},
	},
}

func (e Etapa) Valid() bool {
	switch e {
	case EtapaNovo, EtapaContatado, EtapaQualificado, EtapaCarrinho, EtapaParceiro,
		EtapaComprador, EtapaRecorrente, EtapaDescartado:
		return true
	}
	return false
}

type PerfilPet struct {
	Especie     string   `json:"especie"`
	Nome        string   `json:"nome,omitempty"`
	Porte       string   `json:"porte,omitempty"`
	IdadeAnos   *float64 `json:"idade_anos,omitempty"`
	Necessidade string   `json:"necessidade,omitempty"`
}

type AtribuicaoCTWA struct {
	CtwaClid   string `json:"ctwa_clid,omitempty"`
	AdID       string `json:"ad_id,omitempty"`
	AdHeadline string `json:"ad_headline,omitempty"`
}

type Lead struct {
	ID              string
	Tipo            TipoLead
	Origem          Origem
	Etapa           Etapa
	Nome            string
	Categoria       Categoria // B2B
	Telefone        string    // E.164
	WaID            string    // B2C
	Site            string
	Endereco        string
	PlaceID         string
	Local           *Point
	ZonaID          string
	Avaliacao       *float64
	TotalAvaliacoes *int
	Notas           string
	CEP             string
	PerfilPet       *PerfilPet
	Atribuicao      *AtribuicaoCTWA
	OptInMarketing  *bool
	OptInEm         *time.Time
	EnriquecidoEm   *time.Time
	CriadoEm        time.Time
	AtualizadoEm    time.Time
}

// MoverPara aplica a regra de funil.
func (l *Lead) MoverPara(e Etapa) error {
	if !e.Valid() {
		return invalid("etapa", "desconhecida")
	}
	if e == l.Etapa {
		return nil
	}
	if e == EtapaDescartado {
		l.Etapa = e
		return nil
	}
	for _, next := range transicoes[l.Tipo][l.Etapa] {
		if next == e {
			l.Etapa = e
			return nil
		}
	}
	return invalid("etapa", "transição "+string(l.Etapa)+" → "+string(e)+" não permitida para "+string(l.Tipo))
}

// Converter registra uma compra: primeira vira comprador; seguintes, recorrente.
func (l *Lead) Converter() {
	switch l.Etapa {
	case EtapaComprador, EtapaRecorrente:
		l.Etapa = EtapaRecorrente
	default:
		l.Etapa = EtapaComprador
	}
}

var nonDigit = regexp.MustCompile(`\D`)

// NormalizarTelefoneBR devolve E.164 (+55...) ou "" se não for um número BR plausível.
func NormalizarTelefoneBR(raw string) string {
	d := nonDigit.ReplaceAllString(raw, "")
	d = strings.TrimLeft(d, "0")
	if strings.HasPrefix(d, "55") && (len(d) == 12 || len(d) == 13) {
		return "+" + d
	}
	if len(d) == 10 || len(d) == 11 {
		return "+55" + d
	}
	return ""
}

var cepRe = regexp.MustCompile(`^\d{8}$`)

func NormalizarCEP(raw string) (string, error) {
	d := nonDigit.ReplaceAllString(raw, "")
	if !cepRe.MatchString(d) {
		return "", invalid("cep", "deve ter 8 dígitos")
	}
	return d, nil
}
