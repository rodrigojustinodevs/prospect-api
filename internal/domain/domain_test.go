package domain

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// ~2,2 km x 2,2 km na Aldeota (Fortaleza).
var aldeota = Polygon{{
	{-38.505, -3.745}, {-38.485, -3.745}, {-38.485, -3.725}, {-38.505, -3.725}, {-38.505, -3.745},
}}

func TestPolygonContains(t *testing.T) {
	if !aldeota.Contains(Point{-38.495, -3.735}) {
		t.Fatal("centro deveria estar dentro")
	}
	if aldeota.Contains(Point{-38.47, -3.735}) {
		t.Fatal("ponto a leste deveria estar fora")
	}
	withHole := Polygon{aldeota[0], {{-38.498, -3.738}, {-38.492, -3.738}, {-38.492, -3.732}, {-38.498, -3.732}, {-38.498, -3.738}}}
	if withHole.Contains(Point{-38.495, -3.735}) {
		t.Fatal("ponto no buraco deveria estar fora")
	}
}

func TestAreaKm2(t *testing.T) {
	got := aldeota.AreaKm2()
	if math.Abs(got-4.9) > 0.2 { // 0,02° ≈ 2,22 km
		t.Fatalf("área = %.3f km², esperado ~4.9", got)
	}
}

func TestGridCellsCobreSoOQueIntersecta(t *testing.T) {
	tri := Polygon{{{-38.505, -3.745}, {-38.485, -3.745}, {-38.505, -3.725}, {-38.505, -3.745}}}
	full := GridCells(aldeota, 500)
	half := GridCells(tri, 500)
	if len(full) < 16 || len(full) > 30 {
		t.Fatalf("quadrado: %d células", len(full))
	}
	if len(half) >= len(full) {
		t.Fatalf("triângulo deveria ter menos células: %d vs %d", len(half), len(full))
	}
	for _, c := range half {
		if !c.Intersects(tri) {
			t.Fatal("célula não intersecta")
		}
	}
}

func TestIntersectsPorAresta(t *testing.T) {
	// Faixa fina cruzando a célula sem vértice dentro e sem canto da célula dentro do polígono.
	cell := BBox{Min: Point{0, 0}, Max: Point{1, 1}}
	strip := Polygon{{{-1, 0.4}, {2, 0.4}, {2, 0.6}, {-1, 0.6}, {-1, 0.4}}}
	if !cell.Intersects(strip) {
		t.Fatal("deveria intersectar pela aresta")
	}
}

func TestNovaZonaValida(t *testing.T) {
	if _, err := NovaZona("Aldeota", "Fortaleza", aldeota); err != nil {
		t.Fatal(err)
	}
	aberto := Polygon{aldeota[0][:4]}
	if _, err := NovaZona("X", "Fortaleza", aberto); !errors.Is(err, ErrValidation) {
		t.Fatalf("polígono aberto: %v", err)
	}
	grande := Polygon{{{-38.7, -3.9}, {-38.4, -3.9}, {-38.4, -3.6}, {-38.7, -3.6}, {-38.7, -3.9}}}
	if _, err := NovaZona("Fortaleza toda", "Fortaleza", grande); !errors.Is(err, ErrValidation) {
		t.Fatalf("área grande: %v", err)
	}
}

