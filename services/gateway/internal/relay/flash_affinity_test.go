package relay

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/domain"
)

func serveSticky(h *Handler, path, body string) *httptest.ResponseRecorder {
	return callFlash(h, path, body, "true", "", "")
}

func callFlash(h *Handler, path, body, sticky, wait, session string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer rp_test")
	if sticky != "" {
		r.Header.Set("X-Relaypine-Sticky", sticky)
	}
	if wait != "" {
		r.Header.Set("X-Relaypine-Sticky-Max-Wait-Seconds", wait)
	}
	if session != "" {
		r.Header.Set("X-Claude-Code-Session-Id", session)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func affinityRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set REDIS_TEST_ADDR for sticky routing")
	}
	r := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { r.Close() })
	return r
}

const pinnedMessage = `{"model":"deepseek-flash","max_tokens":12,"messages":[{"role":"user","content":"hello"}]}`
const pinnedCount = `{"model":"deepseek-flash","messages":[{"role":"user","content":"hello"}]}`

func TestFlashWindowAcrossReplicas(t *testing.T) {
	// Use two independent handlers, Redis clients and limiter snapshots.
	var second atomic.Int64
	var status atomic.Int32
	var ds, bj atomic.Int32
	token := requestID()
	server := func(w http.ResponseWriter, r *http.Request) {
		model := dsFlash
		if strings.HasPrefix(r.URL.Path, "/apps/") {
			bj.Add(1)
			model = domain.BailianFlashID
		} else {
			ds.Add(1)
			if s := status.Load(); s != 200 {
				http.Error(w, "refused", int(s))
				return
			}
		}
		if strings.HasSuffix(r.URL.Path, "count_tokens") {
			io.WriteString(w, `{"input_tokens":10}`)
			return
		}
		fmt.Fprintf(w, `{"type":"message","model":%q,"usage":%s}`, model, flashUsage)
	}
	var replicas []*Handler
	for i := 0; i < 2; i++ {
		h, f, l := flashFixture(t, server)
		h.affinity = affinityRedis(t)
		h.now = func() time.Time { return deepseekPeak.Add(time.Duration(second.Load()) * time.Second) }
		f.key.ID = token
		f.credentials[0].ID = token + "-ds"
		f.credentials[1].ID = token + "-bj"
		l.loads = map[string]float64{"credential:" + token + "-bj": .75}
		replicas = append(replicas, h)
	}
	h := replicas[0]
	f := h.repo.(*fakeRepo)
	key := flashSession(h.identityKey, f.key, nil, "")
	defer h.affinity.Del(context.Background(), key, flashHealth(flashRoute(candidate{endpoint: f.endpoints[0], credential: f.credentials[0]})))
	idx := 0
	run := func(at int64, upstream int32, count bool, want int, calls string) {
		t.Helper()
		second.Store(at)
		status.Store(upstream)
		idx = 1 - idx
		handler := replicas[idx]
		repo := handler.repo.(*fakeRepo)
		before := len(repo.settlements)
		ds.Store(0)
		bj.Store(0)
		path, body := "/anthropic/v1/messages", pinnedMessage
		if count {
			path += "/count_tokens"
			body = pinnedCount
		}
		w := serveSticky(handler, path, body)
		got := strings.Repeat("ds", int(ds.Load())) + strings.Repeat("bj", int(bj.Load()))
		if w.Code != want || got != calls || len(repo.settlements) != before+1 {
			t.Fatalf("at %ds wanted HTTP %d %q got %d %q settlement count %d", at, want, calls, w.Code, got, len(repo.settlements)-before)
		}
		last := repo.settlements[before]
		if want != 200 && (w.Header().Get("Retry-After") == "" || last.ChargeMicros != 0) {
			t.Fatalf("missing retry or billed refusal at %d", at)
		}
		if got == "dsbj" && (last.Usage.UpstreamVendor != "bailian" || last.ChargeMicros == 0 || last.ChargeMicros != last.CostMicros) {
			t.Fatalf("wrong reroute settlement %+v", last)
		}
	}
	// The very first selection is binding. An isolated error plus idle time
	// cannot prove continuous failure. Recovery cancels the later streak.
	run(0, 503, true, 503, "ds")
	run(180, 503, false, 503, "ds")
	run(240, 429, true, 429, "ds")
	run(300, 503, false, 503, "ds")
	run(359, 503, false, 503, "ds")
	run(360, 200, true, 200, "ds")
	run(361, 503, false, 503, "ds")
	run(421, 503, true, 503, "ds")
	run(481, 429, false, 429, "ds")
	run(540, 503, true, 503, "ds")
	run(541, 503, false, 200, "dsbj")
	run(542, 200, false, 200, "bj")
	run(543, 200, true, 200, "bj")
}

