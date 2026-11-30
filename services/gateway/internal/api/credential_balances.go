package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/relay"
)

// deepSeekBalanceKey caches one credential's DeepSeek balance. Saving the
// credential deletes it.
func deepSeekBalanceKey(credentialID string) string { return "rp:upstream-balance:" + credentialID }

// DeepSeek balances, and failures to read them, are cached for a minute per
// credential, so opening the console does not call DeepSeek on every view. A
// refresh bypasses the cache under the discovery budget.
const deepSeekBalanceTTL = time.Minute

// deepSeekBalanceNoProxy is the balance error of a key whose saved proxy is
// disabled or gone: the balance is never read without it.
const deepSeekBalanceNoProxy = "The saved proxy is disabled or missing."

func balanceUnavailable(w http.ResponseWriter) {
	fail(w, 503, "balance_unavailable", "Balances are temporarily unavailable. Try again later.")
}

func (s *Server) fetchDeepSeekBalance(ctx context.Context, secret, proxyURL string) relay.UpstreamBalance {
	fetch := s.deepSeekBalanceFunc
	if fetch == nil {
		fetch = relay.FetchDeepSeekBalance
	}
	b, err := fetch(ctx, secret, proxyURL, s.AllowPrivate)
	if err != nil && b.Error == "" {
		b.Error = relay.UpstreamBalanceUnreadable
	}
	b.Vendor = domain.VendorDeepSeek
	if b.Currencies == nil {
		b.Currencies = []relay.UpstreamBalanceCurrency{}
	}
	return b
}

// credentialBalances returns the DeepSeek account balance of every credential
// on a DeepSeek endpoint, enabled or not, in credential order. Each is read
// with its own key, through its own enabled proxy and never directly when
// that proxy is disabled or gone. The balance is shown to operators only; it
// never feeds budgets, routing, cooldowns or disabling. The parent admin
// dispatcher has already enforced the superadministrator, exact Origin and
// POST.
func (s *Server) credentialBalances(w http.ResponseWriter, r *http.Request, user domain.User) {
	ctx := r.Context()
	var input struct {
		Refresh bool `json:"refresh"`
	}
	if read(r, &input) != nil {
		fail(w, 400, "invalid_request", "The request could not be completed. Check the values and try again.")
		return
	}
	if s.Redis == nil {
		balanceUnavailable(w)
		return
	}
	if input.Refresh {
		// Shares the discovery budget, so refreshes cannot become an
		// unrestricted authenticated network probe.
		count, err := s.Redis.Eval(ctx, `local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],60) end; return n`, []string{"rp:discovery:" + user.ID}).Int()
		if err != nil {
			balanceUnavailable(w)
			return
		}
		if count > 10 {
			rateLimited(w, 60)
			return
		}
	}
	endpoints, err := s.Store.ListEndpoints(ctx)
	if err != nil {
		balanceUnavailable(w)
		return
	}
	credentials, err := s.Store.ListCredentials(ctx)
	if err != nil {
		balanceUnavailable(w)
		return
	}
	proxies, err := s.Store.ListProxies(ctx)
	if err != nil {
		balanceUnavailable(w)
		return
	}
	deepSeek := map[string]bool{}
	for _, e := range endpoints {
		if e.Provider == domain.VendorDeepSeek && !e.IsBackup() {
			deepSeek[e.ID] = true
		}
	}
	type job struct{ credentialID, secret, proxyURL, problem string }
	jobs := []job{}
	for _, c := range credentials {
		if !deepSeek[c.EndpointID] {
			continue
		}
		j := job{credentialID: c.ID, secret: c.Secret}
		if c.ProxyID != "" {
			j.problem = deepSeekBalanceNoProxy
			for _, p := range proxies {
				if p.ID == c.ProxyID && p.Enabled {
					j.proxyURL, j.problem = p.URL, ""
				}
			}
		}
		jobs = append(jobs, j)
	}
	results := make([]relay.UpstreamBalance, len(jobs))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var cacheErr error
	for i, j := range jobs {
		if j.problem != "" {
			results[i] = relay.UpstreamBalance{CredentialID: j.credentialID, Vendor: domain.VendorDeepSeek, Currencies: []relay.UpstreamBalanceCurrency{}, CheckedAt: time.Now().UTC().Format(time.RFC3339), Error: j.problem}
			continue
		}
		if !input.Refresh {
			raw, err := s.Redis.Get(ctx, deepSeekBalanceKey(j.credentialID)).Bytes()
			if err == nil && json.Unmarshal(raw, &results[i]) == nil {
				results[i].CredentialID = j.credentialID
				continue
			}
			if err != nil && !errors.Is(err, redis.Nil) {
				balanceUnavailable(w)
				return
			}
		}
		wg.Add(1)
		go func(i int, j job) {
			defer wg.Done()
			// The read outlives the browser request, within its own time
			// limit, so a reload never caches a cancelled read as a failure.
			b := s.fetchDeepSeekBalance(context.WithoutCancel(ctx), j.secret, j.proxyURL)
			b.CredentialID = j.credentialID
			results[i] = b
			raw, err := json.Marshal(b)
			if err == nil {
				err = s.Redis.Set(context.Background(), deepSeekBalanceKey(j.credentialID), raw, deepSeekBalanceTTL).Err()
			}
			if err != nil {
				mu.Lock()
				cacheErr = err
				mu.Unlock()
			}
		}(i, j)
	}
	wg.Wait()
	if cacheErr != nil {
		balanceUnavailable(w)
		return
	}
	write(w, 200, map[string]any{"balances": results})
}
