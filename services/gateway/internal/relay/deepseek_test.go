package relay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

const (
	dsFlash = "deepseek-flash"
	dsPro   = "deepseek-v4-pro"
	// deepseekTestKey keys the fixture's end-user IDs.
	deepseekTestKey = "deepseek-test-identity-key"
)

// A Monday 02:00 UTC is in DeepSeek's peak hours; a Saturday is off-peak.
var (
	deepseekPeak    = time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	deepseekOffPeak = time.Date(2026, 12, 12, 7, 0, 0, 0, time.UTC)
)

// deepseekModel is a DeepSeek model at DeepSeek's USD list: the standard
// rates are the peak rates and the off-peak rates are half of them.
func deepseekModel(id string) domain.Model {
	in, cached, out := int64(300_000), int64(6_000), int64(1_200_000)
	modalities := []string{"text", "image"}
	if id == dsPro {
		in, cached, out = 1_320_000, 44_000, 3_960_000
		modalities = []string{"text"}
	}
	return domain.Model{ID: id, Name: id, Provider: domain.VendorDeepSeek, UpstreamModel: id, Enabled: true, BillingMode: domain.BillingMetered,
		InputRate: in, OutputRate: out, CachedRate: cached, CacheWriteRate: in, CostInputRate: in, CostOutputRate: out, CostCachedRate: cached, CostCacheWriteRate: in,
		MaxOutputTokens: domain.DeepSeekOutputLimit, Version: 1, ContextWindow: domain.DeepSeekContextWindow, OutputLimit: domain.DeepSeekOutputLimit, InputModalities: modalities,
		PricingReference: &domain.PriceReference{Provider: domain.VendorDeepSeek, Model: id, SourceURL: "https://api-docs.deepseek.com/quick_start/pricing", SourceName: "DeepSeek official reference", Scope: "standard_text", MaxInputTokens: domain.DeepSeekContextWindow, AllPromptLengths: true, Hash: "test"},
		OffPeak: &domain.OffPeakPrice{Schedule: domain.OffPeakScheduleDeepSeek, InputRate: in / 2, OutputRate: out / 2, CachedRate: cached / 2, CacheWriteRate: in / 2,
			CostInputRate: in / 2, CostOutputRate: out / 2, CostCachedRate: cached / 2, CostCacheWriteRate: in / 2}}
}

// deepseekCall is one request a fake DeepSeek received.
type deepseekCall struct {
	path   string
	header http.Header
	body   map[string]json.RawMessage
	raw    string
}

// fakeDeepSeek stands in for DeepSeek's API: it records each request and
// answers it with reply.
type fakeDeepSeek struct {
	server *httptest.Server
	mu     sync.Mutex
	calls  []deepseekCall
	reply  func(http.ResponseWriter, *http.Request)
}

func newFakeDeepSeek(t *testing.T, reply func(http.ResponseWriter, *http.Request)) *fakeDeepSeek {
	t.Helper()
	d := &fakeDeepSeek{reply: reply}
	d.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		d.calls = append(d.calls, deepseekCall{path: r.URL.Path, header: r.Header.Clone(), body: object(raw), raw: string(raw)})
		reply := d.reply
		d.mu.Unlock()
		reply(w, r)
	}))
	t.Cleanup(d.server.Close)
	return d
}

func (d *fakeDeepSeek) requests() []deepseekCall {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]deepseekCall{}, d.calls...)
}

func (d *fakeDeepSeek) last(t *testing.T) deepseekCall {
	t.Helper()
	calls := d.requests()
	if len(calls) == 0 {
		t.Fatal("DeepSeek received no request")
	}
	return calls[len(calls)-1]
}

func (d *fakeDeepSeek) answer(reply func(http.ResponseWriter, *http.Request)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reply = reply
}

// replyWith answers with a status, a content type and a body, and pairs of
// extra header names and values.
func replyWith(status int, contentType, body string, headers ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// deepseekFile reads a live DeepSeek capture.
func deepseekFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "deepseek", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// chatReply is a DeepSeek Chat Completions reply with this usage.
func deepseekChatReply(prompt, cached, completion int64) string {
	return `{"id":"chat","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":` + jsonNumber(prompt) + `,"completion_tokens":` + jsonNumber(completion) + `,"prompt_tokens_details":{"cached_tokens":` + jsonNumber(cached) + `}}}`
}

func jsonNumber(n int64) string { b, _ := json.Marshal(n); return string(b) }

// deepseekFixture serves the DeepSeek models through the DeepSeek endpoint,
// whose fixed addresses point at d, at a peak hour, with off-peak prices in
// force.
func deepseekFixture(t *testing.T, d *fakeDeepSeek) (*Handler, *fakeRepo, *fakeLimiter) {
	t.Helper()
	f := &fakeRepo{
		key:         domain.AccessKey{ID: "access", TenantID: "tenant", ProjectID: "project", Enabled: true, RPM: 60},
		models:      []domain.Model{deepseekModel(dsFlash), deepseekModel(dsPro)},
		endpoints:   []domain.Endpoint{{ID: domain.DeepSeekEndpointID, Name: "DeepSeek official", Provider: domain.VendorDeepSeek, BaseURL: domain.DeepSeekOpenAIBase, AuthMode: "bearer", Enabled: true}},
		credentials: []domain.Credential{{ID: "ds-key", EndpointID: domain.DeepSeekEndpointID, Secret: "upstream-secret", Enabled: true, QuotaGroup: "ds-account", RPM: 10000, TPM: 100000000, MaxConcurrency: 20, BudgetMicros: 1_000_000_000}},
		resources:   map[string]domain.Resource{},
	}
	l := &fakeLimiter{}
	h := &Handler{repo: f, limiter: l, allowPrivate: true, capture: true, identityKey: []byte(deepseekTestKey)}
	h.target = func(e domain.Endpoint, protocol string) (string, string) {
		base, mode := e.Target(protocol)
		if d != nil && e.IsDeepSeekRoute() {
			u, _ := url.Parse(base)
			base = d.server.URL + u.Path
		}
		return base, mode
	}
	h.now = func() time.Time { return deepseekPeak }
	h.SetOffPeakState(func(context.Context) (domain.OffPeakState, error) { return domain.OffPeakState{}, nil })
	return h, f, l
}

// isolationID is the end-user ID the fixture sends DeepSeek for a client value.
func isolationID(client string) string {
	return domain.DeepSeekUserID([]byte(deepseekTestKey), "tenant", "project", client)
}

// The Anthropic SDK's beta client adds ?beta=true; it is accepted on the two
// Messages paths for every model and forwarded nowhere. Any other query is
// refused before anything is reserved.
func TestDeepSeekBetaQueryString(t *testing.T) {
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekFile(t, "am_flash.out")))
	h, f, _ := deepseekFixture(t, d)
	for _, path := range []string{"/anthropic/v1/messages?beta=true", "/anthropic/v1/messages/count_tokens?beta=true"} {
		w := serve(h, path, `{"model":"deepseek-flash","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`)
		if w.Code != 200 {
			t.Fatalf("%s: HTTP %d %s", path, w.Code, w.Body)
		}
		if call := d.last(t); strings.Contains(call.path, "?") || call.header.Get("Anthropic-Beta") != "" {
			t.Fatalf("%s forwarded %s %v", path, call.path, call.header)
		}
	}
	claude := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("query forwarded to Anthropic: %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"id":"msg","type":"message","content":[],"usage":{"input_tokens":3,"output_tokens":1}}`)
	}))
	defer claude.Close()
	ch, _ := fixture("anthropic", claude.URL)
	if w := serve(ch, "/anthropic/v1/messages?beta=true", `{"model":"model","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 {
		t.Fatalf("Claude model with beta=true: HTTP %d %s", w.Code, w.Body)
	}
	calls := len(d.requests())
	for _, path := range []string{"/anthropic/v1/messages?beta=false", "/anthropic/v1/messages?x=1", "/anthropic/v1/messages?beta=true&x=1", "/openai/v1/chat/completions?beta=true", "/anthropic/v1/messages?beta=TRUE"} {
		w := serve(h, path, `{"model":"deepseek-flash","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "unsupported_parameter") || !strings.Contains(w.Body.String(), "Query parameters are not supported") {
			t.Fatalf("%s: HTTP %d %s", path, w.Code, w.Body)
		}
	}
	if len(d.requests()) != calls || len(f.reservations) != 2 {
		t.Fatalf("refused queries reached DeepSeek (%d calls) or reserved (%d)", len(d.requests())-calls, len(f.reservations))
	}
}

