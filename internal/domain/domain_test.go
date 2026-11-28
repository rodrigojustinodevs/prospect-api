package domain

import (
	"errors"
	"math"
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
	b2c.Converter()
	b2c.Converter()
	if b2c.Etapa != EtapaRecorrente {
		t.Fatalf("2ª compra → recorrente, got %s", b2c.Etapa)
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
