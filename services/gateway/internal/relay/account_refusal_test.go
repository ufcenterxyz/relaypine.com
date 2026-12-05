package relay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

const anthropicNoCredit = `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits."},"request_id":"req_011ChiS89QLxLDQmmoC8TXtk"}`

func anthropicInvalid(message string) string {
	raw, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": "invalid_request_error", "message": message}})
	return string(raw)
}

func TestAccountRefusalReadsAnthropic400s(t *testing.T) {
	for _, c := range []struct {
		provider string
		status   int
		body     string
		want     bool
	}{
		{"anthropic", 400, anthropicNoCredit, true},
		{"anthropic", 400, anthropicInvalid("You have reached your specified API usage limits. You will regain access on 2027-01-01 at 00:00 UTC."), true},
		{"anthropic", 400, anthropicInvalid("This organization has been disabled."), true},
		{"anthropic", 400, anthropicInvalid("Your credit balance is too low to access the Claude API. Please go to Plans & Billing to upgrade or purchase credits."), true},
		{"anthropic", 400, anthropicInvalid(" YOUR CREDIT BALANCE IS TOO LOW TO ACCESS THE ANTHROPIC API. PLEASE GO TO PLANS & BILLING TO UPGRADE OR PURCHASE CREDITS.\n"), true},
		{"anthropic", 400, `{"type":"error","error":{"type":"billing_error","message":"There is an issue with your billing."}}`, true},
		// Requests the upstream finds invalid stay with the client.
		{"anthropic", 400, anthropicInvalid("max_tokens: Field required"), false},
		{"anthropic", 400, anthropicInvalid("prompt is too long: 220000 tokens > 200000 maximum"), false},
		{"anthropic", 400, `not json`, false},
		{"anthropic", 400, ``, false},
		// Anthropic repeats the names of fields it does not accept, and the
		// client chooses them: only a whole message counts.
		{"anthropic", 400, anthropicInvalid("credit balance is too low: Extra inputs are not permitted"), false},
		{"anthropic", 400, anthropicInvalid("Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits.: Extra inputs are not permitted"), false},
		{"anthropic", 400, anthropicInvalid("This organization has been disabled.: Extra inputs are not permitted"), false},
		{"anthropic", 400, anthropicInvalid("metadata.This organization has been disabled.: Extra inputs are not permitted"), false},
		{"anthropic", 400, anthropicInvalid("You have reached your specified API usage limits. You will regain access on soon: Extra inputs are not permitted"), false},
		{"anthropic", 400, anthropicInvalid("Your credit balance is too low"), false},
		// Only a 400 is read: other statuses have their own handling.
		{"anthropic", 429, anthropicNoCredit, false},
		{"anthropic", 404, anthropicNoCredit, false},
		// Other providers say this with 402 or 429.
		{"openai", 400, anthropicNoCredit, false},
		{"deepseek", 400, anthropicNoCredit, false},
		{"", 400, anthropicNoCredit, false},
	} {
		if got := accountRefusal(c.provider, c.status, []byte(c.body)); got != c.want {
			t.Errorf("%s %d %.90s: %v, want %v", c.provider, c.status, c.body, got, c.want)
		}
	}
}

// keyedUpstream answers each upstream key with its own status and body, like
// one Anthropic endpoint whose keys belong to different organizations.
type keyedUpstream struct {
	server *httptest.Server
	mu     sync.Mutex
	keys   []string
}

type keyedReply struct {
	status int
	body   string
	// delay holds the reply back, so a stream sends keepalives first.
	delay time.Duration
	// contentType is application/json unless set.
	contentType string
}

func newKeyedUpstream(t *testing.T, replies map[string]keyedReply) *keyedUpstream {
	u := &keyedUpstream{}
	u.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		key := r.Header.Get("X-Api-Key")
		u.mu.Lock()
		u.keys = append(u.keys, key)
		u.mu.Unlock()
		reply, ok := replies[key]
		if !ok {
			t.Errorf("unexpected upstream key %q", key)
			w.WriteHeader(500)
			return
		}
		time.Sleep(reply.delay)
		if reply.contentType == "" {
			reply.contentType = "application/json"
		}
		w.Header().Set("Content-Type", reply.contentType)
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(u.server.Close)
	return u
}

func (u *keyedUpstream) calls() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string{}, u.keys...)
}

