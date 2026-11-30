package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

type discoveryRoundTrip func(*http.Request) (*http.Response, error)

func (f discoveryRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func discoveryResponse(status int, body string, headers http.Header) *http.Response {
	if headers == nil {
		headers = http.Header{}
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: headers}
}

const discoverySecret = "sk-discovery-test-private-secret"
const discoveryOrgID = "01234567-89ab-cdef-0123-456789abcdef"
const discoveryModels = `{"data":[{"id":"claude-test","display_name":"Claude Test","max_tokens":16384}],"has_more":false}`

func discoveryEndpoint(provider string) domain.Endpoint {
	return domain.Endpoint{ID: provider + "-test", Name: "Test upstream", Provider: provider, BaseURL: "https://api." + provider + ".com", Enabled: true}
}
func discoveryClientFor(t *testing.T, handler func(*http.Request) *http.Response) *http.Client {
	t.Helper()
	return &http.Client{Transport: discoveryRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.Body != nil {
			t.Fatal("discovery issued a non-GET or nonempty request")
		}
		return handler(r), nil
	}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func TestDiscoveryCustomHostsUseOnlyCatalogAndConservativeDefaults(t *testing.T) {
	for _, tc := range []struct{ provider, auth string }{{"openai", "bearer"}, {"openai", "x-api-key"}, {"anthropic", "bearer"}, {"anthropic", "x-api-key"}} {
		t.Run(tc.provider+"_"+tc.auth, func(t *testing.T) {
			endpoint := discoveryEndpoint(tc.provider)
			endpoint.BaseURL, endpoint.AuthMode = "https://compatible.example/v1", tc.auth
			credential := domain.Credential{Secret: discoverySecret}
			if tc.provider == "anthropic" {
				credential.WorkspaceID = "wrkspc_Selected"
			}
			var calls int
			client := discoveryClientFor(t, func(r *http.Request) *http.Response {
				calls++
				if r.URL.Path != "/v1/models" || r.Header.Get("Anthropic-Beta") != "" {
					t.Fatal("custom host received an admin or beta request")
				}
				if tc.auth == "bearer" {
					if r.Header.Get("Authorization") != "Bearer "+discoverySecret || r.Header.Get("X-Api-Key") != "" {
						t.Fatal("Bearer authentication was not isolated")
					}
				} else if r.Header.Get("X-Api-Key") != discoverySecret || r.Header.Get("Authorization") != "" {
					t.Fatal("x-api-key authentication was not isolated")
				}
				if tc.provider == "anthropic" {
					if r.Header.Get("Anthropic-Version") != "2023-06-01" || r.Header.Get("Anthropic-Workspace-Id") != credential.WorkspaceID {
						t.Fatal("Anthropic version or selected workspace missing")
					}
				} else if r.Header.Get("Anthropic-Version") != "" || r.Header.Get("Anthropic-Workspace-Id") != "" {
					t.Fatal("Anthropic metadata leaked into OpenAI")
				}
				return discoveryResponse(200, discoveryModels, http.Header{"Anthropic-Ratelimit-Requests-Limit": {"999999"}, "Anthropic-Ratelimit-Tokens-Limit": {"99999999"}})
			})
			result, err := discoverCredential(context.Background(), endpoint, credential, false, client)
			if err != nil || result.Status != "verified" || calls != 1 || result.Defaults.RPM != 60 || result.Defaults.TPM != 100000 || result.LimitsSource != "default" {
				t.Fatalf("unexpected discovery result: %+v err=%v calls=%d", result, err, calls)
			}
			if len(result.Models) != 1 || result.Models[0].MaxOutputTokens != 16384 || result.Defaults.BudgetMicros != 0 || result.Defaults.QuotaGroup != "auto:"+endpoint.ID {
				t.Fatal("model metadata or local defaults incorrect")
			}
			raw, _ := json.Marshal(result)
			if strings.Contains(string(raw), discoverySecret) {
				t.Fatal("discovery exposed an API key")
			}
		})
	}
}

func TestDiscoveryOfficialAnthropicScopedKeyDoesNotRequireAdminPermission(t *testing.T) {
	client := discoveryClientFor(t, func(r *http.Request) *http.Response {
		if r.URL.Path == "/v1/models" {
			return discoveryResponse(200, discoveryModels, http.Header{"Anthropic-Workspace-Id": {"wrkspc_Scoped"}, "Anthropic-Organization-Id": {discoveryOrgID}})
		}
		if r.Header.Get("Anthropic-Workspace-Id") != "" {
			t.Fatal("admin metadata received inference workspace header")
		}
		return discoveryResponse(403, discoverySecret, nil)
	})
	result, err := discoverCredential(context.Background(), discoveryEndpoint("anthropic"), domain.Credential{Secret: discoverySecret}, false, client)
	if err != nil || result.Status != "verified" || result.WorkspaceID != "wrkspc_Scoped" || result.OrganizationID != discoveryOrgID || result.LimitsSource != "default" {
		t.Fatalf("scoped key was rejected or misclassified: %+v %v", result, err)
	}
	if !strings.HasPrefix(result.Defaults.QuotaGroup, "auto:anthropic:org:") {
		t.Fatal("organization-wide quota group not suggested")
	}
}

func TestDiscoveryWorkspaceSelectionRequiresCompleteList(t *testing.T) {
	for _, tc := range []struct {
		name           string
		initialSuccess bool
		multiple       bool
		truncated      bool
	}{
		{name: "one workspace after auth rejection"},
		{name: "one workspace after unscoped catalog success", initialSuccess: true},
		{name: "multiple workspaces", multiple: true},
		{name: "unscoped catalog success still requires selection", initialSuccess: true, multiple: true},
		{name: "truncated workspace list never auto selects", initialSuccess: true, truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var selectedCalls, workspacePages int
			client := discoveryClientFor(t, func(r *http.Request) *http.Response {
				switch r.URL.Path {
				case "/v1/models":
					if r.Header.Get("Anthropic-Workspace-Id") == "wrkspc_Default" {
						selectedCalls++
						return discoveryResponse(200, discoveryModels, nil)
					}
					if tc.initialSuccess {
						return discoveryResponse(200, discoveryModels, nil)
					}
					return discoveryResponse(400, `{"error":"workspace required"}`, nil)
				case "/v1/organizations/me":
					return discoveryResponse(200, `{"id":"`+discoveryOrgID+`"}`, nil)
				case "/v1/organizations/workspaces":
					workspacePages++
					if r.URL.Query().Get("include_default") != "true" {
						t.Fatal("default workspace excluded from discovery")
					}
					if tc.truncated {
						return discoveryResponse(200, `{"data":[{"id":"wrkspc_Default","name":"Default"}],"has_more":true,"last_id":"same"}`, nil)
					}
					if r.URL.Query().Get("after_id") == "first" {
						return discoveryResponse(200, `{"data":[{"id":"wrkspc_Other","name":"Other"}],"has_more":false}`, nil)
					}
					if tc.multiple {
						return discoveryResponse(200, `{"data":[{"id":"wrkspc_Default","name":"Default"}],"has_more":true,"last_id":"first"}`, nil)
					}
					return discoveryResponse(200, `{"data":[{"id":"wrkspc_Default","name":"Default"},{"id":"wrkspc_Old","name":"Old","archived_at":"2020-01-01"}],"has_more":false}`, nil)
				default:
					return discoveryResponse(403, "", nil)
				}
			})
			result, err := discoverCredential(context.Background(), discoveryEndpoint("anthropic"), domain.Credential{Secret: discoverySecret}, false, client)
			if tc.truncated {
				if err == nil || selectedCalls != 0 {
					t.Fatal("incomplete workspace enumeration was treated as a unique workspace")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.multiple {
				if result.Status != "workspace_required" || len(result.Workspaces) != 2 || selectedCalls != 0 || workspacePages != 2 {
					t.Fatalf("multiple workspace selection was not explicit: %+v", result)
				}
			} else if result.Status != "verified" || result.WorkspaceID != "wrkspc_Default" || selectedCalls != 1 {
				t.Fatalf("single complete workspace was not verified: %+v", result)
			}
		})
	}
}

func rateGroupJSON(models string, rpm, input, output string) string {
	return `{"group":{"type":"model_group"},"models":` + models + `,"limits":[{"type":"requests_per_minute","value":` + rpm + `},{"type":"input_tokens_per_minute","value":` + input + `},{"type":"output_tokens_per_minute","value":` + output + `}]}`
}

func TestDiscoveryUsesDocumentedMessagesLimitsAcrossOrganizationAndWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name, orgRPM, workspaceRPM, workspaceInput string
		workspaceDenied, partial, zero             bool
		wantRPM, wantTPM                           int
		wantSource                                 string
	}{
		// The token limit follows the input limit (ITPM), the smaller of the
		// organization's 1,000,000 and the workspace's 200,000; output limits
		// are Anthropic's own.
		{name: "minimum across both scopes", orgRPM: "400", workspaceRPM: "250", workspaceInput: "200000", wantRPM: 250, wantTPM: 200000, wantSource: "provider"},
		{name: "workspace unavailable never claims full provider scope", orgRPM: "400", workspaceDenied: true, wantRPM: 60, wantTPM: 100000, wantSource: "default"},
		{name: "partial limiter coverage uses conservative fallback", orgRPM: "400", workspaceRPM: "250", workspaceInput: "null", partial: true, wantRPM: 250, wantTPM: 100000, wantSource: "default"},
		{name: "explicit zero disables rather than treats unlimited", orgRPM: "0", workspaceRPM: "250", workspaceInput: "200000", zero: true, wantRPM: 60, wantTPM: 100000, wantSource: "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := discoveryClientFor(t, func(r *http.Request) *http.Response {
				if r.URL.Path == "/v1/models" {
					return discoveryResponse(200, discoveryModels, nil)
				}
				if r.Header.Get("Anthropic-Workspace-Id") != "" {
					t.Fatal("admin request was scoped through an inference header")
				}
				if r.URL.Path == "/v1/organizations/me" {
					return discoveryResponse(200, `{"id":"`+discoveryOrgID+`"}`, nil)
				}
				if r.URL.Query().Get("group_type") != "model_group" {
					t.Fatal("non-Messages limits were requested")
				}
				if r.URL.Path == "/v1/organizations/rate_limits" {
					input := "1000000"
					if tc.partial {
						input = "null"
					}
					return discoveryResponse(200, `{"data":[`+rateGroupJSON(`["claude-test"]`, tc.orgRPM, input, "800000")+`],"next_page":null}`, nil)
				}
				if r.URL.Path == "/v1/organizations/workspaces/wrkspc_Selected/rate_limits" {
					if tc.workspaceDenied {
						return discoveryResponse(403, "denied", nil)
					}
					if r.URL.Query().Get("include_inherited") != "true" {
						t.Fatal("workspace inheritance omitted")
					}
					return discoveryResponse(200, `{"data":[`+rateGroupJSON(`["claude-test"]`, tc.workspaceRPM, tc.workspaceInput, "50000")+`],"next_page":null}`, nil)
				}
				t.Fatalf("unexpected metadata path %s", r.URL.Path)
				return nil
			})
			result, err := discoverCredential(context.Background(), discoveryEndpoint("anthropic"), domain.Credential{Secret: discoverySecret, WorkspaceID: "wrkspc_Selected"}, false, client)
			if err != nil || result.Defaults.RPM != tc.wantRPM || result.Defaults.TPM != tc.wantTPM || result.LimitsSource != tc.wantSource || result.Defaults.Enabled == tc.zero {
				t.Fatalf("capacity result=%+v err=%v", result, err)
			}
		})
	}
}

