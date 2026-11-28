package usecase

import (
	"context"
	"sync"
)

// group: errgroup mínimo com limite de concorrência (mantém a camada de aplicação só com stdlib).
type group struct {
	parent context.Context
	ctx    context.Context
	cancel context.CancelCauseFunc
	sem    chan struct{}
	wg     sync.WaitGroup
	once   sync.Once
	err    error
}

func newGroup(ctx context.Context, limit int) (*group, context.Context) {
	parent := ctx
	ctx, cancel := context.WithCancelCause(ctx)
	return &group{parent: parent, ctx: ctx, cancel: cancel, sem: make(chan struct{}, max(1, limit))}, ctx
}

func (g *group) Go(fn func() error) {
	select {
	case g.sem <- struct{}{}:
	case <-g.ctx.Done():
		return
	}
	g.wg.Add(1)
	go func() {
		defer func() { <-g.sem; g.wg.Done() }()
		if err := fn(); err != nil {
			g.once.Do(func() { g.err = err; g.cancel(err) })
		}
	}()
}

func (g *group) Wait() error {
	g.wg.Wait()
	defer g.cancel(nil)
	if g.err != nil {
		return g.err
	}
	return context.Cause(g.parent) // nil, ou o motivo de um cancelamento externo
}
