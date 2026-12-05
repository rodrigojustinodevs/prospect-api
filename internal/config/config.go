// Package config lê variáveis de ambiente (12-factor).
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr          string
	DatabaseURL       string
	RedisURL          string
	APIToken          string
	CORSOrigins       []string
	GooglePlacesKey   string
	PlacesQPS         float64
	CellSizeM         float64
	MaxDepth          int
	Concurrency       int
	WorkerConcurrency int
	EventsStream      string
	AgentStream       string
	EventsGroup       string
	EventsMaxDeliver  int64
	EventsClaimIdle   time.Duration
	MigrateOnStart    bool
	LogLevel          string
}

func Load() (Config, error) {
	c := Config{
		HTTPAddr:          env("HTTP_ADDR", ":8000"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		RedisURL:          env("REDIS_URL", "redis://redis:6379/0"),
		APIToken:          os.Getenv("API_TOKEN"),
		CORSOrigins:       strings.Split(env("CORS_ORIGINS", "http://localhost:3000"), ","),
		GooglePlacesKey:   os.Getenv("GOOGLE_PLACES_API_KEY"),
		PlacesQPS:         envFloat("PLACES_QPS", 5),
		CellSizeM:         envFloat("BUSCA_CELL_SIZE_M", 1500),
		MaxDepth:          envInt("BUSCA_MAX_DEPTH", 3),
		Concurrency:       envInt("BUSCA_CONCURRENCY", 4),
		WorkerConcurrency: envInt("WORKER_CONCURRENCY", 4),
		EventsStream:      env("EVENTS_STREAM", "chowpet.events"),
		AgentStream:       env("AGENT_STREAM", "chowpet.agent"),
		EventsGroup:       env("EVENTS_GROUP", "prospect-api"),
		EventsMaxDeliver:  int64(envInt("EVENTS_MAX_DELIVER", 5)),
		EventsClaimIdle:   envDur("EVENTS_CLAIM_IDLE", 60*time.Second),
		MigrateOnStart:    env("MIGRATE_ON_START", "false") == "true",
		LogLevel:          env("LOG_LEVEL", "info"),
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL obrigatório"))
	}
	if len(c.APIToken) < 32 {
		errs = append(errs, errors.New("API_TOKEN obrigatório (>= 32 chars)"))
	}
	return c, errors.Join(errs...)
}

// RequirePlaces é exigido só pelo worker.
func (c Config) RequirePlaces() error {
	if c.GooglePlacesKey == "" {
		return fmt.Errorf("GOOGLE_PLACES_API_KEY obrigatório")
	}
	return nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

func envFloat(k string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(k), 64); err == nil {
		return v
	}
	return def
}

func envDur(k string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(k)); err == nil {
		return v
	}
	return def
}