func TestDiscoveryLimitsIgnoreUnrelatedProductsAndRespectOrgLimitAndUnknownModels(t *testing.T) {
	var groups []discoveredRateGroup
	if err := json.Unmarshal([]byte(`[`+rateGroupJSON(`["claude-test"]`, "1000", "2000000", "500000")+`,{"group":{"type":"token_count"},"models":["claude-test"],"limits":[{"type":"requests_per_minute","value":0}]},{"group":{"type":"model_group"},"models":["unrelated"],"limits":[{"type":"requests_per_minute","value":0}]},{"group":{"type":"model_group"},"models":["claude-test"],"limits":[{"type":"requests_per_minute","value":500,"org_limit":90}]}]`), &groups); err != nil {
		t.Fatal(err)
	}
	result := DiscoveryResult{Models: []DiscoveredModel{{ID: "claude-test"}, {ID: "unknown-model"}}, Defaults: DiscoveryDefaults{RPM: 60, TPM: 100000, Enabled: true}, LimitsSource: "default"}
	if err := applyDiscoveredLimits(&result, groups, nil); err != nil || result.Defaults.RPM != 60 || result.Defaults.TPM != 100000 || result.LimitsSource != "default" || !result.Defaults.Enabled {
		t.Fatalf("unknown/unrelated model handling failed: %+v %v", result, err)
	}
	result.Models = result.Models[:1]
	if err := applyDiscoveredLimits(&result, groups, nil); err != nil || result.Defaults.RPM != 90 || result.Defaults.TPM != 2000000 || result.LimitsSource != "provider" {
		t.Fatalf("organization limit not respected: %+v %v", result, err)
	}
}

