// Package http expõe os casos de uso via REST (chi).
package http

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
	"github.com/chowpet/prospect-api/internal/usecase"
)

type Server struct {
	Zonas       *usecase.Zonas
	Buscas      *usecase.Buscas
	Leads       *usecase.Leads
	APIToken    string
	CORSOrigins []string
	Ready       func(ctx context.Context) error
	Log         *slog.Logger
}

const maxBody = 1 << 20

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, s.logRequests, middleware.Recoverer, s.cors)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Ready(r.Context()); err != nil {
			problem(w, http.StatusServiceUnavailable, "not ready", err.Error())
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	r.Route("/v1", func(r chi.Router) {
		r.Use(s.auth)
		r.Get("/zonas", s.listZonas)
		r.Post("/zonas", s.createZona)
		r.Post("/zonas/{zonaId}/buscas", s.startBusca)
		r.Get("/buscas/{buscaId}", s.getBusca)
		r.Get("/leads", s.listLeads)
		r.Post("/leads", s.createLead)
		r.Patch("/leads/{leadId}", s.updateLead)
		r.Post("/leads/{leadId}/enriquecer", s.enrichLead)
		r.Post("/leads/{leadId}/contato-agente", s.contatoAgente)
	})
	return r
}

// ---------- handlers ----------

func (s *Server) listZonas(w http.ResponseWriter, r *http.Request) {
	zs, err := s.Zonas.Listar(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]zonaDTO, len(zs))
	for i, z := range zs {
		out[i] = toZonaDTO(z)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createZona(w http.ResponseWriter, r *http.Request) {
	var in zonaInput
	if !decode(w, r, &in) {
		return
	}
	poly, err := in.Poligono.ToDomain()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	z, err := s.Zonas.Criar(r.Context(), in.Nome, in.Cidade, poly)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toZonaDTO(*z))
}

func (s *Server) startBusca(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Categoria domain.Categoria `json:"categoria"`
	}
	if !decode(w, r, &in) {
		return
	}
	b, err := s.Buscas.Iniciar(r.Context(), chi.URLParam(r, "zonaId"), in.Categoria)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toBuscaDTO(*b))
}

func (s *Server) getBusca(w http.ResponseWriter, r *http.Request) {
	b, err := s.Buscas.Obter(r.Context(), chi.URLParam(r, "buscaId"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toBuscaDTO(*b))
}

func (s *Server) listLeads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	ls, err := s.Leads.Listar(r.Context(), port.LeadFilter{
		ZonaID: q.Get("zona_id"), Etapa: domain.Etapa(q.Get("etapa")), Tipo: domain.TipoLead(q.Get("tipo")), Limit: limit,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]leadDTO, len(ls))
	for i, l := range ls {
		out[i] = toLeadDTO(l)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createLead(w http.ResponseWriter, r *http.Request) {
	var in leadInput
	if !decode(w, r, &in) {
		return
	}
	l, err := s.Leads.Criar(r.Context(), domain.NovoLeadInput{
		Tipo: domain.TipoLead(in.Tipo), Nome: in.Nome, Telefone: in.Telefone, Categoria: domain.Categoria(in.Categoria),
		Endereco: in.Endereco, ZonaID: in.ZonaID, Notas: in.Notas,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toLeadDTO(*l))
}

func (s *Server) updateLead(w http.ResponseWriter, r *http.Request) {
	var in leadPatch
	if !decode(w, r, &in) {
		return
	}
	l, err := s.Leads.Atualizar(r.Context(), chi.URLParam(r, "leadId"), usecase.AtualizarLeadInput{
		Etapa: in.Etapa, Notas: in.Notas, OptInMarketing: in.OptInMarketing,
		Edicao: domain.EdicaoLead{
			Nome: in.Nome, Telefone: in.Telefone, Categoria: in.Categoria,
			Endereco: in.Endereco, Site: in.Site, ZonaID: in.ZonaID,
		},
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLeadDTO(*l))
}

func (s *Server) enrichLead(w http.ResponseWriter, r *http.Request) {
	if err := s.Leads.SolicitarEnriquecimento(r.Context(), chi.URLParam(r, "leadId")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) contatoAgente(w http.ResponseWriter, r *http.Request) {
	l, err := s.Leads.SolicitarContatoAgente(r.Context(), chi.URLParam(r, "leadId"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toLeadDTO(*l))
}

// ---------- infra ----------

func (s *Server) auth(next http.Handler) http.Handler {
	want := []byte("Bearer " + s.APIToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			problem(w, http.StatusUnauthorized, "unauthorized", "token inválido ou ausente")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.CORSOrigins {
		allowed[strings.TrimSpace(o)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); allowed[o] {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", o)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
			"dur_ms", time.Since(start).Milliseconds(), "req_id", middleware.GetReqID(r.Context()))
	})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		problem(w, http.StatusUnprocessableEntity, "validation", ve.Error())
	case errors.Is(err, domain.ErrNotFound):
		problem(w, http.StatusNotFound, "not found", "")
	case errors.Is(err, domain.ErrConflict):
		problem(w, http.StatusConflict, "conflict", err.Error())
	default:
		s.Log.Error("http: erro interno", "path", r.URL.Path, "err", err, "req_id", middleware.GetReqID(r.Context()))
		problem(w, http.StatusInternalServerError, "internal error", "")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		problem(w, http.StatusBadRequest, "bad request", err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func problem(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": title, "status": status, "detail": detail})
}
