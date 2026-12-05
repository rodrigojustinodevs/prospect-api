// Package app é a composition root: monta adapters e casos de uso (DI manual).
package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"

	"github.com/chowpet/prospect-api/internal/adapter/events"
	"github.com/chowpet/prospect-api/internal/adapter/places"
	"github.com/chowpet/prospect-api/internal/adapter/postgres"
	"github.com/chowpet/prospect-api/internal/adapter/queue"
	"github.com/chowpet/prospect-api/internal/config"
	"github.com/chowpet/prospect-api/internal/port"
	"github.com/chowpet/prospect-api/internal/usecase"
)

type App struct {
	Cfg      config.Config
	Log      *slog.Logger
	DB       *postgres.DB
	Redis    *redis.Client
	RedisOpt asynq.RedisConnOpt
	Queue    *queue.Client

	Zonas   *usecase.Zonas
	Buscas  *usecase.Buscas
	Leads   *usecase.Leads
	Eventos *usecase.Eventos
}

func NewLogger(level string) *slog.Logger {
	var l slog.Level
	_ = l.UnmarshalText([]byte(level))
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	log := NewLogger(cfg.LogLevel)

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if cfg.MigrateOnStart {
		if err := db.Migrate(ctx); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}

	ropt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("redis url: %w", err)
	}
	rdb := redis.NewClient(ropt)
	asynqOpt, err := asynq.ParseRedisURI(cfg.RedisURL)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("asynq redis url: %w", err)
	}
	q := queue.NewClient(asynqOpt)

	var fonte port.FonteProspeccao
	if cfg.GooglePlacesKey != "" {
		fonte = places.New(cfg.GooglePlacesKey, cfg.PlacesQPS)
	}

	zonaRepo := &postgres.ZonaRepo{DB: db}
	buscaRepo := &postgres.BuscaRepo{DB: db}
	leadRepo := &postgres.LeadRepo{DB: db}
	clock := port.SystemClock{}

	return &App{
		Cfg: cfg, Log: log, DB: db, Redis: rdb, RedisOpt: asynqOpt, Queue: q,
		Zonas: &usecase.Zonas{Repo: zonaRepo},
		Buscas: &usecase.Buscas{
			Zonas: zonaRepo, Buscas: buscaRepo, Leads: leadRepo, Fonte: fonte, Queue: q, Clock: clock, Log: log,
			Cfg: usecase.BuscaConfig{CellSizeM: cfg.CellSizeM, MaxDepth: cfg.MaxDepth, Concurrency: cfg.Concurrency},
		},
		Leads: &usecase.Leads{
			Repo: leadRepo, Fonte: fonte, Queue: q, Clock: clock,
			Agent: &events.Publisher{Redis: rdb, Stream: cfg.AgentStream},
		},
		Eventos: &usecase.Eventos{UoW: db, Processed: &postgres.ProcessedRepo{DB: db}, Leads: leadRepo},
	}, nil
}

func (a *App) Close() {
	_ = a.Queue.Close()
	_ = a.Redis.Close()
	a.DB.Close()
}