func TestFlashConcurrentClaimsAndRecoveryFence(t *testing.T) {
	ctx := context.Background()
	h := &Handler{affinity: affinityRedis(t)}
	other := &Handler{affinity: affinityRedis(t)}
	ds := candidate{endpoint: domain.Endpoint{ID: "ds", Provider: "deepseek", Enabled: true}, credential: domain.Credential{ID: requestID(), EndpointID: "ds", Enabled: true, Secret: "fake"}}
	bj := candidate{endpoint: beijingEndpoint(), credential: domain.Credential{ID: requestID(), EndpointID: "bj", Enabled: true, Secret: "fake"}}
	key := "test:" + requestID()
	defer h.affinity.Del(ctx, key, flashHealth(flashRoute(ds)), flashHealth(flashRoute(bj)))
	var wg sync.WaitGroup
	winners := make(chan string, 24)
	for i := 0; i < 24; i++ {
		c, handler := ds, h
		if i%2 == 1 {
			c, handler = bj, other
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := &flashPin{wait: defaultFlashWait, key: key, first: true}
			if handler.admitFlash(ctx, p, c) {
				winners <- p.vendor
			}
		}()
	}
	wg.Wait()
	close(winners)
	winner := ""
	for v := range winners {
		if winner != "" && winner != v {
			t.Fatal("concurrent requests split a session")
		}
		winner = v
	}
	if winner == "" {
		t.Fatal("no claim succeeded")
	}
	origin, alternate := ds, bj
	if winner == "bailian" {
		origin, alternate = bj, ds
	}
	p := &flashPin{wait: defaultFlashWait, key: key}
	if err := h.loadFlash(ctx, p, []domain.Endpoint{origin.endpoint}, []domain.Credential{origin.credential}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int{0, 60, 120, 180} {
		h.now = func() time.Time { return deepseekPeak.Add(time.Duration(at) * time.Second) }
		h.observeFlash(ctx, p, attempt{retry: true, settlement: domain.Settlement{Status: "failed", ErrorCode: "upstream_503"}})
	}
	if !p.permits(alternate) {
		t.Fatal("no outage evidence")
	}
	other.observeFlash(ctx, &flashPin{route: p.route}, attempt{settlement: domain.Settlement{Status: "completed"}})
	if h.admitFlash(ctx, p, alternate) {
		t.Fatal("stale evidence outlived recovery")
	}
}

func TestFlashBudgetVersusReservationsAndAuth(t *testing.T) {
	ctx := context.Background()
	h, f, l := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/apps/") {
			fmt.Fprintf(w, `{"model":%q,"usage":%s}`, domain.BailianFlashID, flashUsage)
			return
		}
		http.Error(w, "authorization failed", 401)
	})
	h.affinity = affinityRedis(t)
	f.key.ID = requestID()
	f.credentials[0].ID = requestID()
	l.loads = map[string]float64{"credential:bj-key": .95}
	key := flashSession(h.identityKey, f.key, nil, "")
	route := flashRoute(candidate{endpoint: f.endpoints[0], credential: f.credentials[0]})
	defer h.affinity.Del(ctx, key, flashHealth(route))
	// Exercise an old (route-only) pin while all traffic is rolling over.
	if err := h.affinity.Set(ctx, key, route, time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	run := func() int { return serveSticky(h, "/anthropic/v1/messages", pinnedMessage).Code }
	if run() != 503 || len(f.reroutes) != 0 {
		t.Fatal("authentication bypassed pin")
	}
	f.credentials[0].HeldMicros = f.credentials[0].BudgetMicros
	if run() != 503 {
		t.Fatal("temporary holds bypassed pin")
	}
	f.credentials[0].HeldMicros = 0
	f.credentials[0].SpentMicros = f.credentials[0].BudgetMicros
	if run() != 200 || f.settlements[len(f.settlements)-1].Usage.UpstreamVendor != "bailian" {
		t.Fatal("exhausted budget did not switch")
	}
	f.credentials[0].SpentMicros = 0
	if run() != 200 {
		t.Fatal("replacement pin lost after funds returned")
	}
}

