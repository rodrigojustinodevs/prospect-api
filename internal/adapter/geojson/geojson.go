// Package geojson converte geometrias do domínio <-> GeoJSON (RFC 7946).
package geojson

import (
	"encoding/json"
	"fmt"

	"github.com/chowpet/prospect-api/internal/domain"
)

type Polygon struct {
	Type        string         `json:"type"`
	Coordinates [][][2]float64 `json:"coordinates"`
}

type Point struct {
	Type        string     `json:"type"`
	Coordinates [2]float64 `json:"coordinates"`
}

func FromPolygon(p domain.Polygon) Polygon {
	out := Polygon{Type: "Polygon", Coordinates: make([][][2]float64, len(p))}
	for i, ring := range p {
		out.Coordinates[i] = make([][2]float64, len(ring))
		for j, pt := range ring {
			out.Coordinates[i][j] = [2]float64{pt.Lng, pt.Lat}
		}
	}
	return out
}

func (g Polygon) ToDomain() (domain.Polygon, error) {
	if g.Type != "Polygon" {
		return nil, &domain.ValidationError{Field: "poligono.type", Reason: "deve ser Polygon"}
	}
	p := make(domain.Polygon, len(g.Coordinates))
	for i, ring := range g.Coordinates {
		p[i] = make([]domain.Point, len(ring))
		for j, c := range ring {
			p[i][j] = domain.Point{Lng: c[0], Lat: c[1]}
		}
	}
	return p, nil
}

func MarshalPolygon(p domain.Polygon) (string, error) {
	b, err := json.Marshal(FromPolygon(p))
	return string(b), err
}

func UnmarshalPolygon(s string) (domain.Polygon, error) {
	var g Polygon
	if err := json.Unmarshal([]byte(s), &g); err != nil {
		return nil, fmt.Errorf("geojson: %w", err)
	}
	return g.ToDomain()
}

func FromPoint(p domain.Point) Point {
	return Point{Type: "Point", Coordinates: [2]float64{p.Lng, p.Lat}}
}
