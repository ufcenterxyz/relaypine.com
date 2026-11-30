package relay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

// A long request renews its concurrency slots while it runs, on every bucket
// of its current route, and stops before returning them.
func TestRunningRequestsRenewTheirLeases(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer upstream-secret" {
			w.WriteHeader(503)
			return
		}
		time.Sleep(150 * time.Millisecond)
		_, _ = io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer server.Close()
	h, f := fixture("openai", server.URL)
	l := &fakeLimiter{}
	h.limiter, h.renewEvery = l, 20*time.Millisecond
	// The 503 skips the first endpoint, so the request moves to the second.
	f.endpoints = append(f.endpoints, domain.Endpoint{ID: "second", Provider: "openai", BaseURL: server.URL, Enabled: true})
	f.credentials = append(f.credentials, domain.Credential{ID: "alternate", EndpointID: "second", Secret: "second", Enabled: true, BudgetMicros: 100000000, Priority: -1})
	if w := serve(h, "/openai/v1/chat/completions", `{"model":"model","messages":[]}`); w.Code != 200 {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
	renewals := l.renewals()
	if len(renewals) < 3 {
		t.Fatalf("%d renewals", len(renewals))
	}
	scopes := []string{}
	for _, b := range renewals[len(renewals)-1] {
		scopes = append(scopes, b.scope)
	}
	if strings.Join(scopes, ",") != "tenant:tenant,access:access,credential:alternate,credential:alternate|model:upstream-model" {
		t.Fatalf("renewed %v", scopes)
	}
	if l.leases[0] != requestTimeout+leaseMargin || l.leases[1] != requestTimeout+leaseMargin {
		t.Fatalf("leases %v", l.leases)
	}
	time.Sleep(60 * time.Millisecond)
	if after := l.renewals(); len(after) != len(renewals) {
		t.Fatal("renewals continued after the request ended")
	}
}

// Drain waits for the requests being served to settle and return their
// slots, and gives up when its context ends.
func TestDrainWaitsForRequestsToSettle(t *testing.T) {
	entered, finish := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-finish
		_, _ = io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer server.Close()
	h, f := fixture("openai", server.URL)
	l := &fakeLimiter{}
	h.limiter = l
	done := make(chan struct{})
	go func() {
		defer close(done)
		serve(h, "/openai/v1/chat/completions", `{"model":"model","messages":[]}`)
	}()
	<-entered
	short, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := h.Drain(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Drain returned %v while a request ran", err)
	}
	close(finish)
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	settled := len(f.settlements)
	f.mu.Unlock()
	if settled != 1 || l.released != 1 {
		t.Fatalf("Drain returned before settlement (%d) and release (%d)", settled, l.released)
	}
	<-done
	if err := h.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// While draining, a request returns its slots before its body is stored.
func TestDrainingReleasesBeforeStoringTheBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer server.Close()
	h, f := fixture("openai", server.URL)
	l := &fakeLimiter{}
	h.limiter = l
	h.flight.draining.Store(true)
	order := []string{}
	h.repo = &orderedRepo{fakeRepo: f, order: &order, limiter: l}
	if w := serve(h, "/openai/v1/chat/completions", `{"model":"model","messages":[]}`); w.Code != 200 {
		t.Fatalf("HTTP %d", w.Code)
	}
	if strings.Join(order, ",") != "settle,payload" || l.released != 1 {
		t.Fatalf("order %v, released %d", order, l.released)
	}
}

// orderedRepo records the order of settlement and body storage, and checks
// the slots were already returned when the body is stored.
type orderedRepo struct {
	*fakeRepo
	order   *[]string
	limiter *fakeLimiter
}

func (r *orderedRepo) Settle(ctx context.Context, id string, v domain.Settlement) error {
	*r.order = append(*r.order, "settle")
	return r.fakeRepo.Settle(ctx, id, v)
}

func (r *orderedRepo) SavePayload(ctx context.Context, id string, v domain.RequestPayload) error {
	if r.limiter.released == 1 {
		*r.order = append(*r.order, "payload")
	}
	return r.fakeRepo.SavePayload(ctx, id, v)
}