// accountFixture is one Anthropic endpoint with an unfunded key that sorts
// first and a funded key of another organization, each in the quota group
// discovery gives its organization.
func accountFixture(t *testing.T, upstream *keyedUpstream) (*Handler, *fakeRepo, *fakeLimiter) {
	h, f := fixture("anthropic", upstream.server.URL)
	f.credentials = []domain.Credential{
		{ID: "a-unfunded", EndpointID: "endpoint", Secret: "unfunded-secret", Enabled: true, RPM: 60, TPM: 100000, MaxConcurrency: 10, QuotaGroup: anthropicOrgGroup + "unfunded"},
		{ID: "b-funded", EndpointID: "endpoint", Secret: "funded-secret", Enabled: true, RPM: 4000, TPM: 2000000, MaxConcurrency: 500, QuotaGroup: anthropicOrgGroup + "funded"},
	}
	limiter := &fakeLimiter{}
	h.limiter = limiter
	return h, f, limiter
}

const anthropicRequest = `{"model":"model","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`

func assertCooled(t *testing.T, got, want map[string]time.Duration) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("cooled %v, want %v", got, want)
	}
	for scope, d := range want {
		if got[scope] != d {
			t.Fatalf("cooled %v, want %v", got, want)
		}
	}
}

// Anthropic refuses an organization without credit with HTTP 400. That says
// nothing about the request: it moves to another key at no cost, and the
// unfunded key and its organization pause, so later requests skip them.
func TestAccountRefusalMovesToAnotherKeyAndPausesTheAccount(t *testing.T) {
	upstream := newKeyedUpstream(t, map[string]keyedReply{
		"unfunded-secret": {status: 400, body: anthropicNoCredit},
		"funded-secret":   {status: 200, body: anthropicReply},
	})
	h, f, limiter := accountFixture(t, upstream)
	w := serve(h, "/anthropic/v1/messages", anthropicRequest)
	if w.Code != 200 || w.Body.String() != anthropicReply {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
	if calls := upstream.calls(); len(calls) != 2 || calls[0] != "unfunded-secret" || calls[1] != "funded-secret" {
		t.Fatalf("upstream calls %v", calls)
	}
	if len(f.reroutes) != 1 || f.reroutes[0].FromCredentialID != "a-unfunded" || f.reroutes[0].ToCredentialID != "b-funded" || f.reroutes[0].ErrorCode != accountRefusedCode {
		t.Fatalf("reroutes %+v", f.reroutes)
	}
	assertCooled(t, limiter.cooled, map[string]time.Duration{"credential:a-unfunded": 5 * time.Minute, "group:" + anthropicOrgGroup + "unfunded": 5 * time.Minute})
	if len(f.settlements) != 1 || f.settlements[0].Status != "completed" || f.settlements[0].ChargeMicros == 0 {
		t.Fatalf("settlement %+v", f.settlements)
	}
	// The refused route ran nothing: its slots and its whole token estimate
	// return.
	if limiter.acquired != limiter.released {
		t.Fatalf("capacity leak %+v", limiter)
	}
	if net := limiter.netTokens()["credential:a-unfunded"]; net != 0 {
		t.Fatalf("the refused key kept %d tokens", net)
	}
}

// A group that is not one organization's, such as the default
// "auto:<endpoint>", may hold funded keys: only the refused key pauses.
func TestAccountRefusalPausesOnlyTheKeyInASharedGroup(t *testing.T) {
	upstream := newKeyedUpstream(t, map[string]keyedReply{
		"unfunded-secret": {status: 400, body: anthropicNoCredit},
		"funded-secret":   {status: 200, body: anthropicReply},
	})
	h, f, limiter := accountFixture(t, upstream)
	for i := range f.credentials {
		f.credentials[i].QuotaGroup = "auto:endpoint"
	}
	if w := serve(h, "/anthropic/v1/messages", anthropicRequest); w.Code != 200 {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
	assertCooled(t, limiter.cooled, map[string]time.Duration{"credential:a-unfunded": 5 * time.Minute})
}

// With no other route, the client gets the gateway's 503 for an unusable
// upstream, not a 400 that tells it the request is wrong or the operator's
// billing state.
func TestAccountRefusalWithoutAnotherRouteIsAnUpstreamFailure(t *testing.T) {
	upstream := newKeyedUpstream(t, map[string]keyedReply{"unfunded-secret": {status: 400, body: anthropicNoCredit}})
	h, f, limiter := accountFixture(t, upstream)
	f.credentials = f.credentials[:1]
	w := serve(h, "/anthropic/v1/messages", anthropicRequest)
	var reply struct {
		Error struct{ Type, Code, Message string } `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	if w.Code != 503 || reply.Error.Code != "upstream_error" || reply.Error.Message != upstreamRefused {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
	s := f.settlements
	if len(s) != 1 || s[0].Status != "failed" || s[0].ErrorCode != accountRefusedCode || !s[0].Usage.Known || s[0].ChargeMicros != 0 || s[0].CostMicros != 0 {
		t.Fatalf("settlement %+v", s)
	}
	assertCooled(t, limiter.cooled, map[string]time.Duration{"credential:a-unfunded": 5 * time.Minute, "group:" + anthropicOrgGroup + "unfunded": 5 * time.Minute})
}

// A stream that has already sent keepalives cannot change its status: the
// refusal arrives as an error event with the same generic message, and a
// funded key's reply still follows the keepalives.
func TestAccountRefusalAfterKeepalives(t *testing.T) {
	const streamRequest = `{"model":"model","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	refused := keyedReply{status: 400, body: anthropicNoCredit, delay: 60 * time.Millisecond}
	stream := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":20,\"output_tokens\":1}}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":4}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"

	upstream := newKeyedUpstream(t, map[string]keyedReply{"unfunded-secret": refused})
	h, f, _ := accountFixture(t, upstream)
	h.beatEvery = 10 * time.Millisecond
	f.credentials = f.credentials[:1]
	w := serve(h, "/anthropic/v1/messages", streamRequest)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, ": keepalive") || !strings.Contains(body, "event: error") || !strings.Contains(body, upstreamRefused) || strings.Contains(body, "credit balance") {
		t.Fatalf("HTTP %d %s", w.Code, body)
	}
	if s := f.settlements; len(s) != 1 || s[0].Status != "failed" || s[0].ErrorCode != accountRefusedCode || s[0].ChargeMicros != 0 {
		t.Fatalf("settlement %+v", s)
	}

	funded := newKeyedUpstream(t, map[string]keyedReply{"unfunded-secret": refused, "funded-secret": {status: 200, body: stream, contentType: "text/event-stream"}})
	h, f, _ = accountFixture(t, funded)
	h.beatEvery = 10 * time.Millisecond
	w = serve(h, "/anthropic/v1/messages", streamRequest)
	body = w.Body.String()
	if w.Code != 200 || !strings.Contains(body, ": keepalive") || !strings.Contains(body, "message_stop") || strings.Contains(body, "event: error") {
		t.Fatalf("HTTP %d %s settlements %+v", w.Code, body, f.settlements)
	}
	if s := f.settlements; len(s) != 1 || s[0].Status != "completed" || len(f.reroutes) != 1 {
		t.Fatalf("settlement %+v reroutes %+v", s, f.reroutes)
	}
}

// A request Anthropic finds invalid keeps its 400, is not tried elsewhere
// and pauses nothing, even when its invalid field names a billing refusal.
func TestInvalidAnthropicRequestStaysWithTheClient(t *testing.T) {
	// Anthropic refuses fields it does not know and names them.
	validating := func(w http.ResponseWriter, r *http.Request) {
		var fields map[string]json.RawMessage
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &fields)
		for name := range fields {
			switch name {
			// The gateway adds service_tier to every Messages body.
			case "model", "max_tokens", "messages", "stream", "system", "metadata", "service_tier":
				continue
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			_, _ = io.WriteString(w, anthropicInvalid(name+": Extra inputs are not permitted"))
			return
		}
		_, _ = io.WriteString(w, anthropicReply)
	}
	for _, field := range []string{
		"credit balance is too low",
		"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits.",
		"This organization has been disabled.",
	} {
		server := httptest.NewServer(http.HandlerFunc(validating))
		h, f := fixture("anthropic", server.URL)
		f.credentials = append(f.credentials, domain.Credential{ID: "other", EndpointID: "endpoint", Secret: "other-secret", Enabled: true, RPM: 60, TPM: 100000, MaxConcurrency: 10})
		limiter := &fakeLimiter{}
		h.limiter = limiter
		body, _ := json.Marshal(map[string]any{"model": "model", "max_tokens": 10, "messages": []any{map[string]string{"role": "user", "content": "hi"}}, field: 1})
		w := serve(h, "/anthropic/v1/messages", string(body))
		server.Close()
		if w.Code != 400 || len(f.reroutes) != 0 || len(limiter.cooled) != 0 {
			t.Fatalf("field %q: HTTP %d %s reroutes %+v cooled %v", field, w.Code, w.Body, f.reroutes, limiter.cooled)
		}
		if s := f.settlements; len(s) != 1 || s[0].ErrorCode != "upstream_400" {
			t.Fatalf("field %q: settlement %+v", field, s)
		}
	}
}

// maxLoadLimiter scores a route as the Redis limiter does: the highest load
// among the buckets it is given.
type maxLoadLimiter struct{ *fakeLimiter }

func (l maxLoadLimiter) load(_ context.Context, buckets []limits) (float64, error) {
	score := 0.0
	for _, b := range buckets {
		score = max(score, l.loads[b.scope])
	}
	return score, nil
}

// The workspace and access key buckets are shared by every route. Counting
// them in a route's score raised every score to the same floor, and the tie
// sent requests to the lowest credential ID however busy it was.
func TestRankingReadsOnlyTheRoutesOwnLoad(t *testing.T) {
	h, f := fixture("anthropic", "https://api.anthropic.com")
	f.credentials = []domain.Credential{
		{ID: "a-busy", EndpointID: "endpoint", Secret: "busy", Enabled: true, RPM: 60, TPM: 100000, MaxConcurrency: 10},
		{ID: "b-idle", EndpointID: "endpoint", Secret: "idle", Enabled: true, RPM: 4000, TPM: 2000000, MaxConcurrency: 500},
	}
	h.limiter = maxLoadLimiter{&fakeLimiter{loads: map[string]float64{
		"tenant:tenant": 0.5, "access:access": 0.5, "credential:a-busy": 0.3, "credential:b-idle": 0.01,
	}}}
	p := plan{provider: "anthropic", path: "/v1/messages", key: f.key, model: f.models[0]}
	// highest_balance ranks by remaining budget and reads load only to put
	// full routes last.
	for _, strategy := range []string{"least_load", "balanced"} {
		c, err := h.candidates(context.Background(), p, domain.RouteConfig{Strategy: strategy})
		if err != nil || len(c) != 2 || c[0].credential.ID != "b-idle" {
			t.Fatalf("%s: order %v %v", strategy, credentialIDs(c), err)
		}
	}
}

func credentialIDs(c []candidate) []string {
	ids := make([]string, len(c))
	for i := range c {
		ids[i] = c[i].credential.ID
	}
	return ids
}

// In Redis, as in production: the access key's per-minute count is the same
// for every route, so only a route's own count may rank it. After five
// requests on the small key, the large idle key goes first.
func TestRedisRankingIgnoresSharedBuckets(t *testing.T) {
	client := redisTestClient(t)
	ctx := context.Background()
	l := &redisLimiter{client: client}
	suffix := requestID()
	h, f := fixture("anthropic", "https://api.anthropic.com")
	h.limiter = l
	f.key.ID, f.key.TenantID, f.key.RPM = "access-"+suffix, "tenant-"+suffix, 60
	small, large := "a-small-"+suffix, "b-large-"+suffix
	f.credentials = []domain.Credential{
		{ID: small, EndpointID: "endpoint", Secret: "small", Enabled: true, RPM: 60, TPM: 100000, MaxConcurrency: 10},
		{ID: large, EndpointID: "endpoint", Secret: "large", Enabled: true, RPM: 4000, TPM: 2000000, MaxConcurrency: 500},
	}
	p := plan{provider: "anthropic", path: "/v1/messages", key: f.key, model: f.models[0]}
	config := domain.RouteConfig{Strategy: "least_load", TenantRPM: 1000, TenantConcurrency: 100}
	scopes := []string{"tenant:" + f.key.TenantID, "access:" + f.key.ID, "credential:" + small, "credential:" + large}
	t.Cleanup(func() {
		for _, s := range scopes {
			for _, w := range []time.Time{time.Now(), time.Now().Add(-time.Minute)} {
				client.Del(ctx, bucketKeys(s, w)...)
			}
		}
	})
	// The counts are per minute: a run that crosses into the next minute
	// starts again.
	for try := 0; try < 3; try++ {
		minute := window(time.Now())
		c, err := h.candidates(ctx, p, config)
		if err != nil || len(c) != 2 {
			t.Fatalf("candidates %v %v", credentialIDs(c), err)
		}
		var smallRoute candidate
		for _, route := range c {
			if route.credential.ID == small {
				smallRoute = route
			}
		}
		buckets := append(sharedLimits(p, config), smallRoute.buckets...)
		for i := 0; i < 5; i++ {
			id := requestID()
			if _, err := l.acquire(ctx, id, buckets, 100, time.Minute); err != nil {
				t.Fatal(err)
			}
			if err := l.release(ctx, id, buckets); err != nil {
				t.Fatal(err)
			}
		}
		c, err = h.candidates(ctx, p, config)
		if window(time.Now()) != minute {
			continue
		}
		if err != nil || len(c) != 2 || c[0].credential.ID != large {
			t.Fatalf("order %v %v", credentialIDs(c), err)
		}
		return
	}
	t.Fatal("every try crossed a minute boundary")
}