func TestDiscoveryLimitCompletenessIsCheckedPerScope(t *testing.T) {
	decode := func(raw string) []discoveredRateGroup {
		t.Helper()
		var groups []discoveredRateGroup
		if err := json.Unmarshal([]byte(raw), &groups); err != nil {
			t.Fatal(err)
		}
		return groups
	}
	organization := decode(`[` + rateGroupJSON(`["claude-test"]`, "4000", "10000000", "800000") + `]`)
	for _, tc := range []struct {
		name, workspace string
		org             []discoveredRateGroup
		wantRPM         int
		wantTPM         int
		wantSource      string
	}{
		{name: "successful partial workspace cannot borrow complete organization fields", org: organization, workspace: `[{"group":{"type":"model_group"},"models":["claude-test"],"limits":[{"type":"requests_per_minute","value":250}]}]`, wantRPM: 250, wantTPM: 100000, wantSource: "default"},
		{name: "complete workspace without known parent cannot claim provider", workspace: `[` + rateGroupJSON(`["claude-test"]`, "250", "200000", "150000") + `]`, wantRPM: 60, wantTPM: 100000, wantSource: "default"},
		{name: "explicit inherited values prove parent and workspace", workspace: `[{"group":{"type":"model_group"},"models":["claude-test"],"limits":[{"type":"requests_per_minute","value":250,"org_limit":4000},{"type":"input_tokens_per_minute","value":200000,"source":{"type":"organization"}},{"type":"output_tokens_per_minute","value":150000,"org_limit":800000}]}]`, wantRPM: 250, wantTPM: 200000, wantSource: "provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := DiscoveryResult{Models: []DiscoveredModel{{ID: "claude-test"}}, WorkspaceID: "wrkspc_Selected", Defaults: DiscoveryDefaults{RPM: 60, TPM: 100000, Enabled: true}, LimitsSource: "default"}
			if err := applyDiscoveredLimits(&result, tc.org, decode(tc.workspace)); err != nil || result.Defaults.RPM != tc.wantRPM || result.Defaults.TPM != tc.wantTPM || result.LimitsSource != tc.wantSource {
				t.Fatalf("scope completeness result=%+v err=%v", result, err)
			}
		})
	}
}