// SDKs configured with DeepSeek-style base URLs omit /v1. The gateway serves
// those paths as their /v1 forms, which is what the request records.
func TestDeepSeekPathsWithoutV1(t *testing.T) {
	d := newFakeDeepSeek(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			replyWith(200, "application/json", deepseekFile(t, "cc_flash.out"))(w, r)
		case "/v1/responses":
			replyWith(200, "application/json", deepseekFile(t, "resp.out"))(w, r)
		case "/anthropic/v1/messages/count_tokens":
			replyWith(200, "application/json", `{"input_tokens":38}`)(w, r)
		default:
			replyWith(200, "application/json", deepseekFile(t, "am_flash.out"))(w, r)
		}
	})
	h, f, _ := deepseekFixture(t, d)
	for _, tc := range []struct{ path, upstream, recorded string }{
		{"/openai/chat/completions", "/v1/chat/completions", "/openai/v1/chat/completions"},
		{"/openai/responses", "/v1/responses", "/openai/v1/responses"},
		{"/anthropic/messages", "/anthropic/v1/messages", "/anthropic/v1/messages"},
		{"/anthropic/messages/count_tokens", "/anthropic/v1/messages/count_tokens", "/anthropic/v1/messages/count_tokens"},
	} {
		body := `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`
		if strings.HasSuffix(tc.path, "/responses") {
			body = `{"model":"deepseek-flash","input":"hi"}`
		}
		w := serve(h, tc.path, body)
		if w.Code != 200 {
			t.Fatalf("%s: HTTP %d %s", tc.path, w.Code, w.Body)
		}
		if got := d.last(t).path; got != tc.upstream {
			t.Fatalf("%s reached DeepSeek at %s", tc.path, got)
		}
		id := w.Header().Get("X-Request-Id")
		if recorded := f.payloads[id].Request.Path; recorded != tc.recorded {
			t.Fatalf("%s recorded as %s, want %s", tc.path, recorded, tc.recorded)
		}
	}
	for _, path := range []string{"/openai/models", "/anthropic/models"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer rp_test")
		w := serveRequest(h, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"deepseek-flash"`) {
			t.Fatalf("%s: HTTP %d %s", path, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("GET", "/openai/responses/resp_1", nil)
	r.Header.Set("Authorization", "Bearer rp_test")
	if w := serveRequest(h, r); w.Code != 404 || !strings.Contains(w.Body.String(), "Resource not found") {
		t.Fatalf("resource without /v1: HTTP %d %s", w.Code, w.Body)
	}
}

// routingFixture has a DeepSeek endpoint, both official vendor endpoints, a
// legacy Anthropic-provider endpoint at DeepSeek's host and a backup, each
// with a key, and a model of each kind.
func routingFixture(t *testing.T, d *fakeDeepSeek) (*Handler, *fakeRepo) {
	t.Helper()
	h, f, _ := deepseekFixture(t, d)
	gpt := domain.Model{ID: "gpt-ref", Name: "GPT", Provider: "openai", UpstreamModel: "gpt-5.4", Enabled: true, InputRate: 1, OutputRate: 1, CostInputRate: 1, CostOutputRate: 1, MaxOutputTokens: 100, PricingReference: &domain.PriceReference{Provider: "openai", Model: "gpt-5.4"}}
	claude := domain.Model{ID: "claude-ref", Name: "Claude", Provider: "anthropic", UpstreamModel: "claude-sonnet-4-5", Enabled: true, InputRate: 1, OutputRate: 1, CostInputRate: 1, CostOutputRate: 1, MaxOutputTokens: 100, PricingReference: &domain.PriceReference{Provider: "anthropic", Model: "claude-sonnet-4-5"}}
	manual := domain.Model{ID: "claude-manual", Name: "Claude manual", Provider: "anthropic", UpstreamModel: "claude-opus-5-5", Enabled: true, InputRate: 1, OutputRate: 1, CostInputRate: 1, CostOutputRate: 1, MaxOutputTokens: 100}
	f.models = append(f.models, gpt, claude, manual)
	f.endpoints = append(f.endpoints,
		domain.Endpoint{ID: "openai-official", Provider: "openai", BaseURL: "https://api.openai.com/v1", Enabled: true},
		domain.Endpoint{ID: "anthropic-official", Provider: "anthropic", BaseURL: "https://api.anthropic.com", Enabled: true},
		domain.Endpoint{ID: "legacy-anthropic", Provider: "anthropic", BaseURL: "https://api.deepseek.com/anthropic", AuthMode: "bearer", Enabled: true},
		domain.Endpoint{ID: "backup-openrouter", Role: domain.RoleBackup, Vendor: "openrouter", Enabled: true})
	for _, e := range []string{"openai-official", "anthropic-official", "legacy-anthropic", "backup-openrouter"} {
		f.credentials = append(f.credentials, domain.Credential{ID: "key-" + e, EndpointID: e, Secret: "secret-" + e, Enabled: true, BudgetMicros: 1_000_000_000})
	}
	return h, f
}

// A DeepSeek model routes only to DeepSeek endpoints, on both formats, and
// is listed on both model lists as DeepSeek's. Other vendors' models never
// route to DeepSeek, and a legacy endpoint at DeepSeek's host never answers
// for a Claude-named model. The model lists show exactly the models that have
// a route.
func TestDeepSeekRoutingAndListing(t *testing.T) {
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekChatReply(10, 0, 1)))
	h, f := routingFixture(t, d)
	routes := func(model, protocol, path string) []string {
		t.Helper()
		var m domain.Model
		for _, candidate := range f.models {
			if candidate.ID == model {
				m = candidate
			}
		}
		cs, err := h.candidates(context.Background(), plan{provider: protocol, path: path, key: f.key, model: m}, domain.RouteConfig{})
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, c := range cs {
			ids = append(ids, c.credential.ID)
			if c.deepseek != c.endpoint.IsDeepSeekRoute() {
				t.Fatalf("%s via %s: deepseek route %v", model, c.endpoint.ID, c.deepseek)
			}
		}
		return ids
	}
	for _, tc := range []struct {
		model, protocol, path string
		want                  string
	}{
		{dsFlash, "openai", "/v1/chat/completions", "ds-key"},
		{dsFlash, "openai", "/v1/responses", "ds-key"},
		{dsFlash, "anthropic", "/v1/messages", "ds-key"},
		{dsFlash, "anthropic", "/v1/messages/count_tokens", "ds-key"},
		{"gpt-ref", "openai", "/v1/chat/completions", "key-openai-official,key-backup-openrouter"},
		{"claude-ref", "anthropic", "/v1/messages", "key-anthropic-official,key-backup-openrouter"},
		// Replay M: DeepSeek would answer a claude-* name with its own model,
		// so the legacy host at DeepSeek's address is no route for it.
		{"claude-manual", "anthropic", "/v1/messages", "key-anthropic-official,key-backup-openrouter"},
	} {
		if got := strings.Join(routes(tc.model, tc.protocol, tc.path), ","); got != tc.want {
			t.Errorf("%s on %s %s routes to %q, want %q", tc.model, tc.protocol, tc.path, got, tc.want)
		}
	}
	listed := func(protocol string) map[string]string {
		t.Helper()
		r := httptest.NewRequest("GET", "/"+protocol+"/v1/models", nil)
		r.Header.Set("Authorization", "Bearer rp_test")
		w := serveRequest(h, r)
		var list struct {
			Data []struct {
				ID      string `json:"id"`
				OwnedBy string `json:"owned_by"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, m := range list.Data {
			out[m.ID] = m.OwnedBy
		}
		return out
	}
	openai, anthropic := listed("openai"), listed("anthropic")
	if openai[dsFlash] != "deepseek" || anthropic[dsFlash] != "deepseek" || openai[dsPro] != "deepseek" || anthropic[dsPro] != "deepseek" {
		t.Fatalf("DeepSeek models listed as %v and %v", openai, anthropic)
	}
	if openai["gpt-ref"] != "relaypine" || anthropic["claude-ref"] != "relaypine" || anthropic["claude-manual"] != "relaypine" || len(openai) != 3 || len(anthropic) != 4 {
		t.Fatalf("lists %v %v", openai, anthropic)
	}
	// With only the legacy host left, the Claude-named model is neither
	// listed nor answered by DeepSeek.
	f.endpoints[2].Enabled, f.endpoints[4].Enabled = false, false
	if _, ok := listed("anthropic")["claude-manual"]; ok {
		t.Fatal("a Claude-named model is listed through the legacy DeepSeek host")
	}
	before := len(d.requests())
	w := serve(h, "/anthropic/v1/messages", `{"model":"claude-manual","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "No eligible upstream for this model") || len(d.requests()) != before {
		t.Fatalf("Claude-named model: HTTP %d %s, %d DeepSeek calls", w.Code, w.Body, len(d.requests())-before)
	}
	// Without its DeepSeek endpoint, a DeepSeek model has no route at all:
	// never a backup, never another vendor's host.
	f.endpoints[0].Enabled = false
	if got := routes(dsFlash, "openai", "/v1/chat/completions"); len(got) != 0 {
		t.Fatalf("DeepSeek model routed to %v", got)
	}
	if _, ok := listed("openai")[dsFlash]; ok {
		t.Fatal("DeepSeek model listed without a DeepSeek endpoint")
	}
	w = serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "No eligible upstream for this model") {
		t.Fatalf("DeepSeek model without its endpoint: HTTP %d %s", w.Code, w.Body)
	}
}

// Requests a DeepSeek model cannot serve within the request's bounds are
// refused with their own message before anything is reserved or sent.
func TestDeepSeekRefusals(t *testing.T) {
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekChatReply(10, 0, 1)))
	for _, tc := range []struct {
		name, path, body, want string
	}{
		{"D1 previous response", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","previous_response_id":"resp_1"}`, errDeepSeekPreviousResponse.Error()},
		{"D2 live web search", "/openai/v1/responses", `{"model":"deepseek-v4-pro","input":"hi","tools":[{"type":"web_search"}]}`, errDeepSeekWebSearch.Error()},
		{"D2 live web search preview", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","tools":[{"type":"web_search_preview","external_web_access":true}]}`, errDeepSeekWebSearch.Error()},
		{"D3 image generation", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","tools":[{"type":"image_generation"}]}`, errDeepSeekImageTool.Error()},
		{"D4 DeepSeek web tool on Chat", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"tools":[{"type":"deepseek_web_search"}]}`, errDeepSeekWebTools.Error()},
		{"D4 DeepSeek read tool on Responses", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","tools":[{"type":"deepseek_read_url"}]}`, errDeepSeekWebTools.Error()},
		{"D4 Anthropic web search", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`, errDeepSeekWebTools.Error()},
		{"D5 safety check", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"safety_check":{"level":"high"}}`, errDeepSeekSafetyCheck.Error()},
		{"D5 safety check extra field", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[],"safety_check":{"level":"low","x":1}}`, errDeepSeekSafetyCheck.Error()},
		{"D6 title", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","title":{"enabled":true}}`, errDeepSeekTitle.Error()},
		{"D7 Flex on Chat", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"service_tier":"flex"}`, errDeepSeekFlex.Error()},
		{"D7 Flex on Responses", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","service_tier":"flex"}`, errDeepSeekFlex.Error()},
		{"D9 metadata", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[],"metadata":"user"}`, errDeepSeekMetadata.Error()},
		{"D9 metadata on count_tokens", "/anthropic/v1/messages/count_tokens", `{"model":"deepseek-flash","messages":[],"metadata":[1]}`, errDeepSeekMetadata.Error()},
		{"user_id not a string", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"user_id":42}`, "user_id must be a string"},
		{"safety_identifier not a string", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"safety_identifier":{"id":"a"}}`, "safety_identifier must be a string"},
		{"Responses user not a string", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","user":["a"]}`, "user must be a string"},
		{"Responses user_id not a string", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","user_id":5}`, "user_id must be a string"},
		{"metadata.user_id not a string", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[],"metadata":{"user_id":7}}`, "metadata.user_id must be a string"},
		{"Messages user_id not a string", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[],"metadata":{"user_id":"carol"},"user_id":{"id":"a"}}`, "user_id must be a string"},
		{"server-side tool search", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","tools":[{"type":"tool_search","execution":"server"}]}`, errDeepSeekToolSearch.Error()},
		{"tool search without execution", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","tools":[{"type":"tool_search"}]}`, errDeepSeekToolSearch.Error()},
		{"tool search on Chat", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"tools":[{"type":"tool_search","execution":"client"}]}`, "built-in tools are not supported"},
		{"output limit", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"max_tokens":393217}`, "maximum output tokens must be within the model limit"},
		{"both output limits", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"max_tokens":10,"max_completion_tokens":10}`, "specify only one maximum output parameter"},
		{"other unmetered capability", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[],"mcp_servers":[{"url":"https://example.com"}]}`, "unsupported unmetered capability: mcp_servers"},
		{"redacted thinking", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[{"role":"assistant","content":[{"type":"redacted_thinking","data":"x"}]}]}`, "unsupported content type: redacted_thinking"},
		{"oversized encrypted content", "/openai/v1/responses", `{"model":"deepseek-flash","input":[{"type":"reasoning","summary":[],"encrypted_content":"` + strings.Repeat("e", deepseekEncryptedContentBytes+1) + `"}]}`, "encrypted_content must be a string of at most 65,536 bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, f, l := deepseekFixture(t, d)
			before := len(d.requests())
			w := serve(h, tc.path, tc.body)
			var reply struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &reply)
			if w.Code != 400 || reply.Error.Code != "invalid_request_error" || reply.Error.Message != tc.want {
				t.Fatalf("HTTP %d %s, want %q", w.Code, w.Body, tc.want)
			}
			if len(f.reservations) != 0 || len(f.settlements) != 0 || l.attempts != 0 || len(d.requests()) != before {
				t.Fatalf("a refused request reserved %d, settled %d, admitted %d or reached DeepSeek", len(f.reservations), len(f.settlements), l.attempts)
			}
		})
	}
	// The no-op forms pass, a cached-mode web search tool is removed and
	// counted, and client-side tool search is served.
	for _, tc := range []struct {
		name, path, body string
		removed          int64
	}{
		{"low safety check and no title", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[],"safety_check":{"level":"low"},"title":{"enabled":false}}`, 0},
		{"null safety check and title", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[],"safety_check":null,"title":null}`, 0},
		{"cached web search", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","tools":[{"type":"function","name":"f","parameters":{"type":"object"}},{"type":"web_search","external_web_access":false}]}`, 1},
		{"client tool search", "/openai/v1/responses", `{"model":"deepseek-flash","input":[{"role":"user","content":"weather?"},{"type":"tool_search_call","call_id":"c1","execution":"client","arguments":{"query":"weather"}},{"type":"tool_search_output","call_id":"c1","execution":"client","tools":[{"type":"function","name":"get_weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}]}],"tools":[{"type":"tool_search","execution":"client","description":"Search tools","parameters":{"type":"object","properties":{"query":{"type":"string"}}}}]}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := deepseekChatReply(10, 0, 1)
			if strings.HasSuffix(tc.path, "/responses") {
				reply = deepseekFile(t, "resp.out")
			}
			if strings.HasPrefix(tc.path, "/anthropic") {
				reply = deepseekFile(t, "am_flash.out")
			}
			d.answer(replyWith(200, "application/json", reply))
			h, f, _ := deepseekFixture(t, d)
			w := serve(h, tc.path, tc.body)
			if w.Code != 200 {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			call := d.last(t)
			if strings.Contains(call.raw, "web_search") {
				t.Fatalf("the cached web search tool reached DeepSeek: %s", call.raw)
			}
			if s := f.settlements[0]; s.Status != "completed" || s.Usage.ToolsRemoved != tc.removed {
				t.Fatalf("settlement %+v", s)
			}
		})
	}
}

// Every vendor's Chat tool loop is content: the assistant's tool_calls and the
// tool's result pass validation, as do tool definitions loaded mid-way. The
// live r2 C10 and C11b turns are accepted for DeepSeek and OpenAI models.
func TestToolLoopsPassValidationForEveryVendor(t *testing.T) {
	for _, name := range []string{"r2_C10_cc_tool_call2_with_reasoning.req.json", "r2_C11b_cc_tool_call2_reasoning_omitted.req.json"} {
		m := object([]byte(deepseekFile(t, name)))
		for _, policy := range []contentPolicy{{}, {deepseek: true}} {
			if _, err := policy.validatePayload(m, "/v1/chat/completions", "deepseek-flash"); err != nil {
				t.Errorf("%s with %+v: %v", name, policy, err)
			}
		}
		// Through the gateway, for an OpenAI model too.
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, deepseekChatReply(10, 0, 1))
		}))
		h, _ := fixture("openai", up.URL)
		body := strings.Replace(deepseekFile(t, name), `"model":"deepseek-flash"`, `"model":"model"`, 1)
		body = strings.Replace(body, `"max_tokens":512`, `"max_tokens":100`, 1)
		if w := serve(h, "/openai/v1/chat/completions", body); w.Code != 200 {
			t.Errorf("%s on an OpenAI model: HTTP %d %s", name, w.Code, w.Body)
		}
		up.Close()
	}
	custom := object([]byte(`{"messages":[{"role":"assistant","tool_calls":[{"id":"c1","type":"custom","custom":{"name":"apply_patch","input":"*** Begin Patch"}}]}]}`))
	if err := validatePayload(custom, "/v1/chat/completions"); err != nil {
		t.Errorf("custom tool call: %v", err)
	}
	// A tool type outside tool_calls is still not content.
	if err := validatePayload(object([]byte(`{"messages":[{"role":"user","content":[{"type":"function","name":"x"}]}]}`)), "/v1/chat/completions"); err == nil {
		t.Error("a function part in user content was accepted")
	}
	// JSON schemas are not inspected: their "type" is not a content type.
	addition := object([]byte(`{"messages":[{"role":"system","content":[{"type":"tool_addition","tool":{"type":"tool_reference","name":"get_weather"},"tools":[{"name":"get_weather","input_schema":{"type":"object","properties":{"city":{"type":"string"}}}}]}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"tool_reference","tool_name":"get_weather"}]}]}]}`))
	if _, err := (contentPolicy{deepseek: true}).validatePayload(addition, "/v1/messages", "deepseek-flash"); err != nil {
		t.Errorf("tool_addition for DeepSeek: %v", err)
	}
	if err := validatePayload(addition, "/v1/messages"); err == nil {
		t.Error("tool_addition accepted for a Claude model")
	}
}

// DeepSeek models accept what DeepSeek bills as ordinary input: replayed
// reasoning items, one-hour cache writes, context_management and tool
// loading blocks. OpenAI and Anthropic models still refuse them.
func TestDeepSeekContentPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
	}{
		{"reasoning item replay", "/v1/responses", deepseekFile(t, "r3_R2.req.json")},
		{"reasoning summary", "/v1/responses", `{"input":[{"type":"reasoning","summary":[{"type":"summary_text","text":"s"}],"content":[{"type":"reasoning_text","text":"r"}]}]}`},
		{"one-hour cache write", "/v1/messages", `{"cache_control":{"type":"ephemeral","ttl":"1h"},"system":[{"type":"text","text":"s","cache_control":{"type":"ephemeral","ttl":"1h"}}],"tools":[{"name":"t","input_schema":{"type":"object"},"cache_control":{"type":"ephemeral","ttl":"1h"}}],"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral","ttl":"1h"}}]}]}`},
		{"context management", "/v1/messages", `{"context_management":{"edits":[{"type":"clear_tool_uses_20250919"}]},"messages":[]}`},
		{"context management on count_tokens", "/v1/messages/count_tokens", `{"context_management":{"edits":[]},"messages":[]}`},
		{"tool reference", "/v1/messages", `{"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"tool_reference","tool_name":"get_weather"}]}]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := object([]byte(tc.body))
			if _, err := (contentPolicy{deepseek: true}).validatePayload(m, tc.path, "deepseek-flash"); err != nil {
				t.Fatalf("refused for DeepSeek: %v", err)
			}
			if err := validatePayload(object([]byte(tc.body)), tc.path); err == nil {
				t.Fatal("accepted for another vendor's model")
			}
		})
	}
	// Other references stay refused for DeepSeek models too.
	for _, body := range []string{
		`{"input":[{"type":"input_file","file_id":"file_1"}]}`,
		`{"input":[{"type":"reasoning","encrypted_content":42}]}`,
		`{"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"x","cache_key":"k"}]}]}`,
	} {
		if _, err := (contentPolicy{deepseek: true}).validatePayload(object([]byte(body)), "/v1/responses", "deepseek-flash"); err == nil {
			t.Errorf("accepted for DeepSeek: %s", body)
		}
	}
}

