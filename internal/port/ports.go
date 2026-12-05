// Package port define as interfaces que a camada de aplicação exige do mundo externo.
package port

import (
	"context"
	"time"

	"github.com/chowpet/prospect-api/internal/domain"
)

// ---------- Persistência ----------

type ZonaRepository interface {
	Create(ctx context.Context, z *domain.Zona) error // preenche ID, AreaKm2 (PostGIS) e CriadaEm
	Get(ctx context.Context, id string) (*domain.Zona, error)
	List(ctx context.Context) ([]domain.Zona, error)
}

type BuscaRepository interface {
	Create(ctx context.Context, b *domain.Busca) error
	Get(ctx context.Context, id string) (*domain.Busca, error)
	Update(ctx context.Context, b *domain.Busca) error
	IncrementProgress(ctx context.Context, id string, celulas, leadsNovos int) error
}

type LeadFilter struct {
	ZonaID string
	Etapa  domain.Etapa
	Tipo   domain.TipoLead
	Limit  int
}

type LeadRepository interface {
	Get(ctx context.Context, id string) (*domain.Lead, error)
	List(ctx context.Context, f LeadFilter) ([]domain.Lead, error)
	Update(ctx context.Context, l *domain.Lead) error
	// UpsertPlace insere por place_id; não sobrescreve etapa/notas existentes. created=true se novo.
	UpsertPlace(ctx context.Context, l *domain.Lead) (created bool, err error)
	GetByWaID(ctx context.Context, waID string) (*domain.Lead, error)
	// FindByTelefone devolve o primeiro lead com esse telefone (E.164) ou ErrNotFound.
	FindByTelefone(ctx context.Context, telefone string) (*domain.Lead, error)
	// Create insere um lead novo (cadastro manual); preenche ID, CriadoEm e AtualizadoEm.
	Create(ctx context.Context, l *domain.Lead) error
	// UpsertWaID insere ou atualiza o lead B2C pelo wa_id.
	UpsertWaID(ctx context.Context, l *domain.Lead) error
}

// UnitOfWork executa fn numa transação; repositórios chamados com o ctx recebido participam dela.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type ProcessedEvents interface {
	// MarkProcessed retorna false se o evento já tinha sido processado.
	MarkProcessed(ctx context.Context, eventID, eventType string) (bool, error)
}

// ---------- Fontes de prospecção ----------

type PlaceResult struct {
	PlaceID  string
	Nome     string
	Endereco string
	Local    domain.Point
	Tipos    []string
	Status   string // OPERATIONAL, CLOSED_TEMPORARILY, CLOSED_PERMANENTLY
}

type PlaceDetails struct {
	Telefone        string
	Site            string
	Avaliacao       *float64
	TotalAvaliacoes *int
}

// FonteProspeccao busca estabelecimentos dentro de uma célula retangular.
// Saturated=true indica que a fonte atingiu o teto de resultados e a célula deve ser subdividida.
type FonteProspeccao interface {
	Buscar(ctx context.Context, query string, cell domain.BBox) (results []PlaceResult, saturated bool, err error)
	Detalhes(ctx context.Context, placeID string) (*PlaceDetails, error)
}

// ---------- Assíncrono ----------

type JobQueue interface {
	EnqueueBusca(ctx context.Context, buscaID string) error
	EnqueueEnriquecer(ctx context.Context, leadID string) error
}

// ---------- Agent (Charlote, bot do WhatsApp) ----------

// ContatoSolicitado é o comando lead.contato_solicitado (stream chowpet.agent).
type ContatoSolicitado struct {
	LeadID    string
	Tipo      domain.TipoLead
	WaID      string // E.164 sem o +
	Nome      string
	Categoria domain.Categoria
}

type AgentCommands interface {
	SolicitarContato(ctx context.Context, c ContatoSolicitado) error
}

type Clock interface{ Now() time.Time }

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }
