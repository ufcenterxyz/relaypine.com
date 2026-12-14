package relay

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

func rotationReply(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	if strings.HasSuffix(r.URL.Path, "count_tokens") {
		io.WriteString(w, `{"input_tokens":42}`)
		return
	}
	model := dsFlash
	if strings.HasPrefix(r.URL.Path, "/apps/") {
		model = domain.BailianFlashID
	}
	fmt.Fprintf(w, `{"model":%q,"usage":%s}`, model, flashUsage)
}

func rotationRequest(t *testing.T, h *Handler, f *fakeRepo, count bool, sticky string) string {
	t.Helper()
	path, body := "/anthropic/v1/messages", pinnedMessage
	if count {
		path += "/count_tokens"
		body = pinnedCount
	}
	before := len(f.reservations)
	w := callFlash(h, path, body, sticky, "", "one-session")
	if w.Code != 200 || len(f.reservations) != before+1 {
		t.Fatalf("unexpected route HTTP %d %.150s", w.Code, w.Body.String())
	}
	return f.reservations[before].Request.CredentialID
}

func TestFlashRotationUnequalSuppliers(t *testing.T) {
	h, f, l := flashFixture(t, rotationReply)
	f.routing.Strategy = "least_load"
	f.credentials[0].RPM = 10000
	f.credentials[1].RPM = 60
	f.credentials[1].TPM = 100000
	f.credentials[1].BudgetMicros = 500000000
	for i, id := range []string{"ds-busy", "bj-priority", "ds-spare"} {
		c := f.credentials[i%2]
		c.ID = id
		c.Priority = 90
		f.credentials = append(f.credentials, c)
	}
	// Three official keys, two Bailian keys. Within each provider pick the
	// least loaded credential, with priority breaking a tie.
	l.loads = map[string]float64{"credential:ds-key": .01, "credential:ds-busy": .3, "credential:ds-spare": .4, "credential:bj-key": .85, "credential:bj-priority": .85}
	for i := 0; i < 8; i++ {
		want := "bj-priority"
		sticky := ""
		if i%2 == 1 {
			want = "ds-key"
			sticky = "false"
		}
		if got := rotationRequest(t, h, f, i%3 == 0, sticky); got != want {
			t.Fatalf("turn %d: %s, want %s", i, got, want)
		}
	}
	l.denied = map[string]bool{"credential:bj-priority": true, "credential:bj-key": true}
	if got := rotationRequest(t, h, f, false, ""); got != "ds-key" {
		t.Fatalf("capacity not enforced: %s", got)
	}
	l.denied = nil
	for i := range f.credentials {
		if f.credentials[i].EndpointID == "bj" {
			f.credentials[i].Enabled = false
		}
	}
	before := h.flashRotation.Load()
	if got := rotationRequest(t, h, f, false, ""); got != "ds-key" || h.flashRotation.Load() != before {
		t.Fatal("disabled supplier consumed a turn")
	}
}

func TestFlashRotationRedisReplicas(t *testing.T) {
	ctx := context.Background()
	id := requestID()
	var hs []*Handler
	var repos []*fakeRepo
	for i := 0; i < 2; i++ {
		h, f, _ := flashFixture(t, rotationReply)
		f.routing.Strategy = "least_load"
		f.key.ID, f.key.TenantID = id, id
		f.key.RPM = 2000
		for n := range f.credentials {
			c := &f.credentials[n]
			c.ID = id + c.ID
			c.QuotaGroup = id + c.QuotaGroup
			if n == 1 {
				c.RPM = 60
				c.TPM = 100000
			}
		}
		h.affinity = affinityRedis(t)
		h.limiter = &redisLimiter{h.affinity}
		hs = append(hs, h)
		repos = append(repos, f)
	}
	pin := flashSession(hs[0].identityKey, repos[0].key, http.Header{"X-Claude-Code-Session-Id": {"one-session"}}, "")
	defer hs[0].affinity.Del(ctx, pin)
	sticky := rotationRequest(t, hs[0], repos[0], true, "true")
	ordinary := []string{}
	for i := 0; i < 8; i++ {
		n := i % 2
		flag := ""
		if n == 1 {
			flag = "false"
		}
		got := rotationRequest(t, hs[n], repos[n], i%3 == 0, flag)
		if i > 0 && got == ordinary[i-1] {
			t.Fatalf("did not alternate across replicas: %v then %s", ordinary, got)
		}
		ordinary = append(ordinary, got)
		if r := rotationRequest(t, hs[1-n], repos[1-n], false, "true"); r != sticky {
			t.Fatal("ordinary routing changed session binding")
		}
	}
	// Atomicity also holds when the gateways take turns concurrently.
	results := make(chan uint64, 40)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(h *Handler) { defer wg.Done(); results <- h.nextFlashTurn(ctx) }(hs[i%2])
	}
	wg.Wait()
	close(results)
	unique := map[uint64]bool{}
	for n := range results {
		unique[n] = true
	}
	if len(unique) != 40 {
		t.Fatalf("only %d distinct turns", len(unique))
	}
	// A real cooldown blocks this supplier without changing the sequence.
	limiter := hs[0].limiter.(*redisLimiter)
	if err := limiter.cool(ctx, []limits{{scope: "credential:" + id + "bj-key"}}, time.Minute); err != nil {
		t.Fatal(err)
	}
	before := hs[0].affinity.Get(ctx, flashTurnKey).Val()
	if got := rotationRequest(t, hs[0], repos[0], true, ""); got != id+"ds-key" || hs[0].affinity.Get(ctx, flashTurnKey).Val() != before {
		t.Fatal("cooled key was considered available")
	}
}

type brokenFlashCounter struct{ *fakeLimiter }

func (brokenFlashCounter) flashTurn(context.Context) (int64, error) {
	return 0, context.DeadlineExceeded
}

func TestFlashRotationFallbackAndScope(t *testing.T) {
	ctx := context.Background()
	h, f, l := flashFixture(t, rotationReply)
	h.limiter = brokenFlashCounter{l}
	a := rotationRequest(t, h, f, false, "")
	b := rotationRequest(t, h, f, false, "false")
	if a == b {
		t.Fatal("counter error broke local rotation")
	}
	p := plan{provider: "anthropic", path: "/v1/messages", model: f.models[0]}
	ds := candidate{endpoint: f.endpoints[0], credential: f.credentials[0], balance: 100}
	bj := candidate{endpoint: f.endpoints[1], credential: f.credentials[1], balance: 100}
	backup := bj
	backup.backup = true
	backup.endpoint.Role = domain.RoleBackup
	exhausted := bj
	exhausted.balance = 9
	full := bj
	full.score = 1
	for _, c := range []candidate{backup, exhausted, full} {
		routes := []candidate{ds, c}
		h.rotateFlash(ctx, p, routes, 10)
		if routes[0].endpoint.ID != ds.endpoint.ID {
			t.Fatal("ineligible or backup route promoted")
		}
	}
	for _, other := range []plan{
		{provider: "openai", path: "/v1/chat/completions", model: f.models[0]},
		{provider: "openai", path: "/v1/responses", model: f.models[0]},
		{provider: "anthropic", path: p.path, model: f.models[1]},
		{provider: "anthropic", path: p.path, model: f.models[0], pin: &flashPin{}},
		{provider: "anthropic", path: "/v1/models", model: f.models[0]},
	} {
		h.rotateFlash(ctx, other, []candidate{ds, bj}, 0)
	}
	if h.flashRotation.Load() != 2 {
		t.Fatal("an unrelated request consumed a turn")
	}
}
