package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/hibiken/asynq"
	"golang.org/x/sync/errgroup"

	"github.com/chowpet/prospect-api/internal/adapter/events"
	"github.com/chowpet/prospect-api/internal/adapter/queue"
	"github.com/chowpet/prospect-api/internal/app"
	"github.com/chowpet/prospect-api/internal/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.RequirePlaces(); err != nil {
		return err
	}
	a, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()

	srv := asynq.NewServer(a.RedisOpt, asynq.Config{
		Concurrency: cfg.WorkerConcurrency,
		Queues:      map[string]int{queue.QueueEnriquecer: 6, queue.QueueBuscas: 4},
		Logger:      nil,
	})
	mux := queue.Handlers{ExecutarBusca: a.Buscas.Executar, EnriquecerLead: a.Leads.Enriquecer}.Mux()

	host, _ := os.Hostname()
	consumer := &events.Consumer{
		Redis: a.Redis, Stream: cfg.EventsStream, Group: cfg.EventsGroup, Name: host,
		DLQ: cfg.EventsStream + ".dlq", MaxDeliver: cfg.EventsMaxDeliver, ClaimIdle: cfg.EventsClaimIdle,
		Batch: 32, Handle: a.Eventos.Processar, Log: a.Log.With("component", "events"),
	}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := srv.Start(mux); err != nil {
			return fmt.Errorf("asynq: %w", err)
		}
		<-gctx.Done()
		srv.Shutdown()
		return nil
	})
	g.Go(func() error { return consumer.Run(gctx) })
	a.Log.Info("worker: started", "stream", cfg.EventsStream, "group", cfg.EventsGroup)
	return g.Wait()
}
