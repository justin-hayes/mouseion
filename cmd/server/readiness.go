package main

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"
)

// readinessPingTimeout bounds the database probe behind GET /readyz.
const readinessPingTimeout = time.Second

// readinessState tracks whether the server has finished startup and whether
// shutdown has begun, and holds the database ping readiness probes.
type readinessState struct {
	ready        atomic.Bool
	shuttingDown atomic.Bool
	ping         func(context.Context) error
}

func newReadiness(ping func(context.Context) error) *readinessState {
	return &readinessState{ping: ping}
}

func (s *readinessState) markReady() {
	s.ready.Store(true)
}

func (s *readinessState) beginShutdown() {
	s.shuttingDown.Store(true)
}

func (s *readinessState) isReady() bool {
	return s.ready.Load()
}

func (s *readinessState) isShuttingDown() bool {
	return s.shuttingDown.Load()
}

// handleReadyz answers GET /readyz. It is 200 only after startup has finished
// and while the database answers a ping within readinessPingTimeout; otherwise
// it is 503 with a plain reason carrying no connection details. Begun shutdown
// answers 503 before and after the ping.
func (s *readinessState) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.isShuttingDown() {
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	if !s.isReady() {
		http.Error(w, "starting", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), readinessPingTimeout)
	defer cancel()
	pingErr := s.ping(ctx)
	if s.isShuttingDown() {
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	if pingErr != nil || ctx.Err() != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Error(w, "ok", http.StatusOK)
}
