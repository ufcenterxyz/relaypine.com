package relay

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// leaseKeeper renews the concurrency slots of a running request, so that its
// leases can stay short: a slot that a crashed gateway held frees itself when
// its lease runs out, whatever the request's deadline.
type leaseKeeper struct {
	mu      sync.Mutex
	buckets []limits
	stop    chan struct{}
	done    chan struct{}
}

// keepLeases renews the request's slots in buckets every leaseRenewal, each
// time for lease from then, until close.
func (h *Handler) keepLeases(id string, lease time.Duration, buckets []limits) *leaseKeeper {
	k := &leaseKeeper{buckets: buckets, stop: make(chan struct{}), done: make(chan struct{})}
	every := h.renewEvery
	if every <= 0 {
		every = leaseRenewal
	}
	go func() {
		defer close(k.done)
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-k.stop:
				return
			case <-ticker.C:
				k.mu.Lock()
				buckets := k.buckets
				k.mu.Unlock()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = h.limiter.renew(ctx, id, buckets, lease)
				cancel()
			}
		}
	}()
	return k
}

// set changes the buckets renewed, when the request moves to another route.
func (k *leaseKeeper) set(buckets []limits) {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.buckets = buckets
}

// close stops the renewals; none runs after it returns.
func (k *leaseKeeper) close() {
	if k == nil {
		return
	}
	close(k.stop)
	<-k.done
}

// inflight counts the requests a handler is serving, so that a shutdown can
// wait for them to settle.
type inflight struct {
	mu       sync.Mutex
	n        int
	idle     chan struct{}
	draining atomic.Bool
}

func (f *inflight) begin() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n == 0 {
		f.idle = make(chan struct{})
	}
	f.n++
}

func (f *inflight) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n--; f.n == 0 {
		close(f.idle)
	}
}

// Drain waits until every request the handler is serving has settled and
// returned its concurrency slots, or until ctx ends. From its call on, a
// request returns its slots before its body is stored for inspection, so a
// gateway that is shutting down frees them first. Call it after the HTTP
// server has closed its connections, which cancels the requests still
// running: they settle as canceled, and costs without usage stay pending.
func (h *Handler) Drain(ctx context.Context) error {
	f := &h.flight
	f.draining.Store(true)
	f.mu.Lock()
	if f.n == 0 {
		f.mu.Unlock()
		return nil
	}
	idle := f.idle
	f.mu.Unlock()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