// The upstream body of each format: Chat sends max_tokens only and drops
// stream_options from a request that is not streamed, every format carries
// the gateway's end-user ID in DeepSeek's field and no client identifier,
// Responses replays reasoning without encrypted_content, and Messages drops
// context_management. Anthropic workspaces and betas never reach DeepSeek,
// whose key goes as a Bearer token on both formats. Request inspection keeps
// the client's own body.
func TestDeepSeekUpstreamBodiesAndHeaders(t *testing.T) {
	d := newFakeDeepSeek(t, nil)
	for _, tc := range []struct {
		name, path, body, reply string
		check                   func(t *testing.T, call deepseekCall)
	}{
		{"Chat", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}],"max_completion_tokens":24,"stream_options":{"include_usage":true},"user":"alice@example.com","safety_identifier":"hash-of-alice"}`, deepseekChatReply(10, 0, 1),
			func(t *testing.T, call deepseekCall) {
				b := call.body
				if string(b["max_tokens"]) != "24" || b["max_completion_tokens"] != nil || b["stream_options"] != nil || b["user"] != nil || b["safety_identifier"] != nil {
					t.Fatalf("body %s", call.raw)
				}
				// safety_identifier precedes user.
				if str(b["user_id"]) != isolationID("hash-of-alice") || str(b["service_tier"]) != "default" || str(b["model"]) != dsFlash {
					t.Fatalf("user_id %s tier %s", b["user_id"], b["service_tier"])
				}
			}},
		{"Chat stream", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}],"stream":true,"user_id":"end-user-1","user":"alice"}`, deepseekFile(t, "cc_flash_stream_nousage.out"),
			func(t *testing.T, call deepseekCall) {
				b := call.body
				if string(b["max_tokens"]) != "65536" || string(object(b["stream_options"])["include_usage"]) != "true" || str(b["user_id"]) != isolationID("end-user-1") || b["user"] != nil {
					t.Fatalf("body %s", call.raw)
				}
			}},
		{"Responses", "/openai/v1/responses", deepseekFile(t, "r3_R2.req.json")[:len(deepseekFile(t, "r3_R2.req.json"))-1] + `, "user": "bob", "safety_identifier": "sid"}`, deepseekFile(t, "r3_R2.out"),
			func(t *testing.T, call deepseekCall) {
				b := call.body
				if str(b["user"]) != isolationID("bob") || b["safety_identifier"] != nil || strings.Contains(call.raw, "encrypted_content") || string(b["max_output_tokens"]) != "200" {
					t.Fatalf("body %s", call.raw)
				}
				if !strings.Contains(call.raw, `"reasoning_text"`) {
					t.Fatal("the reasoning item was not replayed")
				}
			}},
		{"Messages", "/anthropic/v1/messages", `{"model":"deepseek-v4-pro","max_tokens":1024,"messages":[{"role":"user","content":"hi"}],"metadata":{"user_id":"carol","note":"kept"},"context_management":{"edits":[]}}`, deepseekFile(t, "am_flash.out"),
			func(t *testing.T, call deepseekCall) {
				b, meta := call.body, object(call.body["metadata"])
				if str(meta["user_id"]) != isolationID("carol") || str(meta["note"]) != "kept" || b["context_management"] != nil || string(b["max_tokens"]) != "1024" || str(b["service_tier"]) != "standard_only" {
					t.Fatalf("body %s", call.raw)
				}
			}},
		{"Messages without metadata", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, deepseekFile(t, "am_flash.out"),
			func(t *testing.T, call deepseekCall) {
				if str(object(call.body["metadata"])["user_id"]) != isolationID("") {
					t.Fatalf("body %s", call.raw)
				}
			}},
		{"count_tokens", "/anthropic/v1/messages/count_tokens", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}],"metadata":{"user_id":"dave"},"context_management":{"edits":[]}}`, `{"input_tokens":38}`,
			func(t *testing.T, call deepseekCall) {
				b := call.body
				if b["metadata"] != nil || b["context_management"] != nil || b["service_tier"] != nil || b["max_tokens"] != nil {
					t.Fatalf("body %s", call.raw)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contentType := "application/json"
			if strings.Contains(tc.body, `"stream":true`) {
				contentType = "text/event-stream"
			}
			d.answer(replyWith(200, contentType, tc.reply))
			h, f, _ := deepseekFixture(t, d)
			// A workspace on the key and a client's beta flags reach no DeepSeek route.
			f.credentials[0].WorkspaceID = "wrkspc_Configured"
			r := newRequest(tc.path, tc.body)
			r.Header.Set("Anthropic-Beta", "interleaved-thinking-2025-05-14, context-management-2025-06-27")
			r.Header.Set("Anthropic-Workspace-Id", "wrkspc_Client")
			w := serveRequest(h, r)
			if w.Code != 200 {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			call := d.last(t)
			if call.header.Get("Authorization") != "Bearer upstream-secret" || call.header.Get("X-Api-Key") != "" || call.header.Get("Anthropic-Beta") != "" || call.header.Get("Anthropic-Workspace-Id") != "" {
				t.Fatalf("headers %v", call.header)
			}
			if strings.HasPrefix(tc.path, "/anthropic") && call.header.Get("Anthropic-Version") != "2023-06-01" {
				t.Fatalf("Anthropic-Version %q", call.header.Get("Anthropic-Version"))
			}
			tc.check(t, call)
			if got := f.payloads[w.Header().Get("X-Request-Id")].Request.Body; got != tc.body {
				t.Fatalf("inspection kept %s", got)
			}
		})
	}
}

// A client's top-level user_id is an end-user field on Responses and
// Messages too, after the format's own fields: it is folded into the
// end-user ID DeepSeek receives and removed, so DeepSeek never sees it next
// to that ID. count_tokens, which sends no ID, drops it as well.
func TestDeepSeekTopLevelUserID(t *testing.T) {
	d := newFakeDeepSeek(t, nil)
	responsesID := func(b map[string]json.RawMessage) string { return str(b["user"]) }
	messagesID := func(b map[string]json.RawMessage) string { return str(object(b["metadata"])["user_id"]) }
	for _, tc := range []struct {
		name, path, body, reply, want string
		id                            func(map[string]json.RawMessage) string
	}{
		{"Responses", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","user_id":"frank"}`, deepseekFile(t, "resp.out"), isolationID("frank"), responsesID},
		{"Responses user first", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","user_id":"frank","user":"bob"}`, deepseekFile(t, "resp.out"), isolationID("bob"), responsesID},
		{"Responses safety_identifier first", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","user_id":"frank","safety_identifier":"sid"}`, deepseekFile(t, "resp.out"), isolationID("sid"), responsesID},
		{"Responses empty user", "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","user":"","user_id":"frank"}`, deepseekFile(t, "resp.out"), isolationID("frank"), responsesID},
		{"Messages", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"user_id":"gina"}`, deepseekFile(t, "am_flash.out"), isolationID("gina"), messagesID},
		{"Messages metadata first", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"metadata":{"user_id":"carol","note":"kept"},"user_id":"gina"}`, deepseekFile(t, "am_flash.out"), isolationID("carol"), messagesID},
		{"count_tokens", "/anthropic/v1/messages/count_tokens", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}],"user_id":"gina"}`, `{"input_tokens":5}`, "", messagesID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.answer(replyWith(200, "application/json", tc.reply))
			h, f, _ := deepseekFixture(t, d)
			w := serve(h, tc.path, tc.body)
			if w.Code != 200 {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			call := d.last(t)
			if _, sent := call.body["user_id"]; sent || tc.id(call.body) != tc.want || strings.Contains(call.raw, "frank") || strings.Contains(call.raw, "gina") {
				t.Fatalf("DeepSeek received %s", call.raw)
			}
			if got := f.payloads[w.Header().Get("X-Request-Id")].Request.Body; got != tc.body {
				t.Fatalf("inspection kept %s", got)
			}
		})
	}
	// A legacy route at DeepSeek's host applies the same rewrite.
	h, _ := legacyFixture(t, d)
	d.answer(replyWith(200, "application/json", deepseekFile(t, "am_flash.out")))
	if w := serve(h, "/anthropic/v1/messages", `{"model":"ds-legacy","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"user_id":"hank"}`); w.Code != 200 {
		t.Fatalf("legacy route: HTTP %d %s", w.Code, w.Body)
	}
	if call := d.last(t); call.body["user_id"] != nil || messagesID(call.body) != isolationID("hank") {
		t.Fatalf("legacy route sent %s", call.raw)
	}
}

