package domain

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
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
	OrigemManual             Origem = "manual" // cadastrado à mão no painel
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
		OrigemInstagramDM, OrigemSite, OrigemQRCode, OrigemOrganico, OrigemManual:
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
		EtapaNovo:        {EtapaContatado, EtapaQualificado, EtapaCarrinho, EtapaComprador},
		EtapaContatado:   {EtapaQualificado, EtapaCarrinho, EtapaComprador, EtapaNovo},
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

// WaIDContato é o número para o WhatsApp (E.164 sem o +): wa_id em B2C, senão o telefone.
func (l *Lead) WaIDContato() string {
	if l.WaID != "" {
		return l.WaID
	}
	return strings.TrimPrefix(l.Telefone, "+")
}

// SolicitarContatoAgente aplica as regras para a Charlote iniciar a conversa e move para "contatado".
// B2C só com opt-in de marketing registrado (LGPD e política do WhatsApp para mensagens iniciadas pela empresa).
func (l *Lead) SolicitarContatoAgente() error {
	if l.Etapa != EtapaNovo {
		return invalid("etapa", "a Charlote só inicia contato com leads em \"novo\" (este está em \""+string(l.Etapa)+"\")")
	}
	if l.WaIDContato() == "" {
		return invalid("telefone", "lead sem telefone/WhatsApp; enriqueça ou cadastre o número antes")
	}
	if l.Tipo == TipoB2C && (l.OptInMarketing == nil || !*l.OptInMarketing) {
		return invalid("opt_in_marketing", "cliente B2C sem opt-in de marketing; a Charlote não pode iniciar a conversa")
	}
	return l.MoverPara(EtapaContatado)
}

// AnotarNoTopo adiciona uma linha no início das notas, respeitando o limite de 2000 caracteres.
func (l *Lead) AnotarNoTopo(linha string) {
	n := linha
	if l.Notas != "" {
		n = linha + "\n" + l.Notas
	}
	if r := []rune(n); len(r) > 2000 {
		n = string(r[:2000])
	}
	l.Notas = n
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

// NovoLeadInput: cadastro manual pelo painel.
type NovoLeadInput struct {
	Tipo      TipoLead
	Nome      string
	Telefone  string
	Categoria Categoria
	Endereco  string
	ZonaID    string
	Notas     string
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NovoLeadManual valida e monta um lead cadastrado à mão (origem manual, etapa novo).
// Telefone é obrigatório: o objetivo do cadastro manual é poder contatar. Em B2C ele vira o wa_id.
func NovoLeadManual(in NovoLeadInput) (*Lead, error) {
	if in.Tipo != TipoB2B && in.Tipo != TipoB2C {
		return nil, invalid("tipo", "deve ser b2b ou b2c")
	}
	nome := strings.TrimSpace(in.Nome)
	if n := utf8.RuneCountInString(nome); n < 2 || n > 120 {
		return nil, invalid("nome", "entre 2 e 120 caracteres")
	}
	tel := NormalizarTelefoneBR(in.Telefone)
	if tel == "" {
		return nil, invalid("telefone", "informe DDD + número (ex.: (85) 99999-0000)")
	}
	if in.Categoria != "" {
		if in.Tipo != TipoB2B {
			return nil, invalid("categoria", "só para leads b2b")
		}
		if !in.Categoria.Valid() {
			return nil, invalid("categoria", "desconhecida")
		}
	}
	endereco := strings.TrimSpace(in.Endereco)
	if utf8.RuneCountInString(endereco) > 300 {
		return nil, invalid("endereco", "máximo 300 caracteres")
	}
	if in.ZonaID != "" && !uuidRe.MatchString(in.ZonaID) {
		return nil, invalid("zona_id", "uuid inválido")
	}
	notas := strings.TrimSpace(in.Notas)
	if utf8.RuneCountInString(notas) > 2000 {
		return nil, invalid("notas", "máximo 2000 caracteres")
	}
	l := &Lead{
		Tipo: in.Tipo, Origem: OrigemManual, Etapa: EtapaNovo, Nome: nome, Telefone: tel,
		Categoria: in.Categoria, Endereco: endereco, ZonaID: in.ZonaID, Notas: notas,
	}
	if in.Tipo == TipoB2C {
		l.WaID = strings.TrimPrefix(tel, "+")
	}
	return l, nil
}

// EdicaoLead: campos editáveis no painel. nil = não mexe; "" limpa (onde permitido).
type EdicaoLead struct {
	Nome      *string
	Telefone  *string
	Categoria *string
	Endereco  *string
	Site      *string
	ZonaID    *string
}

// Editar valida e aplica a edição. Em B2C o telefone é o WhatsApp: muda o wa_id junto e não pode ficar vazio.
func (l *Lead) Editar(e EdicaoLead) error {
	if e.Nome != nil {
		nome := strings.TrimSpace(*e.Nome)
		if n := utf8.RuneCountInString(nome); n < 2 || n > 120 {
			return invalid("nome", "entre 2 e 120 caracteres")
		}
		l.Nome = nome
	}
	if e.Telefone != nil {
		raw := strings.TrimSpace(*e.Telefone)
		tel := NormalizarTelefoneBR(raw)
		switch {
		case raw == "" && l.Tipo == TipoB2C:
			return invalid("telefone", "obrigatório para b2c (é o WhatsApp do cliente)")
		case raw != "" && tel == "":
			return invalid("telefone", "informe DDD + número (ex.: (85) 99999-0000)")
		}
		l.Telefone = tel
		if l.Tipo == TipoB2C {
			l.WaID = strings.TrimPrefix(tel, "+")
		}
	}
	if e.Categoria != nil {
		c := Categoria(strings.TrimSpace(*e.Categoria))
		if c != "" && l.Tipo != TipoB2B {
			return invalid("categoria", "só para leads b2b")
		}
		if c != "" && !c.Valid() {
			return invalid("categoria", "desconhecida")
		}
		l.Categoria = c
	}
	if e.Endereco != nil {
		end := strings.TrimSpace(*e.Endereco)
		if utf8.RuneCountInString(end) > 300 {
			return invalid("endereco", "máximo 300 caracteres")
		}
		l.Endereco = end
	}
	if e.Site != nil {
		site := strings.TrimSpace(*e.Site)
		if site != "" && !strings.Contains(site, "://") {
			site = "https://" + site
		}
		if utf8.RuneCountInString(site) > 300 || (site != "" && !strings.Contains(site, ".")) {
			return invalid("site", "URL inválida")
		}
		l.Site = site
	}
	if e.ZonaID != nil {
		z := strings.TrimSpace(*e.ZonaID)
		if z != "" && !uuidRe.MatchString(z) {
			return invalid("zona_id", "uuid inválido")
		}
		l.ZonaID = z
	}
	return nil
}