func TestFunil(t *testing.T) {
	b2b := &Lead{Tipo: TipoB2B, Etapa: EtapaNovo}
	if err := b2b.MoverPara(EtapaComprador); !errors.Is(err, ErrValidation) {
		t.Fatal("b2b não vira comprador direto")
	}
	for _, e := range []Etapa{EtapaContatado, EtapaParceiro} {
		if err := b2b.MoverPara(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := b2b.MoverPara(EtapaDescartado); err != nil {
		t.Fatal("descartar é sempre permitido")
	}
	b2c := &Lead{Tipo: TipoB2C, Etapa: EtapaNovo}
	for _, e := range []Etapa{EtapaContatado, EtapaQualificado} {
		if err := b2c.MoverPara(e); err != nil {
			t.Fatalf("b2c → %s: %v", e, err)
		}
	}
	b2c.Converter()
	b2c.Converter()
	if b2c.Etapa != EtapaRecorrente {
		t.Fatalf("2ª compra → recorrente, got %s", b2c.Etapa)
	}
}

func TestSolicitarContatoAgente(t *testing.T) {
	sim, nao := true, false
	cases := []struct {
		nome string
		lead Lead
		ok   bool
	}{
		{"b2b com telefone", Lead{Tipo: TipoB2B, Etapa: EtapaNovo, Telefone: "+558532241000"}, true},
		{"b2b sem telefone", Lead{Tipo: TipoB2B, Etapa: EtapaNovo}, false},
		{"b2b já contatado", Lead{Tipo: TipoB2B, Etapa: EtapaContatado, Telefone: "+558532241000"}, false},
		{"b2c com opt-in", Lead{Tipo: TipoB2C, Etapa: EtapaNovo, WaID: "5585999990000", OptInMarketing: &sim}, true},
		{"b2c opt-in recusado", Lead{Tipo: TipoB2C, Etapa: EtapaNovo, WaID: "5585999990000", OptInMarketing: &nao}, false},
		{"b2c sem opt-in", Lead{Tipo: TipoB2C, Etapa: EtapaNovo, WaID: "5585999990000"}, false},
	}
	for _, c := range cases {
		l := c.lead
		err := l.SolicitarContatoAgente()
		if c.ok && (err != nil || l.Etapa != EtapaContatado) {
			t.Errorf("%s: esperava contatado, got etapa=%s err=%v", c.nome, l.Etapa, err)
		}
		if !c.ok && !errors.Is(err, ErrValidation) {
			t.Errorf("%s: esperava erro de validação, got %v", c.nome, err)
		}
	}
	if got := (&Lead{Telefone: "+558532241000"}).WaIDContato(); got != "558532241000" {
		t.Errorf("WaIDContato = %q", got)
	}
}

func TestAnotarNoTopo(t *testing.T) {
	l := &Lead{Notas: "antiga"}
	l.AnotarNoTopo("nova")
	if l.Notas != "nova\nantiga" {
		t.Fatalf("notas = %q", l.Notas)
	}
	l.Notas = strings.Repeat("x", 2000)
	l.AnotarNoTopo("nova")
	if n := len([]rune(l.Notas)); n != 2000 || !strings.HasPrefix(l.Notas, "nova\n") {
		t.Fatalf("limite: len=%d", n)
	}
}

func TestNormalizarTelefoneBR(t *testing.T) {
	cases := map[string]string{
		"(85) 99999-0000":  "+5585999990000",
		"+55 85 3224-1000": "+558532241000",
		"085 3224 1000":    "+558532241000",
		"5585999990000":    "+5585999990000",
		"123":              "",
	}
	for in, want := range cases {
		if got := NormalizarTelefoneBR(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestNovoLeadManual(t *testing.T) {
	l, err := NovoLeadManual(NovoLeadInput{Tipo: TipoB2B, Nome: "  Pet Feliz ", Telefone: "(85) 3224-1000", Categoria: CatPetShop})
	if err != nil {
		t.Fatal(err)
	}
	if l.Nome != "Pet Feliz" || l.Telefone != "+558532241000" || l.Origem != OrigemManual || l.Etapa != EtapaNovo || l.WaID != "" {
		t.Fatalf("b2b: %+v", l)
	}
	c, err := NovoLeadManual(NovoLeadInput{Tipo: TipoB2C, Nome: "Ana", Telefone: "85 99999-0000"})
	if err != nil || c.WaID != "5585999990000" || c.Telefone != "+5585999990000" {
		t.Fatalf("b2c: %+v %v", c, err)
	}
	// Limite em caracteres, não bytes: 120 "ã" é válido.
	if _, err := NovoLeadManual(NovoLeadInput{Tipo: TipoB2B, Nome: strings.Repeat("ã", 120), Telefone: "85999990000"}); err != nil {
		t.Fatalf("nome acentuado: %v", err)
	}
	invalidos := map[string]NovoLeadInput{
		"tipo":      {Tipo: "x", Nome: "Ana", Telefone: "85999990000"},
		"nome":      {Tipo: TipoB2B, Nome: "A", Telefone: "85999990000"},
		"telefone":  {Tipo: TipoB2B, Nome: "Ana", Telefone: "123"},
		"categoria": {Tipo: TipoB2C, Nome: "Ana", Telefone: "85999990000", Categoria: CatPetShop},
		"cat. desc": {Tipo: TipoB2B, Nome: "Ana", Telefone: "85999990000", Categoria: "padaria"},
		"zona_id":   {Tipo: TipoB2B, Nome: "Ana", Telefone: "85999990000", ZonaID: "abc"},
		"notas":     {Tipo: TipoB2B, Nome: "Ana", Telefone: "85999990000", Notas: strings.Repeat("a", 2001)},
	}
	for nome, in := range invalidos {
		if _, err := NovoLeadManual(in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: esperava ErrValidation, got %v", nome, err)
		}
	}
}

func TestEditarLead(t *testing.T) {
	s := func(v string) *string { return &v }
	b2b := &Lead{Tipo: TipoB2B, Nome: "Antigo", Telefone: "+558532241000", Categoria: CatPetShop}
	err := b2b.Editar(EdicaoLead{Nome: s("  Pet Feliz  "), Telefone: s("(85) 99999-0000"), Categoria: s("veterinario"),
		Site: s("petfeliz.com.br"), Endereco: s("Rua A, 1")})
	if err != nil {
		t.Fatal(err)
	}
	if b2b.Nome != "Pet Feliz" || b2b.Telefone != "+5585999990000" || b2b.WaID != "" || b2b.Categoria != CatVeterinario ||
		b2b.Site != "https://petfeliz.com.br" || b2b.Endereco != "Rua A, 1" {
		t.Fatalf("b2b: %+v", b2b)
	}
	if err := b2b.Editar(EdicaoLead{Telefone: s(""), Categoria: s("")}); err != nil || b2b.Telefone != "" || b2b.Categoria != "" {
		t.Fatalf("b2b limpar: %v %+v", err, b2b)
	}
	b2c := &Lead{Tipo: TipoB2C, Nome: "Ana", Telefone: "+5585999990000", WaID: "5585999990000"}
	if err := b2c.Editar(EdicaoLead{Telefone: s("85 98888-7777")}); err != nil || b2c.WaID != "5585988887777" {
		t.Fatalf("b2c wa_id: %v %+v", err, b2c)
	}
	for nome, e := range map[string]EdicaoLead{
		"nome curto":     {Nome: s("A")},
		"telefone ruim":  {Telefone: s("123")},
		"b2c sem tel":    {Telefone: s("")},
		"categoria b2c":  {Categoria: s("pet_shop")},
		"zona inválida":  {ZonaID: s("x")},
		"site sem ponto": {Site: s("abc")},
	} {
		if err := b2c.Editar(e); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: esperava validação, got %v", nome, err)
		}
	}
}