// Every encrypted_content that the content policy accepts for a DeepSeek
// model is removed before DeepSeek receives the request, wherever it sits in
// the content, an escaped key included. What the policy does not inspect
// keeps such a key: tool call arguments and inputs, loaded tool definitions
// and tool schemas.
func TestDeepSeekRemovesEveryEncryptedContent(t *testing.T) {
	d := newFakeDeepSeek(t, nil)
	for _, tc := range []struct {
		name, path, body, reply string
		keep                    []string
	}{
		{"Responses", "/openai/v1/responses", `{"model":"deepseek-flash","input":[` +
			`{"type":"reasoning","summary":[{"type":"summary_text","text":"s","encrypted_content":"ENC-1"}],"encrypted_content":"ENC-2"},` +
			`{"type":"message","role":"user","content":[{"type":"input_text","text":"hi","encrypted_content":"ENC-3"}],"encrypted_content":"ENC-4"},` +
			`{"type":"function_call","call_id":"c1","name":"f","arguments":"{\"encrypted_content\":\"KEEP-1\"}","encrypted_content":"ENC-5"},` +
			`{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"r","encrypted_content":"ENC-6"}]},` +
			`{"type":"message","role":"user","content":[{"type":"input_text","text":"x","encrypted` + "\\u005f" + `content":"ENC-7"}]},` +
			`{"type":"tool_search_call","call_id":"c2","execution":"client","arguments":{"query":"q","encrypted_content":"KEEP-2"}},` +
			`{"type":"tool_search_output","call_id":"c2","execution":"client","tools":[{"type":"function","name":"g","parameters":{"type":"object","properties":{"encrypted_content":{"type":"string"}}},"encrypted_content":"KEEP-3"}]}],` +
			`"tools":[{"type":"function","name":"g","parameters":{"type":"object","properties":{"encrypted_content":{"type":"string","description":"KEEP-4"}}}}]}`,
			deepseekFile(t, "resp.out"), []string{"KEEP-1", "KEEP-2", "KEEP-3", "KEEP-4"}},
		{"Messages", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":10,` +
			`"system":[{"type":"text","text":"sys","encrypted_content":"ENC-8"}],"messages":[` +
			`{"role":"user","content":[{"type":"text","text":"hi","encrypted_content":"ENC-9"}]},` +
			`{"role":"assistant","content":[{"type":"thinking","thinking":"t","signature":"sig","encrypted_content":"ENC-10"},{"type":"tool_use","id":"t1","name":"f","input":{"encrypted_content":"KEEP-5"}}]},` +
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"r","encrypted_content":"ENC-11"}]}]}],` +
			`"tools":[{"name":"f","input_schema":{"type":"object","properties":{"encrypted_content":{"type":"string","description":"KEEP-6"}}}}]}`,
			deepseekFile(t, "am_flash.out"), []string{"KEEP-5", "KEEP-6"}},
		{"Chat", "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[` +
			`{"role":"user","content":[{"type":"text","text":"hi","encrypted_content":"ENC-12"}]},` +
			`{"role":"assistant","content":"ok","encrypted_content":"ENC-13","tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{}"},"encrypted_content":"ENC-14"}]},` +
			`{"role":"tool","tool_call_id":"c1","content":"r"}]}`,
			deepseekChatReply(10, 0, 1), nil},
		{"count_tokens", "/anthropic/v1/messages/count_tokens", `{"model":"deepseek-flash","system":"s","messages":[{"role":"user","content":[{"type":"text","text":"hi","encrypted_content":"ENC-15"}]}]}`,
			`{"input_tokens":5}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.answer(replyWith(200, "application/json", tc.reply))
			h, f, _ := deepseekFixture(t, d)
			w := serve(h, tc.path, tc.body)
			if w.Code != 200 {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			call := d.last(t)
			if strings.Contains(call.raw, "ENC-") {
				t.Fatalf("encrypted_content reached DeepSeek: %s", call.raw)
			}
			for _, kept := range tc.keep {
				if !strings.Contains(call.raw, kept) {
					t.Fatalf("%s was removed: %s", kept, call.raw)
				}
			}
			if got := f.payloads[w.Header().Get("X-Request-Id")].Request.Body; got != tc.body {
				t.Fatalf("inspection kept %s", got)
			}
		})
	}
	// Content without encrypted_content keeps its items as they were.
	input := json.RawMessage(`[{"type":"message","role":"user","content":"a \"quoted\" line\nand more"},{"type":"reasoning","summary":[],"encrypted_content":"x"}]`)
	out, changed := withoutEncryptedContent(input)
	if !changed || !strings.HasPrefix(string(out), `[{"type":"message","role":"user","content":"a \"quoted\" line\nand more"},`) {
		t.Fatalf("rewritten input %s", out)
	}
	if out, changed = withoutEncryptedContent(json.RawMessage(`"plain text input"`)); changed || string(out) != `"plain text input"` {
		t.Fatalf("a string input became %s", out)
	}
	// A rewritten item keeps its numbers exactly.
	if out, changed = withoutEncryptedContent(json.RawMessage(`[{"type":"reasoning","n":12345678901234567890,"f":1.50,"encrypted_content":"x"}]`)); !changed || string(out) != `[{"f":1.50,"n":12345678901234567890,"type":"reasoning"}]` {
		t.Fatalf("rewritten item %s", out)
	}
	// Only a \u escape spells a letter or underscore of the key otherwise.
	for _, key := range []string{`\u0065ncrypted_content`, `encrypted\u005Fcontent`, `\u0065\u006e\u0063rypted_conten\u0074`} {
		raw := json.RawMessage(`[{"type":"message","role":"user","content":"a\nb","` + key + `":"e"}]`)
		if out, changed := withoutEncryptedContent(raw); !changed || string(out) != `[{"content":"a\nb","role":"user","type":"message"}]` {
			t.Errorf("%s: %s", key, out)
		}
	}
	unchanged := json.RawMessage(`[{"type":"message","role":"user","content":"a \\u0065 \"b\"\n\t","x":"\/"}]`)
	if out, changed := withoutEncryptedContent(unchanged); changed || string(out) != string(unchanged) {
		t.Errorf("unchanged content became %s", out)
	}
}

// One DeepSeek model's body is written once, already in DeepSeek's form, and
// no other copy of the request is kept for its routes.
func TestDeepSeekBodyIsWrittenOnce(t *testing.T) {
	h, f, _ := deepseekFixture(t, nil)
	p := plan{provider: "openai", path: "/v1/chat/completions", key: f.key}
	r := newRequest("/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}],"max_completion_tokens":5}`)
	if err := h.prepare(r, &p, f.models); err != nil {
		t.Fatal(err)
	}
	if !p.deepseekBody || p.fields != nil {
		t.Fatalf("plan keeps the fields %v, rewritten %v", p.fields, p.deepseekBody)
	}
	for _, c := range []candidate{{deepseek: true}, {deepseek: true, credential: domain.Credential{ID: "other"}}} {
		body, err := p.upstreamBody(c, h.identityKey)
		if err != nil || &body[0] != &p.body[0] {
			t.Fatal("a route rewrote the body again")
		}
	}
	if b := object(p.body); string(b["max_tokens"]) != "5" || b["max_completion_tokens"] != nil {
		t.Fatalf("body %s", p.body)
	}
}

