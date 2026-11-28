package domain

import "math"

// Point em graus decimais (WGS84).
type Point struct {
	Lng float64
	Lat float64
}

// Polygon: o primeiro anel é o externo; os demais são buracos. Anéis fechados (primeiro == último).
type Polygon [][]Point

// BBox retangular em graus.
type BBox struct {
	Min Point // sudoeste
	Max Point // nordeste
}

const earthRadiusM = 6_371_008.8

func (p Polygon) Outer() []Point {
	if len(p) == 0 {
		return nil
	}
	return p[0]
}

func (p Polygon) Validate() error {
	ring := p.Outer()
	if len(ring) < 4 {
		return invalid("poligono", "anel externo precisa de ao menos 4 posições")
	}
	if ring[0] != ring[len(ring)-1] {
		return invalid("poligono", "anel externo precisa ser fechado")
	}
	for _, r := range p {
		for _, pt := range r {
			if pt.Lng < -180 || pt.Lng > 180 || pt.Lat < -90 || pt.Lat > 90 {
				return invalid("poligono", "coordenada fora de [-180,180]x[-90,90]")
			}
		}
	}
	return nil
}

func (p Polygon) BBox() BBox {
	ring := p.Outer()
	b := BBox{Min: Point{math.Inf(1), math.Inf(1)}, Max: Point{math.Inf(-1), math.Inf(-1)}}
	for _, pt := range ring {
		b.Min.Lng = math.Min(b.Min.Lng, pt.Lng)
		b.Min.Lat = math.Min(b.Min.Lat, pt.Lat)
		b.Max.Lng = math.Max(b.Max.Lng, pt.Lng)
		b.Max.Lat = math.Max(b.Max.Lat, pt.Lat)
	}
	return b
}

// Contains: ray casting no anel externo, excluindo buracos.
func (p Polygon) Contains(pt Point) bool {
	if len(p) == 0 || !ringContains(p[0], pt) {
		return false
	}
	for _, hole := range p[1:] {
		if ringContains(hole, pt) {
			return false
		}
	}
	return true
}

func ringContains(ring []Point, pt Point) bool {
	in := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		a, b := ring[i], ring[j]
		if (a.Lat > pt.Lat) != (b.Lat > pt.Lat) &&
			pt.Lng < (b.Lng-a.Lng)*(pt.Lat-a.Lat)/(b.Lat-a.Lat)+a.Lng {
			in = !in
		}
	}
	return in
}

// AreaKm2 aproximada (projeção equiretangular local) — suficiente para limites de custo.
// A área oficial é calculada pelo PostGIS (ST_Area::geography).
func (p Polygon) AreaKm2() float64 {
	ring := p.Outer()
	if len(ring) < 4 {
		return 0
	}
	lat0 := (p.BBox().Min.Lat + p.BBox().Max.Lat) / 2 * math.Pi / 180
	var s float64
	for i := 0; i < len(ring)-1; i++ {
		x1, y1 := project(ring[i], lat0)
		x2, y2 := project(ring[i+1], lat0)
		s += x1*y2 - x2*y1
	}
	return math.Abs(s) / 2 / 1e6
}

func project(pt Point, lat0 float64) (x, y float64) {
	x = pt.Lng * math.Pi / 180 * earthRadiusM * math.Cos(lat0)
	y = pt.Lat * math.Pi / 180 * earthRadiusM
	return
}

func (b BBox) Center() Point {
	return Point{(b.Min.Lng + b.Max.Lng) / 2, (b.Min.Lat + b.Max.Lat) / 2}
}

func (b BBox) Contains(pt Point) bool {
	return pt.Lng >= b.Min.Lng && pt.Lng <= b.Max.Lng && pt.Lat >= b.Min.Lat && pt.Lat <= b.Max.Lat
}

func (b BBox) corners() [4]Point {
	return [4]Point{b.Min, {b.Max.Lng, b.Min.Lat}, b.Max, {b.Min.Lng, b.Max.Lat}}
}

// Subdivide em 4 quadrantes (quadtree).
func (b BBox) Subdivide() [4]BBox {
	c := b.Center()
	return [4]BBox{
		{Min: b.Min, Max: c},
		{Min: Point{c.Lng, b.Min.Lat}, Max: Point{b.Max.Lng, c.Lat}},
		{Min: c, Max: b.Max},
		{Min: Point{b.Min.Lng, c.Lat}, Max: Point{c.Lng, b.Max.Lat}},
	}
}

// Intersects: true se a célula e o polígono (anel externo) se sobrepõem.
func (b BBox) Intersects(p Polygon) bool {
	ring := p.Outer()
	for _, c := range b.corners() {
		if p.Contains(c) {
			return true
		}
	}
	for _, v := range ring {
		if b.Contains(v) {
			return true
		}
	}
	cs := b.corners()
	for i := 0; i < len(ring)-1; i++ {
		for k := 0; k < 4; k++ {
			if segmentsIntersect(ring[i], ring[i+1], cs[k], cs[(k+1)%4]) {
				return true
			}
		}
	}
	return false
}

func segmentsIntersect(p1, p2, q1, q2 Point) bool {
	d1 := cross(q1, q2, p1)
	d2 := cross(q1, q2, p2)
	d3 := cross(p1, p2, q1)
	d4 := cross(p1, p2, q2)
	return ((d1 > 0) != (d2 > 0)) && ((d3 > 0) != (d4 > 0))
}

func cross(a, b, c Point) float64 {
	return (b.Lng-a.Lng)*(c.Lat-a.Lat) - (b.Lat-a.Lat)*(c.Lng-a.Lng)
}

// GridCells cobre o polígono com células quadradas de ~sizeM metros, retornando só as que o intersectam.
func GridCells(p Polygon, sizeM float64) []BBox {
	bb := p.BBox()
	latStep := sizeM / earthRadiusM * 180 / math.Pi
	lngStep := latStep / math.Cos(bb.Center().Lat*math.Pi/180)
	var cells []BBox
	for lat := bb.Min.Lat; lat < bb.Max.Lat; lat += latStep {
		for lng := bb.Min.Lng; lng < bb.Max.Lng; lng += lngStep {
			c := BBox{
				Min: Point{lng, lat},
				Max: Point{math.Min(lng+lngStep, bb.Max.Lng), math.Min(lat+latStep, bb.Max.Lat)},
			}
			if c.Intersects(p) {
				cells = append(cells, c)
			}
		}
	}
	return cells
}
