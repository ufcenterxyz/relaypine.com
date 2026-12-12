package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"relaypine.com/gateway/internal/store"
)

// One report per gateway, accessible only after the admin and Origin checks.
// Serialize cache misses so simultaneous page opens share a single query.
// Even a failing query gets a short cooldown to keep load off the relay.
type credentialUsageCache struct {
	mu      sync.Mutex
	expires time.Time
	report  store.CredentialUsageReport
	err     error
}

func (c *credentialUsageCache) load(ctx context.Context, query func(context.Context) (store.CredentialUsageReport, error)) (store.CredentialUsageReport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.report, c.err
	}
	// A canceled tab should not invalidate the report for another operator.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	c.report, c.err = query(ctx)
	ttl := time.Minute
	if c.err != nil {
		ttl = 5 * time.Second
	}
	c.expires = time.Now().Add(ttl)
	return c.report, c.err
}

func (s *Server) credentialUsage(w http.ResponseWriter, r *http.Request) {
	var input *struct{}
	if read(r, &input) != nil || input == nil || r.URL.RawQuery != "" {
		fail(w, 400, "invalid_request", "Send an empty JSON object to read the last 30 days.")
		return
	}
	report, err := s.usageCache.load(r.Context(), s.Store.CredentialUsage)
	if err != nil {
		fail(w, 503, "usage_unavailable", "Credential usage is temporarily unavailable. Try again later.")
		return
	}
	write(w, 200, report)
}