func TestFlashOutOfFundsSignals(t *testing.T) {
	for _, x := range []struct {
		provider string
		status   int
		raw      string
		want     bool
	}{
		{"deepseek", 402, `{}`, true},
		{"deepseek", 429, `{"message":"quota"}`, false},
		{"deepseek", 403, `{"code":"Arrearage"}`, false},
		{"bailian", 403, `{"error":{"code":"Arrearage"}}`, true},
		{"bailian", 403, `{"code":"WorkspaceQuotaExceeded"}`, false},
		{"bailian", 402, `{"code":"QuotaExceeded"}`, false},
		{"bailian", 429, `{"code":"Arrearage"}`, false},
		{"bailian", 401, `{"message":"insufficient balance"}`, false},
	} {
		if flashOutOfFunds(candidate{endpoint: domain.Endpoint{Provider: x.provider}}, x.status, []byte(x.raw)) != x.want {
			t.Errorf("wrong monetary classification %+v", x)
		}
	}
}

func TestFlashSentFailureMustWaitForNextRequest(t *testing.T) {
	var calls, alternate atomic.Int32
	h, f, l := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/apps/") {
			alternate.Add(1)
			fmt.Fprintf(w, `{"model":%q,"usage":%s}`, domain.BailianFlashID, flashUsage)
			return
		}
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	})
	h.affinity = affinityRedis(t)
	f.key.ID = requestID()
	f.credentials[0].ID = requestID()
	l.loads = map[string]float64{"credential:bj-key": .8}
	key := flashSession(h.identityKey, f.key, nil, "")
	route := flashRoute(candidate{endpoint: f.endpoints[0], credential: f.credentials[0]})
	defer h.affinity.Del(context.Background(), key, flashHealth(route))
	for i, at := range []int{0, 60, 120, 180} {
		h.now = func() time.Time { return deepseekPeak.Add(time.Duration(at) * time.Second) }
		w := serveSticky(h, "/anthropic/v1/messages", pinnedMessage)
		if w.Code != 503 || w.Header().Get("X-Should-Retry") != "false" || calls.Load() != int32(i+1) || alternate.Load() != 0 || len(f.reroutes) != 0 || f.settlements[i].ChargeMicros != 0 {
			t.Fatalf("replayed an uncertain request at %d", at)
		}
	}
	h.now = func() time.Time { return deepseekPeak.Add(181 * time.Second) }
	if w := serveSticky(h, "/anthropic/v1/messages", pinnedMessage); w.Code != 200 || alternate.Load() != 1 || calls.Load() != 4 {
		t.Fatalf("fresh confirmation did not protect the next request HTTP %d", w.Code)
	}
}

