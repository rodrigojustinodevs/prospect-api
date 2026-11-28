package places

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"golang.org/x/time/rate"

	"github.com/chowpet/prospect-api/internal/domain"
)

func newTestClient(srv *httptest.Server) *Client {
	c := New("k", 1000)
	c.BaseURL = srv.URL
	c.Limiter = rate.NewLimiter(rate.Inf, 1)
	return c
}

func TestBuscar_PaginaESatura(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-FieldMask") != searchFieldMask || r.Header.Get("X-Goog-Api-Key") != "k" {
			t.Errorf("headers: %v", r.Header)
		}
		var req searchReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.LocationRestriction.Rectangle.Low.Latitude != -3.745 {
			t.Errorf("rectangle: %+v", req.LocationRestriction)
		}
		n := calls.Add(1)
		resp := searchResp{Places: make([]place, 20), NextPageToken: "next"}
		for i := range resp.Places {
			resp.Places[i].ID = string(rune('a'+n)) + string(rune('a'+i))
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	res, saturated, err := newTestClient(srv).Buscar(context.Background(), "pet shop",
		domain.BBox{Min: domain.Point{Lng: -38.505, Lat: -3.745}, Max: domain.Point{Lng: -38.485, Lat: -3.725}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 60 || !saturated || calls.Load() != 3 {
		t.Fatalf("len=%d saturated=%v calls=%d", len(res), saturated, calls.Load())
	}
}

func TestDo_RetryEm429EFalhaEm400(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte(`{"internationalPhoneNumber":"+55 85 3224-1000","rating":4.5}`))
		}
	}))
	defer srv.Close()
	c := newTestClient(srv)
	d, err := c.Detalhes(context.Background(), "abc")
	if err != nil || d.Telefone != "+55 85 3224-1000" || calls.Load() != 2 {
		t.Fatalf("d=%+v err=%v calls=%d", d, err, calls.Load())
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer bad.Close()
	if _, err := newTestClient(bad).Detalhes(context.Background(), "abc"); err == nil {
		t.Fatal("400 deve falhar sem retry")
	}
}