func TestDiscoveryRejectsUnsafeResponsesAndBoundsPagination(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{name: "provider error never returned", status: 401, body: discoverySecret},
		{name: "HTML response", status: 200, body: "<html>" + discoverySecret},
		{name: "oversized response", status: 200, body: strings.Repeat(" ", discoveryMaxBody+1)},
		{name: "missing catalog array", status: 200, body: `{}`},
		{name: "header injection metadata", status: 200, body: `{"data":[{"id":"bad\r\nmodel"}]}`},
		{name: "secret reflected in metadata", status: 200, body: `{"data":[{"id":"` + discoverySecret + `"}]}`},
		{name: "pagination cycle", status: 200, body: `{"data":[{"id":"test-model"}],"has_more":true,"last_id":"same"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := discoveryClientFor(t, func(r *http.Request) *http.Response {
				calls++
				return discoveryResponse(tc.status, tc.body, nil)
			})
			endpoint := discoveryEndpoint("openai")
			_, err := discoverCredential(context.Background(), endpoint, domain.Credential{Secret: discoverySecret}, false, client)
			if err == nil || strings.Contains(err.Error(), discoverySecret) || calls > discoveryMaxPages {
				t.Fatalf("unsafe discovery response accepted/leaked: %v calls=%d", err, calls)
			}
		})
	}
	client := &http.Client{Transport: discoveryRoundTrip(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	_, err := discoverCredential(ctx, discoveryEndpoint("openai"), domain.Credential{Secret: discoverySecret}, false, client)
	var problem *DiscoveryError
	if !errors.As(err, &problem) || problem.Code != "discovery_timeout" {
		t.Fatalf("request cancellation did not bound discovery: %v", err)
	}
}

func TestDiscoveryUsesSafeDialerAndNeverFollowsRedirects(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, `{"data":[{"id":"test-model"}]}`)
	}))
	defer target.Close()
	endpoint := discoveryEndpoint("openai")
	endpoint.BaseURL = strings.Replace(target.URL, "http://", "https://", 1)
	if _, err := DiscoverCredential(context.Background(), endpoint, domain.Credential{Secret: discoverySecret}, "", false); err == nil || hits.Load() != 0 {
		t.Fatal("production discovery reached a private endpoint")
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/v1/models", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	endpoint.BaseURL = redirect.URL
	if _, err := DiscoverCredential(context.Background(), endpoint, domain.Credential{Secret: discoverySecret}, "", true); err == nil || hits.Load() != 0 {
		t.Fatal("discovery followed a redirect with a secret")
	}
	endpoint.BaseURL = target.URL
	if _, err := DiscoverCredential(context.Background(), endpoint, domain.Credential{Secret: discoverySecret}, "", true); err != nil || hits.Load() != 1 {
		t.Fatalf("development fixture failed: %v", err)
	}
	endpoint.BaseURL = "https://1.1.1.1"
	if _, err := DiscoverCredential(context.Background(), endpoint, domain.Credential{Secret: discoverySecret}, "socks5://127.0.0.1:1", false); err == nil {
		t.Fatal("private proxy discovery succeeded")
	}
}

func TestDiscoveryOfficialAdminProbeRequiresCanonicalOrigin(t *testing.T) {
	for _, base := range []string{"https://api.anthropic.com.attacker.example", "https://api.anthropic.com:8443", "https://api.anthropic.com/custom", "https://other.example/api.anthropic.com", "http://api.anthropic.com"} {
		endpoint := discoveryEndpoint("anthropic")
		endpoint.BaseURL = base
		calls := 0
		client := discoveryClientFor(t, func(r *http.Request) *http.Response {
			calls++
			if strings.Contains(r.URL.Path, "/organizations/") {
				t.Fatal("noncanonical host received an Admin request")
			}
			return discoveryResponse(200, discoveryModels, nil)
		})
		_, _ = discoverCredential(context.Background(), endpoint, domain.Credential{Secret: discoverySecret}, true, client)
		if calls != 1 {
			t.Fatalf("noncanonical host received %d calls", calls)
		}
	}
}

const discoverDeepSeekSecret = "sk-deepseek-discovery-private-secret"

// discoverDeepSeekClient serves DeepSeek's model list and balance, counting
// requests by path, and fails the test on any other request or header.
func discoverDeepSeekClient(t *testing.T, models, balance func() (int, string)) (*http.Client, map[string]int) {
	t.Helper()
	calls := map[string]int{}
	return discoveryClientFor(t, func(r *http.Request) *http.Response {
		calls[r.URL.Path]++
		if r.URL.Scheme != "https" || r.URL.Host != "api.deepseek.com" || r.URL.RawQuery != "" {
			t.Errorf("DeepSeek discovery reached %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer "+discoverDeepSeekSecret || r.Header.Get("X-Api-Key") != "" {
			t.Error("DeepSeek discovery did not use Bearer authentication alone")
		}
		for _, h := range []string{"Anthropic-Version", "Anthropic-Beta", "Anthropic-Workspace-Id"} {
			if r.Header.Get(h) != "" {
				t.Errorf("DeepSeek discovery sent %s", h)
			}
		}
		json := http.Header{"Content-Type": {"application/json"}}
		switch r.URL.Path {
		case "/v1/models":
			status, body := models()
			return discoveryResponse(status, body, json)
		case "/user/balance":
			status, body := balance()
			return discoveryResponse(status, body, json)
		}
		t.Errorf("DeepSeek discovery requested %s", r.URL.Path)
		return discoveryResponse(404, "", nil)
	}), calls
}

func discoverDeepSeekEndpoint() domain.Endpoint {
	// The stored address is never used: DeepSeek's are fixed.
	return domain.Endpoint{ID: "deepseek-official", Name: "DeepSeek official", Provider: "deepseek", BaseURL: "https://stored.example.test/v9", AuthMode: "x-api-key", Enabled: true}
}

func discoverDeepSeekReply(status int, body string) func() (int, string) {
	return func() (int, string) { return status, body }
}

// A DeepSeek key is verified with exactly two free GETs at DeepSeek's fixed
// address: the model list and the balance. Models carry DeepSeek's limits,
// and the defaults are DeepSeek's local guardrails without a quota group.
func TestDiscoverDeepSeekReadsModelsAndBalance(t *testing.T) {
	models := deepSeekBalanceFixture(t, "models.json")
	client, calls := discoverDeepSeekClient(t, discoverDeepSeekReply(200, models), discoverDeepSeekReply(200, deepSeekBalanceFixture(t, "balance_usd_first.json")))
	result, err := discoverCredential(context.Background(), discoverDeepSeekEndpoint(), domain.Credential{Secret: "  " + discoverDeepSeekSecret + " "}, false, client)
	if err != nil || result.Status != "verified" || calls["/v1/models"] != 1 || calls["/user/balance"] != 1 || len(calls) != 2 {
		t.Fatalf("discovery %+v err %v calls %v", result, err, calls)
	}
	want := []DiscoveredModel{
		{ID: "deepseek-flash", Name: "DeepSeek-V4.1-Flash", MaxOutputTokens: 393216, ContextWindow: 1048576, InputModalities: []string{"text", "image"}, ReasoningEfforts: []string{"low", "high", "max"}},
		{ID: "deepseek-v4-pro", Name: "DeepSeek-V4-Pro", MaxOutputTokens: 393216, ContextWindow: 1048576, InputModalities: []string{"text"}, ReasoningEfforts: []string{"low", "high", "max"}},
	}
	got, _ := json.Marshal(result.Models)
	expected, _ := json.Marshal(want)
	if string(got) != string(expected) {
		t.Fatalf("models %s", got)
	}
	d := result.Defaults
	if d.Name != "DeepSeek official key" || d.QuotaGroup != "" || d.RPM != 10000 || d.TPM != 100000000 || d.MaxConcurrency != 10 || !d.Enabled || d.BudgetMicros != 0 || result.LimitsSource != "default" {
		t.Fatalf("defaults %+v %s", d, result.LimitsSource)
	}
	if len(result.Warnings) != 1 || result.Warnings[0] != discoverDeepSeekLimits || len(result.Workspaces) != 0 || result.WorkspaceID != "" || result.OrganizationID != "" {
		t.Fatalf("warnings %v", result.Warnings)
	}
	b := result.Balance
	if b == nil || b.Vendor != "deepseek" || b.Available == nil || !*b.Available || len(b.Currencies) != 2 || b.Currencies[0].Currency != "CNY" || b.Currencies[0].TotalBalance != "123.45" || b.Error != "" {
		t.Fatalf("balance %+v", b)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), discoverDeepSeekSecret) || strings.Contains(string(raw), "credential_id") {
		t.Fatal("discovery exposed the key or a credential")
	}
}

// A balance DeepSeek marks unavailable, or one that cannot be read, is a
// warning on a verified key; it disables nothing.
func TestDiscoverDeepSeekBalanceProblemsAreWarnings(t *testing.T) {
	models := discoverDeepSeekReply(200, deepSeekBalanceFixture(t, "models.json"))
	client, _ := discoverDeepSeekClient(t, models, discoverDeepSeekReply(200, deepSeekBalanceFixture(t, "balance_exhausted.json")))
	result, err := discoverCredential(context.Background(), discoverDeepSeekEndpoint(), domain.Credential{Secret: discoverDeepSeekSecret}, false, client)
	if err != nil || result.Balance == nil || !result.Defaults.Enabled || result.Warnings[len(result.Warnings)-1] != discoverDeepSeekUnavailable {
		t.Fatalf("exhausted balance %+v %v", result, err)
	}
	for name, balance := range map[string]func() (int, string){
		"server error": discoverDeepSeekReply(500, `{"error":{"message":"busy"}}`),
		"bad amounts":  discoverDeepSeekReply(200, `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"lots","granted_balance":"0","topped_up_balance":"0"}]}`),
	} {
		client, _ := discoverDeepSeekClient(t, models, balance)
		result, err := discoverCredential(context.Background(), discoverDeepSeekEndpoint(), domain.Credential{Secret: discoverDeepSeekSecret}, false, client)
		if err != nil || result.Status != "verified" || result.Balance != nil || result.Warnings[len(result.Warnings)-1] != discoverDeepSeekNoBalance || !result.Defaults.Enabled {
			t.Fatalf("%s: %+v %v", name, result, err)
		}
	}
}

// DeepSeek's message for a rejected key quotes part of the key; the gateway
// answers with its own message instead. Other model IDs are skipped, and
// metadata out of bounds is left out.
func TestDiscoverDeepSeekRejectionsAndModelChecks(t *testing.T) {
	for _, status := range []int{401, 403} {
		client, calls := discoverDeepSeekClient(t, discoverDeepSeekReply(status, deepSeekBalanceFixture(t, "badkey.json")), discoverDeepSeekReply(200, "{}"))
		_, err := discoverCredential(context.Background(), discoverDeepSeekEndpoint(), domain.Credential{Secret: discoverDeepSeekSecret}, false, client)
		var problem *DiscoveryError
		if !errors.As(err, &problem) || problem.Status != 400 || problem.Code != "upstream_key_rejected" || problem.Message != "DeepSeek rejected this API key. Check the key and try again." || calls["/user/balance"] != 0 {
			t.Fatalf("status %d: %v %v", status, err, calls)
		}
	}
	mixed := `{"object":"list","data":[
		{"id":"deepseek-flash","name":"","max_output_tokens":0,"context_window":-1,"input_modalities":["audio","image"],"effort":"high"},
		{"id":"deepseek-flash","name":"Duplicate"},
		{"id":"claude-sonnet-4-5","name":"Claude"},
		{"id":"deepseek-v4-pro","name":"Pro\u0007","max_output_tokens":2000000,"context_window":200000000,"input_modalities":"text","effort":{"supported_levels":["low","",17]}}]}`
	client, _ := discoverDeepSeekClient(t, discoverDeepSeekReply(200, mixed), discoverDeepSeekReply(200, deepSeekBalanceFixture(t, "balance_cny_first.json")))
	result, err := discoverCredential(context.Background(), discoverDeepSeekEndpoint(), domain.Credential{Secret: discoverDeepSeekSecret}, false, client)
	if err != nil || len(result.Models) != 2 {
		t.Fatalf("mixed list %+v %v", result, err)
	}
	flash, pro := result.Models[0], result.Models[1]
	if flash.Name != "deepseek-flash" || flash.MaxOutputTokens != 0 || flash.ContextWindow != 0 || len(flash.InputModalities) != 1 || flash.InputModalities[0] != "image" || flash.ReasoningEfforts != nil {
		t.Fatalf("flash %+v", flash)
	}
	if pro.Name != "deepseek-v4-pro" || pro.MaxOutputTokens != 0 || pro.ContextWindow != 0 || pro.InputModalities != nil || pro.ReasoningEfforts != nil {
		t.Fatalf("pro %+v", pro)
	}
	if !strings.Contains(result.Warnings[0], "claude-sonnet-4-5") {
		t.Fatalf("skipped model not reported: %v", result.Warnings)
	}
	for name, models := range map[string]string{
		"no list":        `{"object":"list"}`,
		"only others":    `{"data":[{"id":"gpt-5"}]}`,
		"secret in name": `{"data":[{"id":"deepseek-` + "x" + `","name":"` + discoverDeepSeekSecret + `"}]}`,
		"secret in ID":   `{"data":[{"id":"` + discoverDeepSeekSecret + `"}]}`,
	} {
		client, _ := discoverDeepSeekClient(t, discoverDeepSeekReply(200, models), discoverDeepSeekReply(200, deepSeekBalanceFixture(t, "balance_cny_first.json")))
		result, err := discoverCredential(context.Background(), discoverDeepSeekEndpoint(), domain.Credential{Secret: discoverDeepSeekSecret}, false, client)
		raw, _ := json.Marshal(result)
		if strings.Contains(string(raw), discoverDeepSeekSecret) {
			t.Fatalf("%s: exposed the key", name)
		}
		if name == "secret in name" {
			if err != nil || result.Models[0].Name != result.Models[0].ID {
				t.Fatalf("%s: %+v %v", name, result.Models, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s: accepted %+v", name, result.Models)
		}
	}
	// A workspace belongs to Anthropic keys only.
	client, calls := discoverDeepSeekClient(t, discoverDeepSeekReply(200, deepSeekBalanceFixture(t, "models.json")), discoverDeepSeekReply(200, "{}"))
	if _, err := discoverCredential(context.Background(), discoverDeepSeekEndpoint(), domain.Credential{Secret: discoverDeepSeekSecret, WorkspaceID: "wrkspc_Selected"}, false, client); err == nil || len(calls) != 0 {
		t.Fatal("a workspace was accepted for a DeepSeek key")
	}
}
