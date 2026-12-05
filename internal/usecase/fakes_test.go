package usecase

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
	"github.com/chowpet/prospect-api/internal/port"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

type memZonas struct{ m map[string]*domain.Zona }

func (r *memZonas) Create(_ context.Context, z *domain.Zona) error {
	z.ID = fmt.Sprintf("z%d", len(r.m)+1)
	r.m[z.ID] = z
	return nil
}
func (r *memZonas) Get(_ context.Context, id string) (*domain.Zona, error) {
	if z, ok := r.m[id]; ok {
		return z, nil
	}
	return nil, domain.ErrNotFound
}
func (r *memZonas) List(context.Context) ([]domain.Zona, error) { return nil, nil }

type memBuscas struct {
	mu sync.Mutex
	m  map[string]domain.Busca
}

func (r *memBuscas) Create(_ context.Context, b *domain.Busca) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b.ID = fmt.Sprintf("b%d", len(r.m)+1)
	r.m[b.ID] = *b
	return nil
}
func (r *memBuscas) Get(_ context.Context, id string) (*domain.Busca, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.m[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &b, nil
}
func (r *memBuscas) Update(_ context.Context, b *domain.Busca) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[b.ID] = *b
	return nil
}
func (r *memBuscas) IncrementProgress(_ context.Context, id string, c, n int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.m[id]
	b.CelulasFeitas += c
	b.LeadsNovos += n
	r.m[id] = b
	return nil
}

type memLeads struct {
	mu      sync.Mutex
	byID    map[string]*domain.Lead
	byPlace map[string]string
	byWa    map[string]string
	upserts int
}

func newMemLeads() *memLeads {
	return &memLeads{byID: map[string]*domain.Lead{}, byPlace: map[string]string{}, byWa: map[string]string{}}
}
func (r *memLeads) Get(_ context.Context, id string) (*domain.Lead, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l, ok := r.byID[id]; ok {
		c := *l
		return &c, nil
	}
	return nil, domain.ErrNotFound
}
func (r *memLeads) List(context.Context, port.LeadFilter) ([]domain.Lead, error) { return nil, nil }
func (r *memLeads) Update(_ context.Context, l *domain.Lead) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := *l
	r.byID[l.ID] = &c
	return nil
}
func (r *memLeads) UpsertPlace(_ context.Context, l *domain.Lead) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.upserts++
	if id, ok := r.byPlace[l.PlaceID]; ok {
		l.ID = id
		return false, nil
	}
	l.ID = fmt.Sprintf("l%d", len(r.byID)+1)
	c := *l
	r.byID[l.ID], r.byPlace[l.PlaceID] = &c, l.ID
	return true, nil
}
func (r *memLeads) GetByWaID(_ context.Context, wa string) (*domain.Lead, error) {
	r.mu.Lock()
	id, ok := r.byWa[wa]
	r.mu.Unlock()
	if !ok {
		return nil, domain.ErrNotFound
	}
	return r.Get(context.Background(), id)
}
func (r *memLeads) UpsertWaID(_ context.Context, l *domain.Lead) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.byWa[l.WaID]; ok {
		l.ID = id
	} else {
		l.ID = fmt.Sprintf("l%d", len(r.byID)+1)
		r.byWa[l.WaID] = l.ID
	}
	c := *l
	r.byID[l.ID] = &c
	return nil
}

func (r *memLeads) FindByTelefone(_ context.Context, tel string) (*domain.Lead, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.byID {
		if l.Telefone == tel {
			c := *l
			return &c, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (r *memLeads) Create(_ context.Context, l *domain.Lead) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	l.ID = fmt.Sprintf("l%d", len(r.byID)+1)
	c := *l
	r.byID[l.ID] = &c
	if l.WaID != "" {
		r.byWa[l.WaID] = l.ID
	}
	return nil
}

type memQueue struct{ buscas, enriquecer []string }

func (q *memQueue) EnqueueBusca(_ context.Context, id string) error {
	q.buscas = append(q.buscas, id)
	return nil
}
func (q *memQueue) EnqueueEnriquecer(_ context.Context, id string) error {
	q.enriquecer = append(q.enriquecer, id)
	return nil
}

// fakeFonte devolve lugares fixos que caem dentro da célula; satura se a célula tiver mais que cap.
type fakeFonte struct {
	mu     sync.Mutex
	places []port.PlaceResult
	cap    int
	calls  int
	err    error
}

func (f *fakeFonte) Buscar(_ context.Context, _ string, c domain.BBox) ([]port.PlaceResult, bool, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if f.err != nil {
		return nil, false, f.err
	}
	var out []port.PlaceResult
	for _, p := range f.places {
		if c.Contains(p.Local) {
			out = append(out, p)
		}
	}
	if len(out) > f.cap {
		return out[:f.cap], true, nil
	}
	return out, false, nil
}

func (f *fakeFonte) Detalhes(context.Context, string) (*port.PlaceDetails, error) {
	r := 4.7
	n := 120
	return &port.PlaceDetails{Telefone: "+55 85 3224-1000", Site: "https://petshop.example", Avaliacao: &r, TotalAvaliacoes: &n}, nil
}

type noTxUoW struct{}

func (noTxUoW) Do(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type memProcessed struct{ m map[string]bool }

func (p *memProcessed) MarkProcessed(_ context.Context, id, _ string) (bool, error) {
	if p.m[id] {
		return false, nil
	}
	p.m[id] = true
	return true, nil
}

type memAgent struct {
	cmds []port.ContatoSolicitado
	err  error
}

func (a *memAgent) SolicitarContato(_ context.Context, c port.ContatoSolicitado) error {
	if a.err != nil {
		return a.err
	}
	a.cmds = append(a.cmds, c)
	return nil
}
