package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	httpadapter "github.com/chowpet/prospect-api/internal/adapter/http"
	"github.com/chowpet/prospect-api/internal/app"
	"github.com/chowpet/prospect-api/internal/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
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
	a, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()

	srv := &httpadapter.Server{
		Zonas: a.Zonas, Buscas: a.Buscas, Leads: a.Leads, Log: a.Log,
		APIToken: cfg.APIToken, CORSOrigins: cfg.CORSOrigins,
		Ready: func(ctx context.Context) error {
			if err := a.DB.Pool.Ping(ctx); err != nil {
				return err
			}
			return a.Redis.Ping(ctx).Err()
		},
	}
	hs := &http.Server{
		Addr: cfg.HTTPAddr, Handler: srv.Router(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		a.Log.Info("api: listening", "addr", cfg.HTTPAddr, "cors", strings.Join(cfg.CORSOrigins, ","))
		errCh <- hs.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return hs.Shutdown(shutdownCtx)
}