func TestFlashOptInAndWaitIsolation(t *testing.T) {
	ctx := context.Background()
	var status atomic.Int32
	var calls atomic.Int32
	h, f, l := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		for name := range r.Header {
			if strings.HasPrefix(strings.ToLower(name), "x-relaypine-") || strings.EqualFold(name, "X-Claude-Code-Session-Id") {
				t.Error("routing header forwarded")
			}
		}
		model := dsFlash
		if strings.HasPrefix(r.URL.Path, "/apps/") {
			model = domain.BailianFlashID
		} else if status.Load() != 0 {
			http.Error(w, "temporary", int(status.Load()))
			return
		}
		fmt.Fprintf(w, `{"model":%q,"usage":%s}`, model, flashUsage)
	})
	h.affinity = affinityRedis(t)
	f.key.ID = requestID()
	f.credentials[0].ID = "b" + requestID()
	f.credentials[1].ID = "a" + requestID()
	ds := "credential:" + f.credentials[0].ID
	bj := "credential:" + f.credentials[1].ID
	key := func(session string) string {
		return flashSession(h.identityKey, f.key, http.Header{"X-Claude-Code-Session-Id": {session}}, "")
	}
	for _, id := range []string{"A", "B", "C", "D", "E", "F"} {
		defer h.affinity.Del(ctx, key(id))
	}
	for i, c := range f.credentials {
		defer h.affinity.Del(ctx, flashHealth(flashRoute(candidate{endpoint: f.endpoints[i], credential: c})))
	}
	run := func(session, sticky, wait string, want int, wantBj bool) {
		t.Helper()
		w := callFlash(h, "/anthropic/v1/messages", pinnedMessage, sticky, wait, session)
		if w.Code != want {
			t.Fatalf("sticky %q wait %q HTTP %d wanted %d %.135s", sticky, wait, w.Code, want, w.Body.String())
		}
		if want == 200 && (f.settlements[len(f.settlements)-1].Usage.UpstreamVendor == "bailian") != wantBj {
			t.Fatalf("wrong supplier for %s sticky %q wait %s", session, sticky, wait)
		}
	}
	// Equal load rotates. The opted-out path never even touches the pin.
	run("A", "", "", 200, true)
	run("A", "false", "", 200, false)
	if h.affinity.Exists(ctx, key("A")).Val() != 0 {
		t.Fatal("default established a pin")
	}
	l.loads = map[string]float64{bj: .7}
	run("A", "true", "", 200, false)
	pin := h.affinity.Get(ctx, key("A")).Val()
	if pin == "" {
		t.Fatal("no sticky pin")
	}
	l.loads = map[string]float64{ds: .7}
	run("A", "", "", 200, true)
	run("A", "false", "0", 200, false)
	run("A", "", "0", 200, true)
	if h.affinity.Get(ctx, key("A")).Val() != pin {
		t.Fatal("opt-out modified the pin")
	}
	run("A", "true", "", 200, false)
	l.loads = map[string]float64{bj: .7}
	run("B", "true", "0", 200, false)
	run("C", "true", "30", 200, false)
	run("D", "true", "3600", 200, false)
	status.Store(503)
	run("B", "true", "0", 200, true)
	run("A", "true", "", 503, false)
	run("C", "true", "30", 503, false)
	run("D", "true", "3600", 503, false)
	h.now = func() time.Time { return deepseekPeak.Add(29 * time.Second) }
	run("C", "true", "30", 503, false)
	h.now = func() time.Time { return deepseekPeak.Add(30 * time.Second) }
	run("C", "true", "30", 200, true)
	run("A", "true", "", 503, false)
	run("D", "true", "3600", 503, false)
	// No sticky headers keep the normal immediate fallback.
	run("A", "", "", 200, true)
	run("E", "true", "0", 200, true)
	run("F", "true", "", 503, false)
	status.Store(0)
	run("F", "false", "", 200, true)
	run("F", "false", "", 200, false)
	health := flashHealth(flashRoute(candidate{endpoint: f.endpoints[0], credential: f.credentials[0]}))
	if h.affinity.Exists(ctx, health).Val() != 0 || h.affinity.Get(ctx, key("A")).Val() != pin {
		t.Fatal("ordinary success must reset outage evidence without touching bindings")
	}
	before := calls.Load()
	for _, wait := range []string{"3601", "-1", "0.5", "abc", "10,180", "65536"} {
		run("A", "true", wait, 400, false)
	}
	run("A", "on", "", 400, false)
	if calls.Load() != before {
		t.Fatal("invalid parameters reached upstream")
	}
}

func TestFlashStickyHeadersValidation(t *testing.T) {
	h := &Handler{affinity: affinityRedis(t), identityKey: []byte(deepseekTestKey)}
	p := plan{key: domain.AccessKey{ID: "test"}}
	for _, hdr := range []http.Header{
		{"X-Relaypine-Sticky": {"true", "false"}},
		{"X-Relaypine-Sticky": {"true"}, "X-Relaypine-Sticky-Max-Wait-Seconds": {"0", "10"}},
		{"X-Relaypine-Sticky": {"true"}, "X-Relaypine-Sticky-Max-Wait-Seconds": {""}},
	} {
		if err := h.configureFlash(&p, hdr); err == nil {
			t.Fatal("ambiguous option accepted")
		}
	}
	if err := h.configureFlash(&p, http.Header{"X-Relaypine-Sticky": {"TRUE"}}); err != nil || p.pin == nil || p.pin.wait != 180*time.Second {
		t.Fatal("wrong default")
	}
}