// Without its key for end-user IDs, the gateway sends DeepSeek nothing that
// would share a prompt cache across tenants: a DeepSeek model is refused
// before anything is reserved, and a legacy route is not sent.
func TestDeepSeekNeedsItsIdentityKey(t *testing.T) {
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekChatReply(10, 0, 1)))
	h, f, _ := deepseekFixture(t, d)
	h.identityKey = nil
	w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "configuration_unavailable") || !strings.Contains(w.Body.String(), "DeepSeek tenant isolation is not configured.") || len(f.reservations) != 0 || len(d.requests()) != 0 {
		t.Fatalf("HTTP %d %s, %d reservations", w.Code, w.Body, len(f.reservations))
	}
	// count_tokens carries no end-user ID and needs no key.
	d.answer(replyWith(200, "application/json", `{"input_tokens":5}`))
	if w = serve(h, "/anthropic/v1/messages/count_tokens", `{"model":"deepseek-flash","messages":[]}`); w.Code != 200 {
		t.Fatalf("count_tokens: HTTP %d %s", w.Code, w.Body)
	}
	lh, lf := legacyFixture(t, d)
	lh.identityKey = nil
	w = serve(lh, "/anthropic/v1/messages", `{"model":"ds-legacy","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "configuration_unavailable") || len(d.requests()) != 1 {
		t.Fatalf("legacy route: HTTP %d %s", w.Code, w.Body)
	}
	if s := lf.settlements[0]; s.Status != "not_sent" || s.ErrorCode != "configuration_unavailable" {
		t.Fatalf("legacy settlement %+v", s)
	}
}

// legacyFixture serves another vendor's model, upstream deepseek-v4-pro, only
// through a legacy Anthropic-provider endpoint at DeepSeek's host.
func legacyFixture(t *testing.T, d *fakeDeepSeek) (*Handler, *fakeRepo) {
	t.Helper()
	h, f, _ := deepseekFixture(t, d)
	f.models = []domain.Model{{ID: "ds-legacy", Name: "Legacy", Provider: "anthropic", UpstreamModel: dsPro, Enabled: true, InputRate: 1_320_000, OutputRate: 3_960_000, CachedRate: 44_000, CostInputRate: 1_320_000, CostOutputRate: 3_960_000, CostCachedRate: 44_000, MaxOutputTokens: 32000, Version: 1}}
	f.endpoints = []domain.Endpoint{{ID: "legacy", Provider: "anthropic", BaseURL: "https://api.deepseek.com/anthropic", AuthMode: "x-api-key", Enabled: true}}
	f.credentials = []domain.Credential{{ID: "legacy-key", EndpointID: "legacy", Secret: "legacy-secret", WorkspaceID: "wrkspc_Legacy", Enabled: true, BudgetMicros: 1_000_000_000}}
	return h, f
}

// A legacy endpoint at DeepSeek's host gets DeepSeek's route rules for
// another vendor's model: the rewrite, no workspace or beta header, and a
// Messages hold at DeepSeek's output limit within its context window.
func TestDeepSeekLegacyHostRoute(t *testing.T) {
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekFile(t, "am_flash.out")))
	h, f := legacyFixture(t, d)
	body := `{"model":"ds-legacy","max_tokens":32000,"messages":[{"role":"user","content":"hi"}],"metadata":{"user_id":"erin"}}`
	r := newRequest("/anthropic/v1/messages", body)
	r.Header.Set("Anthropic-Beta", "interleaved-thinking-2025-05-14")
	if w := serveRequest(h, r); w.Code != 200 {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
	call := d.last(t)
	if call.header.Get("Anthropic-Beta") != "" || call.header.Get("Anthropic-Workspace-Id") != "" || call.header.Get("X-Api-Key") != "legacy-secret" {
		t.Fatalf("headers %v", call.header)
	}
	if str(object(call.body["metadata"])["user_id"]) != isolationID("erin") {
		t.Fatalf("body %s", call.raw)
	}
	// DeepSeek may raise a thinking request's output to 393,216 tokens.
	input := int64(2*len(body) + 4096)
	want, _, _ := deepseekEstimate(input, domain.DeepSeekOutputLimit, domain.DeepSeekContextWindow, f.models[0])
	if got := f.reservations[0].Request.ReservedMicros; got != want {
		t.Fatalf("hold %d, want %d", got, want)
	}
	// With thinking off, the client's limit is the bound.
	w := serve(h, "/anthropic/v1/messages", `{"model":"ds-legacy","max_tokens":32000,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 200 {
		t.Fatalf("HTTP %d", w.Code)
	}
	estimated, _, _ := estimate(int64(2*len(`{"model":"ds-legacy","max_tokens":32000,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"hi"}]}`)+4096), 32000, f.models[0])
	if got := f.reservations[1].Request.ReservedMicros; got != estimated {
		t.Fatalf("thinking-off hold %d, want %d", got, estimated)
	}
	// An invalid request DeepSeek refuses costs nothing.
	d.answer(replyWith(422, "application/json", `{"type":"error","error":{"type":"invalid_request_error","message":"bad (request_id: 7fe593fd-e9e8-45a6-8720-8b798721c0f4)"}}`))
	serve(h, "/anthropic/v1/messages", body)
	if s := f.settlements[2]; s.Status != "failed" || s.ErrorCode != "upstream_422" || !s.Usage.Known {
		t.Fatalf("settlement %+v", s)
	}
}

// A model published with default_thinking "disabled" runs a request that
// names no reasoning mode with thinking off, sent explicitly, with the
// non-thinking default output and no Messages ceiling hold. A request that
// names a mode keeps it.
func TestDeepSeekDefaultThinking(t *testing.T) {
	d := newFakeDeepSeek(t, nil)
	for _, tc := range []struct {
		name, path, body, reply string
		injected                bool
		check                   func(call deepseekCall) bool
	}{
		{"Chat", "/openai/v1/chat/completions", `{"model":"deepseek-chat","messages":[]}`, deepseekChatReply(5, 0, 1), true,
			func(c deepseekCall) bool {
				return string(c.body["thinking"]) == `{"type":"disabled"}` && string(c.body["max_tokens"]) == "8192"
			}},
		{"Chat naming an effort", "/openai/v1/chat/completions", `{"model":"deepseek-chat","messages":[],"reasoning_effort":"high"}`, deepseekChatReply(5, 0, 1), false,
			func(c deepseekCall) bool { return c.body["thinking"] == nil && string(c.body["max_tokens"]) == "65536" }},
		{"Responses", "/openai/v1/responses", `{"model":"deepseek-chat","input":"hi","reasoning":{"summary":"auto"}}`, deepseekFile(t, "resp.out"), true,
			func(c deepseekCall) bool {
				r := object(c.body["reasoning"])
				return str(r["effort"]) == "none" && str(r["summary"]) == "auto" && string(c.body["max_output_tokens"]) == "8192"
			}},
		{"Messages", "/anthropic/v1/messages", `{"model":"deepseek-chat","max_tokens":100,"messages":[]}`, deepseekFile(t, "am_flash.out"), true,
			func(c deepseekCall) bool { return string(c.body["thinking"]) == `{"type":"disabled"}` }},
		{"Messages naming thinking", "/anthropic/v1/messages", `{"model":"deepseek-chat","max_tokens":100,"thinking":{"type":"enabled"},"messages":[]}`, deepseekFile(t, "am_flash.out"), false,
			func(c deepseekCall) bool { return string(c.body["thinking"]) == `{"type":"enabled"}` }},
		{"count_tokens", "/anthropic/v1/messages/count_tokens", `{"model":"deepseek-chat","messages":[]}`, `{"input_tokens":12}`, true,
			func(c deepseekCall) bool { return string(c.body["thinking"]) == `{"type":"disabled"}` }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.answer(replyWith(200, "application/json", tc.reply))
			h, f, _ := deepseekFixture(t, d)
			alias := deepseekModel(dsFlash)
			alias.ID, alias.DefaultThinking = "deepseek-chat", domain.DefaultThinkingDisabled
			f.models = []domain.Model{alias}
			if w := serve(h, tc.path, tc.body); w.Code != 200 {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			if call := d.last(t); !tc.check(call) {
				t.Fatalf("body %s", call.raw)
			}
			if tc.path == "/anthropic/v1/messages" && tc.injected {
				want, _, _ := deepseekEstimate(int64(2*len(tc.body)+4096), 100, domain.DeepSeekContextWindow, alias)
				if got := f.reservations[0].Request.ReservedMicros; got != want {
					t.Fatalf("hold %d, want %d without the ceiling", got, want)
				}
			}
		})
	}
}

// An image sent to a DeepSeek model without image input passes the usual
// validation and stays in the hold, and DeepSeek receives the text
// "[Unsupported Image]" in its place on every format, nested ones included.
// A model with image input receives the image.
func TestDeepSeekImagesForTextOnlyModels(t *testing.T) {
	png := base64.StdEncoding.EncodeToString(fixtureImage(t, "png", 64, 64))
	dataURL := "data:image/png;base64," + png
	d := newFakeDeepSeek(t, nil)
	for _, tc := range []struct {
		name, path, body, reply string
		images                  int64
	}{
		{"Chat", "/openai/v1/chat/completions", `{"model":"MODEL","messages":[{"role":"user","content":[{"type":"text","text":"colour?"},{"type":"image_url","image_url":{"url":"` + dataURL + `"}}]}]}`, deepseekChatReply(20, 0, 1), 1},
		{"Responses", "/openai/v1/responses", `{"model":"MODEL","input":[{"role":"user","content":[{"type":"input_image","image_url":"` + dataURL + `"}]},{"type":"function_call","call_id":"c1","name":"shot","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":[{"type":"input_image","image_url":"https://example.com/a.png","detail":"low"}]}]}`, deepseekFile(t, "resp.out"), 2},
		{"Messages", "/anthropic/v1/messages", `{"model":"MODEL","max_tokens":10,"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + png + `"},"cache_control":{"type":"ephemeral"}},{"type":"tool_result","tool_use_id":"t1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + png + `"}}]}]}]}`, deepseekFile(t, "am_flash.out"), 2},
		{"count_tokens", "/anthropic/v1/messages/count_tokens", `{"model":"MODEL","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + png + `"}}]}]}`, `{"input_tokens":30}`, 1},
	} {
		for _, model := range []string{dsPro, dsFlash} {
			t.Run(tc.name+"/"+model, func(t *testing.T) {
				d.answer(replyWith(200, "application/json", tc.reply))
				h, f, _ := deepseekFixture(t, d)
				if w := serve(h, tc.path, strings.ReplaceAll(tc.body, "MODEL", model)); w.Code != 200 {
					t.Fatalf("HTTP %d %s", w.Code, w.Body)
				}
				call, s := d.last(t), f.settlements[0]
				replaced := strings.Count(call.raw, deepseekUnsupportedImage)
				if model == dsFlash {
					if replaced != 0 || s.Usage.ImagesRemoved != 0 || !strings.Contains(call.raw, png[:40]) && !strings.Contains(call.raw, "example.com") {
						t.Fatalf("flash lost its images: %s", call.raw)
					}
					return
				}
				if int64(replaced) != tc.images || s.Usage.ImagesRemoved != tc.images || strings.Contains(call.raw, png[:40]) || strings.Contains(call.raw, "example.com/a.png") {
					t.Fatalf("%d replaced, usage %+v: %s", replaced, s.Usage, call.raw)
				}
				if tc.name == "Messages" && !strings.Contains(call.raw, `{"cache_control":{"type":"ephemeral"},"text":"[Unsupported Image]","type":"text"}`) {
					t.Fatalf("the image's cache breakpoint was lost: %s", call.raw)
				}
				if tc.name == "Responses" && !strings.Contains(call.raw, `{"text":"[Unsupported Image]","type":"input_text"}`) {
					t.Fatalf("Responses replacement: %s", call.raw)
				}
			})
		}
	}
}
