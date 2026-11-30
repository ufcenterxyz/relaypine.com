package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/pricing"
	"relaypine.com/gateway/internal/relay"
	"relaypine.com/gateway/internal/store"
)

// adminDeepSeekFixture is the API fixture with Redis and a DeepSeek endpoint
// of its own.
func adminDeepSeekFixture(t *testing.T) (*apiFixture, string) {
	t.Helper()
	f := newAPIFixture(t)
	f.enablePublicRequests(t)
	endpoint := f.prefix + "ds"
	f.endpoints = append(f.endpoints, endpoint)
	w := f.call(t, "POST", "/api/admin/endpoints", f.operatorCookie, f.s.AdminAppURL, map[string]any{"id": endpoint, "name": "DeepSeek test account", "provider": "deepseek", "enabled": true})
	expectStatus(t, w, 200)
	return f, endpoint
}

// adminDeepSeekCredential saves a key directly, for tests of other routes.
func adminDeepSeekCredential(t *testing.T, f *apiFixture, c domain.Credential) domain.Credential {
	t.Helper()
	if c.RPM == 0 {
		c.RPM, c.TPM, c.MaxConcurrency = 100, 100000, 10
	}
	saved, err := f.db.SaveCredential(f.ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	f.credentials = append(f.credentials, saved.ID)
	t.Cleanup(func() { f.s.Redis.Del(context.Background(), deepSeekBalanceKey(saved.ID)) })
	return saved
}

// adminDeepSeekKeepOffPeakState restores the off-peak check's verdict, a row
// every test shares, after the test.
func adminDeepSeekKeepOffPeakState(t *testing.T, f *apiFixture) {
	t.Helper()
	var saved []byte
	err := f.db.DB.QueryRowContext(f.ctx, "SELECT config FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID).Scan(&saved)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		clean := context.Background()
		if saved != nil {
			f.db.DB.ExecContext(clean, "UPDATE settings SET config=? WHERE id=?", saved, domain.DeepSeekOffPeakSettingID)
		} else {
			f.db.DB.ExecContext(clean, "DELETE FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID)
		}
	})
}

func adminDeepSeekError(t *testing.T, f *apiFixture, path string, body any, status int, code string) {
	t.Helper()
	w := f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, body)
	expectStatus(t, w, status)
	if code != "" && !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("%s: want %s, got %s", path, code, w.Body.String())
	}
}

// A DeepSeek host is a preset at DeepSeek's fixed address; an enabled legacy
// host at DeepSeek's address is refused; a saved host keeps its provider.
func TestAdminDeepSeekEndpoints(t *testing.T) {
	f, _ := adminDeepSeekFixture(t)
	id := f.prefix + "ds2"
	f.endpoints = append(f.endpoints, id)
	w := f.call(t, "POST", "/api/admin/endpoints", f.operatorCookie, f.s.AdminAppURL, map[string]any{"id": id, "name": "Second account", "provider": "deepseek", "base_url": "http://evil.example.test", "auth_mode": "x-api-key", "official": "openai", "enabled": true})
	expectStatus(t, w, 200)
	if e := decodeResponse[domain.Endpoint](t, w); e.BaseURL != "https://api.deepseek.com" || e.AuthMode != "bearer" || e.Official != "deepseek" || e.Provider != "deepseek" {
		t.Fatalf("DeepSeek host %+v", e)
	}
	legacy := map[string]any{"id": f.prefix + "legacy", "name": "Legacy DeepSeek", "provider": "openai", "base_url": "https://api.deepseek.com/v1", "enabled": true}
	f.endpoints = append(f.endpoints, f.prefix+"legacy")
	adminDeepSeekError(t, f, "/api/admin/endpoints", legacy, 400, "deepseek_host_requires_preset")
	if w := f.call(t, "POST", "/api/admin/endpoints", f.operatorCookie, f.s.AdminAppURL, legacy); !strings.Contains(w.Body.String(), "Keep this host disabled and add your key to DeepSeek official instead.") {
		t.Fatalf("legacy host message %s", w.Body.String())
	}
	legacy["enabled"] = false
	w = f.call(t, "POST", "/api/admin/endpoints", f.operatorCookie, f.s.AdminAppURL, legacy)
	expectStatus(t, w, 200)
	if e := decodeResponse[domain.Endpoint](t, w); e.Official != "" || e.Enabled {
		t.Fatalf("disabled legacy host %+v", e)
	}
	adminDeepSeekError(t, f, "/api/admin/endpoints", map[string]any{"id": id, "name": "Second account", "provider": "openai", "base_url": "https://api.openai.com/v1", "enabled": true}, 409, "endpoint_provider_locked")
	adminDeepSeekError(t, f, "/api/admin/endpoints", map[string]any{"id": "deepseek-official", "name": "Hijack", "provider": "anthropic", "base_url": "https://api.anthropic.com", "enabled": true}, 409, "endpoint_provider_locked")
	adminDeepSeekError(t, f, "/api/admin/endpoints", map[string]any{"name": "Other vendor", "provider": "mistral", "base_url": "https://api.mistral.ai"}, 400, "invalid_endpoint")
	official := map[string]string{}
	for _, e := range decodeResponse[domain.Snapshot](t, f.call(t, "GET", "/api/state", f.operatorCookie, "", nil)).Endpoints {
		official[e.ID] = e.Official
	}
	if official[id] != "deepseek" || official["openai-official"] != "openai" || official["anthropic-official"] != "anthropic" || official[f.prefix+"legacy"] != "" {
		t.Fatalf("snapshot official vendors %v", official)
	}
}

// DeepSeek keys default to DeepSeek's local guardrails and no quota group;
// they never take a workspace; and a saved key moves only with a new key.
func TestAdminDeepSeekCredentials(t *testing.T) {
	f, endpoint := adminDeepSeekFixture(t)
	w := f.call(t, "POST", "/api/admin/credentials", f.operatorCookie, f.s.AdminAppURL, map[string]any{"endpoint_id": endpoint, "secret": " sk-deepseek-api-test "})
	expectStatus(t, w, 200)
	c := decodeResponse[domain.Credential](t, w)
	f.credentials = append(f.credentials, c.ID)
	if c.QuotaGroup != "" || c.RPM != 10000 || c.TPM != 100000000 || c.MaxConcurrency != 20 || !c.Enabled || c.Name != "DeepSeek test account key" || strings.Contains(w.Body.String(), "sk-deepseek-api-test") {
		t.Fatalf("DeepSeek defaults %+v", c)
	}
	full := map[string]any{"id": c.ID, "name": c.Name, "endpoint_id": endpoint, "quota_group": "", "rpm": 100, "tpm": 1000, "max_concurrency": 5, "enabled": true}
	expectStatus(t, f.call(t, "POST", "/api/admin/credentials", f.operatorCookie, f.s.AdminAppURL, full), 200)
	full["quota_group"] = "deepseek-account-a"
	w = f.call(t, "POST", "/api/admin/credentials", f.operatorCookie, f.s.AdminAppURL, full)
	expectStatus(t, w, 200)
	if saved := decodeResponse[domain.Credential](t, w); saved.QuotaGroup != "deepseek-account-a" || saved.RPM != 100 {
		t.Fatalf("explicit settings %+v", saved)
	}
	// Other keys still need a quota group: a new one gets its endpoint's, and
	// an update cannot clear it.
	openai := adminDeepSeekCredential(t, f, domain.Credential{Name: "OpenAI", EndpointID: "openai-official", Secret: "sk-openai-api-test", Enabled: true, QuotaGroup: "openai-group"})
	adminDeepSeekError(t, f, "/api/admin/credentials", map[string]any{"id": openai.ID, "name": "OpenAI", "endpoint_id": "openai-official", "quota_group": "", "rpm": 1, "tpm": 1, "max_concurrency": 1, "enabled": true}, 400, "invalid_credential")
	full["workspace_id"] = "wrkspc_Test"
	adminDeepSeekError(t, f, "/api/admin/credentials", full, 400, "workspace_provider_mismatch")
	delete(full, "workspace_id")
	full["endpoint_id"] = "openai-official"
	adminDeepSeekError(t, f, "/api/admin/credentials", full, 400, "stored_key_endpoint_mismatch")
	// A new credential's endpoint must exist.
	adminDeepSeekError(t, f, "/api/admin/credentials", map[string]any{"endpoint_id": f.prefix + "missing", "secret": "sk-x"}, 404, "not_found")
}

// DeepSeek model rules at the admin API.
func TestAdminDeepSeekModels(t *testing.T) {
	f, _ := adminDeepSeekFixture(t)
	model := func(id string, change func(map[string]any)) map[string]any {
		m := map[string]any{"id": f.prefix + id, "name": "DeepSeek " + id, "provider": "deepseek", "upstream_model": "deepseek-flash", "max_output_tokens": 393216,
			"enabled": true, "input_rate": 300000, "output_rate": 1200000, "cost_input_rate": 300000, "cost_output_rate": 1200000}
		f.models = append(f.models, f.prefix+id)
		if change != nil {
			change(m)
		}
		return m
	}
	w := f.call(t, "POST", "/api/admin/models", f.operatorCookie, f.s.AdminAppURL, model("flash", func(m map[string]any) {
		m["off_peak"] = map[string]any{"schedule": domain.OffPeakScheduleDeepSeek, "input_rate": 1, "output_rate": 1, "cost_input_rate": 1, "cost_output_rate": 1}
		m["protocols"] = []string{"openai"}
		m["default_thinking"] = "disabled"
		m["input_modalities"] = []string{"text", "image"}
	}))
	expectStatus(t, w, 200)
	if m := decodeResponse[domain.Model](t, w); m.OffPeak != nil || !slices.Equal(m.Protocols, []string{"openai", "anthropic"}) || m.DefaultThinking != "disabled" || m.MaxOutputTokens != 393216 {
		t.Fatalf("saved DeepSeek model %+v", m)
	}
	expectStatus(t, f.call(t, "POST", "/api/admin/models", f.operatorCookie, f.s.AdminAppURL, model("raised", func(m map[string]any) { m["output_limit"], m["max_output_tokens"] = 500000, 500000 })), 200)
	for _, tc := range []struct {
		name, code, message string
		change              func(map[string]any)
	}{
		{"cap above limit", "invalid_model", "Enter a model ID, provider and an output cap between 1 and 393,216.", func(m map[string]any) { m["max_output_tokens"] = 393217 }},
		{"raised cap above limit", "invalid_model", "between 1 and 500,000.", func(m map[string]any) { m["output_limit"], m["max_output_tokens"] = 500000, 500001 }},
		{"claude upstream", "invalid_model", "DeepSeek models need an upstream model ID that starts with deepseek-.", func(m map[string]any) { m["upstream_model"] = "claude-sonnet-4-5" }},
		{"vendor ID", "model_vendor_name_mismatch", "A model ID must not name another vendor's model.", func(m map[string]any) { m["id"] = "claude-" + f.prefix }},
		{"vendor name", "model_vendor_name_mismatch", "A model ID must not name another vendor's model.", func(m map[string]any) { m["name"] = "GPT-5 compatible" }},
		{"long context", "invalid_price", "DeepSeek models have no long context price.", func(m map[string]any) {
			m["long_context"] = map[string]any{"above_input_tokens": 1000, "input_rate": 600000, "output_rate": 2400000, "cost_input_rate": 600000, "cost_output_rate": 2400000}
		}},
		{"thinking mode", "invalid_model", "", func(m map[string]any) { m["default_thinking"] = "enabled" }},
		{"modality", "invalid_model", "", func(m map[string]any) { m["input_modalities"] = []string{"text", "audio"} }},
		{"window", "invalid_model", "", func(m map[string]any) { m["context_window"] = 100000001 }},
		{"OpenAI limits", "invalid_model", "", func(m map[string]any) {
			m["provider"], m["upstream_model"], m["max_output_tokens"], m["output_limit"] = "openai", "gpt-5", 1000, 1000
		}},
		{"OpenAI thinking", "invalid_model", "", func(m map[string]any) {
			m["provider"], m["upstream_model"], m["max_output_tokens"], m["default_thinking"] = "openai", "gpt-5", 1000, "disabled"
		}},
		{"OpenAI cap", "invalid_model", "between 1 and 65,536.", func(m map[string]any) {
			m["provider"], m["upstream_model"], m["max_output_tokens"] = "openai", "gpt-5", 65537
		}},
	} {
		w := f.call(t, "POST", "/api/admin/models", f.operatorCookie, f.s.AdminAppURL, model("bad", tc.change))
		expectStatus(t, w, 400)
		if !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) || !strings.Contains(w.Body.String(), tc.message) {
			t.Fatalf("%s: %s", tc.name, w.Body.String())
		}
	}
	w = f.call(t, "POST", "/api/admin/models", f.operatorCookie, f.s.AdminAppURL, []byte(`{"id":`))
	expectStatus(t, w, 400)
	if !strings.Contains(w.Body.String(), "Enter a model ID, provider and a valid output cap.") {
		t.Fatalf("unreadable body %s", w.Body.String())
	}
	// Manual imports drop client off-peak prices like Flex prices.
	imported := model("import", func(m map[string]any) {
		m["off_peak"] = map[string]any{"schedule": domain.OffPeakScheduleDeepSeek, "input_rate": 1, "output_rate": 1, "cost_input_rate": 1, "cost_output_rate": 1}
	})
	expectStatus(t, f.call(t, "POST", "/api/admin/models/import", f.operatorCookie, f.s.AdminAppURL, map[string]any{"models": []any{imported}}), 200)
	for _, m := range decodeResponse[domain.Snapshot](t, f.call(t, "GET", "/api/state", f.operatorCookie, "", nil)).Models {
		if m.ID == f.prefix+"import" && (m.OffPeak != nil || !slices.Equal(m.Protocols, []string{"openai", "anthropic"})) {
			t.Fatalf("imported model %+v", m)
		}
	}
}

// adminDeepSeekPrices serves DeepSeek's price page as fetched on 2026-11-30
// and records which vendors were asked for.
func adminDeepSeekPrices(t *testing.T, f *apiFixture) *[][]string {
	t.Helper()
	page, err := os.ReadFile("../pricing/testdata/deepseek.md")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	asked := [][]string{}
	f.s.PricingFetcher = func(_ context.Context, providers []string) pricing.Catalog {
		mu.Lock()
		asked = append(asked, slices.Clone(providers))
		mu.Unlock()
		now := time.Now().UTC()
		c := pricing.Catalog{Rates: map[string]pricing.Rate{}, Sources: []pricing.Source{}}
		if !slices.Contains(providers, "deepseek") {
			return c
		}
		rates, err := pricing.Parse("deepseek", string(page), now)
		if err != nil {
			t.Error(err)
		}
		for id, r := range rates {
			c.Rates["deepseek:"+id] = r
		}
		c.Sources = append(c.Sources, pricing.Source{Provider: "deepseek", URL: pricing.DeepSeekURL, CheckedAt: now})
		return c
	}
	f.h = f.s.Handler()
	return &asked
}

// DeepSeek's reference prices arrive through the preview from a DeepSeek
// key's import and from an update: peak standard rates, the off-peak price
// and DeepSeek's limits. Customers see the off-peak selling rates only.
func TestAdminDeepSeekReferencePrices(t *testing.T) {
	f, endpoint := adminDeepSeekFixture(t)
	asked := adminDeepSeekPrices(t, f)
	key := adminDeepSeekCredential(t, f, domain.Credential{Name: "DeepSeek key", EndpointID: endpoint, Secret: "sk-deepseek-prices", Enabled: true})
	// A legacy-style alias: thinking off unless the request names a mode.
	flash := domain.Model{ID: f.prefix + "flash", Name: "DeepSeek Flash", Provider: "deepseek", UpstreamModel: "deepseek-flash", MaxOutputTokens: 393216, ContextWindow: 1048576, OutputLimit: 393216, InputModalities: []string{"text", "image"},
		DefaultThinking: "disabled", InputRate: 1, OffPeak: &domain.OffPeakPrice{Schedule: domain.OffPeakScheduleDeepSeek, InputRate: 1, OutputRate: 1, CostInputRate: 1, CostOutputRate: 1}}
	f.models = append(f.models, flash.ID)
	p := pricePreview(t, f, map[string]any{"credential_id": key.ID, "models": []domain.Model{flash}})
	want := domain.OffPeakPrice{Schedule: domain.OffPeakScheduleDeepSeek, InputRate: 150000, OutputRate: 600000, CachedRate: 3000, CacheWriteRate: 150000,
		CostInputRate: 150000, CostOutputRate: 600000, CostCachedRate: 3000, CostCacheWriteRate: 150000}
	item := p.Items[0]
	if len(p.Items) != 1 || item.Status != "matched" || item.After.OffPeak == nil || *item.After.OffPeak != want || item.After.InputRate != 300000 || item.After.CacheWriteRate != 300000 ||
		item.After.PricingReference == nil || !item.After.PricingReference.AllPromptLengths || item.After.PricingReference.Provider != "deepseek" || item.SourceURL != pricing.DeepSeekURL {
		t.Fatalf("import preview %+v", item)
	}
	if len(*asked) != 1 || !slices.Equal((*asked)[0], []string{"deepseek"}) {
		t.Fatalf("fetched sources %v", *asked)
	}
	// A DeepSeek key imports only DeepSeek models.
	other := flash
	other.ID, other.Provider, other.UpstreamModel = f.prefix+"other", "openai", "gpt-5"
	adminDeepSeekError(t, f, "/api/admin/models/prices/preview", map[string]any{"credential_id": key.ID, "models": []domain.Model{other}}, 400, "invalid_model_batch")
	w := f.call(t, "POST", "/api/admin/models/import", f.operatorCookie, f.s.AdminAppURL, map[string]any{"preview_id": p.ID, "model_ids": []string{flash.ID}})
	expectStatus(t, w, 200)
	if r := decodeResponse[store.ModelImportResult](t, w); r.CreatedCount != 1 {
		t.Fatalf("import %+v", r)
	}
	// A manually priced DeepSeek model takes the reference by an update.
	pro := domain.Model{ID: f.prefix + "pro", Name: "DeepSeek Pro", Provider: "deepseek", UpstreamModel: "deepseek-v4-pro", MaxOutputTokens: 65536, Enabled: true, DefaultThinking: "disabled",
		InputRate: 2000000, OutputRate: 6000000, CostInputRate: 1320000, CostOutputRate: 3960000}
	f.models = append(f.models, pro.ID)
	expectStatus(t, f.call(t, "POST", "/api/admin/models", f.operatorCookie, f.s.AdminAppURL, pro), 200)
	p = pricePreview(t, f, map[string]any{"model_ids": []string{pro.ID}})
	if item := p.Items[0]; item.Status != "manual" || item.After.OffPeak == nil || item.After.OffPeak.CostOutputRate != 1980000 || item.After.ContextWindow != 1048576 || !slices.Equal(item.After.InputModalities, []string{"text"}) {
		t.Fatalf("update preview %+v", item)
	}
	expectStatus(t, f.call(t, "POST", "/api/admin/models/prices/apply", f.operatorCookie, f.s.AdminAppURL, map[string]any{"preview_id": p.ID, "model_ids": []string{pro.ID}}), 200)
	stored := map[string]domain.Model{}
	for _, m := range decodeResponse[domain.Snapshot](t, f.call(t, "GET", "/api/state", f.operatorCookie, "", nil)).Models {
		stored[m.ID] = m
	}
	if m := stored[pro.ID]; m.OffPeak == nil || m.PricingReference == nil || m.OutputLimit != 393216 || m.InputRate != 1320000 || m.MaxOutputTokens != 65536 || m.Name != "DeepSeek Pro" || m.DefaultThinking != "disabled" {
		t.Fatalf("applied update %+v", m)
	}
	if m := stored[flash.ID]; m.OffPeak == nil || *m.OffPeak != want || m.Enabled || m.DefaultThinking != "disabled" {
		t.Fatalf("imported model %+v", m)
	}
	// Publishing keeps the reference and the off-peak price.
	published := stored[flash.ID]
	published.Enabled = true
	w = f.call(t, "POST", "/api/admin/models", f.operatorCookie, f.s.AdminAppURL, published)
	expectStatus(t, w, 200)
	if m := decodeResponse[domain.Model](t, w); m.OffPeak == nil || m.PricingReference == nil {
		t.Fatalf("publishing dropped the reference %+v", m)
	}
	_, customerCookie := f.verifiedCustomer(t, "deepseekcustomer")
	adminDeepSeekKeepOffPeakState(t, f)
	if err := f.db.SetDeepSeekOffPeakState(f.ctx, domain.OffPeakState{CheckedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, m := range decodeResponse[domain.Snapshot](t, f.call(t, "GET", "/api/state", customerCookie, f.s.AppURL, nil)).Models {
		if m.ID == flash.ID {
			seen = true
			if o := m.OffPeak; o == nil || o.InputRate != 150000 || o.CostInputRate != 0 || o.CostOutputRate != 0 || m.UpstreamModel != "" || m.Provider != "deepseek" || !slices.Equal(m.Protocols, []string{"openai", "anthropic"}) {
				t.Fatalf("customer view %+v", m)
			}
		}
	}
	if !seen {
		t.Fatal("customer cannot see the DeepSeek model")
	}
	// While off-peak prices are suspended every DeepSeek request settles at
	// peak, so customers see no off-peak rates, and never the reason.
	reason := "deepseek-flash is no longer on DeepSeek's price page."
	if err := f.db.SetDeepSeekOffPeakState(f.ctx, domain.OffPeakState{Suspended: true, Reason: reason, CheckedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	w = f.call(t, "GET", "/api/state", customerCookie, f.s.AppURL, nil)
	expectStatus(t, w, 200)
	if body := w.Body.String(); strings.Contains(body, `"off_peak":`) || strings.Contains(body, reason) || strings.Contains(body, "deepseek_offpeak") || !strings.Contains(body, flash.ID) {
		t.Fatalf("customer view while suspended %s", body)
	}
	operator := decodeResponse[domain.Snapshot](t, f.call(t, "GET", "/api/state", f.operatorCookie, f.s.AdminAppURL, nil))
	if operator.DeepSeekOffPeak == nil || operator.DeepSeekOffPeak.Reason != reason {
		t.Fatalf("operator verdict %+v", operator.DeepSeekOffPeak)
	}
	// An OpenAI-only selection never fetches DeepSeek's page.
	gpt := domain.Model{ID: f.prefix + "gpt", Name: "GPT", Provider: "openai", UpstreamModel: "gpt-5", MaxOutputTokens: 1000}
	f.models = append(f.models, gpt.ID)
	expectStatus(t, f.call(t, "POST", "/api/admin/models", f.operatorCookie, f.s.AdminAppURL, gpt), 200)
	pricePreview(t, f, map[string]any{"model_ids": []string{gpt.ID}})
	if last := (*asked)[len(*asked)-1]; !slices.Equal(last, []string{"openai"}) {
		t.Fatalf("OpenAI preview fetched %v", last)
	}
}

// Discovery of a DeepSeek key goes through the relay's DeepSeek branch with
// the stored key and the key's proxy; a workspace is refused before it.
func TestAdminDeepSeekDiscovery(t *testing.T) {
	f, endpoint := adminDeepSeekFixture(t)
	var got []domain.Credential
	f.s.discoverFunc = func(_ context.Context, e domain.Endpoint, c domain.Credential, proxyURL string, _ bool) (relay.DiscoveryResult, error) {
		if e.ID != endpoint || e.Provider != "deepseek" || proxyURL != "" {
			t.Errorf("discovered %+v through %q", e, proxyURL)
		}
		got = append(got, c)
		return relay.DiscoveryResult{Status: "verified", Models: []relay.DiscoveredModel{{ID: "deepseek-flash", Name: "DeepSeek-V4.1-Flash", MaxOutputTokens: 393216, ContextWindow: 1048576}},
			Workspaces: []relay.DiscoveredWorkspace{}, Warnings: []string{}, Balance: &relay.UpstreamBalance{Vendor: "deepseek", Currencies: []relay.UpstreamBalanceCurrency{{Currency: "USD", TotalBalance: "5.00", GrantedBalance: "0.00", ToppedUpBalance: "5.00"}}}}, nil
	}
	w := f.call(t, "POST", "/api/admin/credentials/discover", f.operatorCookie, f.s.AdminAppURL, map[string]string{"endpoint_id": endpoint, "secret": "sk-deepseek-discover"})
	expectStatus(t, w, 200)
	if r := decodeResponse[relay.DiscoveryResult](t, w); r.Balance == nil || r.Balance.Currencies[0].TotalBalance != "5.00" || r.Models[0].ContextWindow != 1048576 {
		t.Fatalf("discovery %+v", r)
	}
	saved := adminDeepSeekCredential(t, f, domain.Credential{Name: "Saved DeepSeek key", EndpointID: endpoint, Secret: "sk-deepseek-stored", Enabled: true})
	expectStatus(t, f.call(t, "POST", "/api/admin/credentials/discover", f.operatorCookie, f.s.AdminAppURL, map[string]string{"id": saved.ID, "endpoint_id": endpoint}), 200)
	adminDeepSeekError(t, f, "/api/admin/credentials/discover", map[string]string{"endpoint_id": endpoint, "secret": "sk-deepseek-discover", "workspace_id": "wrkspc_Test"}, 400, "workspace_provider_mismatch")
	if len(got) != 2 || got[0].Secret != "sk-deepseek-discover" || got[1].Secret != "sk-deepseek-stored" {
		t.Fatalf("discovered keys %+v", got)
	}
}

type adminDeepSeekBalances struct {
	mu    sync.Mutex
	calls map[string]int
	fail  map[string]bool
}

func (b *adminDeepSeekBalances) count(secret string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls[secret]
}

func adminDeepSeekBalanceList(t *testing.T, f *apiFixture, refresh bool) []relay.UpstreamBalance {
	t.Helper()
	w := f.call(t, "POST", "/api/admin/credentials/balances", f.operatorCookie, f.s.AdminAppURL, map[string]bool{"refresh": refresh})
	expectStatus(t, w, 200)
	return decodeResponse[struct {
		Balances []relay.UpstreamBalance `json:"balances"`
	}](t, w).Balances
}

// Every DeepSeek key's balance, enabled or not, read through its own proxy,
// cached for a minute with failures, refreshed under the discovery budget,
// and cleared when the key is saved.
func TestAdminDeepSeekBalances(t *testing.T) {
	f, endpoint := adminDeepSeekFixture(t)
	stub := &adminDeepSeekBalances{calls: map[string]int{}, fail: map[string]bool{}}
	f.s.deepSeekBalanceFunc = func(_ context.Context, secret, proxyURL string, _ bool) (relay.UpstreamBalance, error) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		stub.calls[secret]++
		if proxyURL != "" {
			t.Errorf("balance of %s read through %q", secret, proxyURL)
		}
		if stub.fail[secret] {
			return relay.UpstreamBalance{Vendor: "deepseek", Currencies: []relay.UpstreamBalanceCurrency{}, CheckedAt: "2026-12-01T03:00:00Z", Error: relay.UpstreamBalanceUnreadable}, errors.New("unreadable")
		}
		available := true
		return relay.UpstreamBalance{Vendor: "deepseek", Available: &available, CheckedAt: "2026-12-01T03:00:00Z",
			Currencies: []relay.UpstreamBalanceCurrency{{Currency: "CNY", TotalBalance: "123.45", GrantedBalance: "0.00", ToppedUpBalance: "123.45"}, {Currency: "USD", TotalBalance: "0.00", GrantedBalance: "0.00", ToppedUpBalance: "0.00"}}}, nil
	}
	proxy, err := f.db.SaveProxy(f.ctx, domain.Proxy{ID: f.prefix + "px", Name: "Disabled exit", URL: "socks5://user:proxy-secret@127.0.0.1:1080", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	f.proxies = append(f.proxies, proxy.ID)
	a := adminDeepSeekCredential(t, f, domain.Credential{ID: f.prefix + "a", Name: "Account A", EndpointID: endpoint, Secret: "sk-deepseek-a", Enabled: true})
	b := adminDeepSeekCredential(t, f, domain.Credential{ID: f.prefix + "b", Name: "Account B", EndpointID: endpoint, Secret: "sk-deepseek-b", Enabled: true, ProxyID: proxy.ID})
	c := adminDeepSeekCredential(t, f, domain.Credential{ID: f.prefix + "c", Name: "Account C", EndpointID: endpoint, Secret: "sk-deepseek-c", Enabled: false})
	adminDeepSeekCredential(t, f, domain.Credential{ID: f.prefix + "o", Name: "OpenAI", EndpointID: "openai-official", Secret: "sk-openai-o", Enabled: true, QuotaGroup: "openai"})
	stub.fail["sk-deepseek-c"] = true
	t.Cleanup(func() { f.s.Redis.Del(context.Background(), "rp:discovery:"+f.operator.ID) })

	// Administrator only, exact Origin, POST.
	path := "/api/admin/credentials/balances"
	expectStatus(t, f.call(t, "POST", path, f.customerCookie, f.s.AdminAppURL, map[string]any{}), 401)
	expectStatus(t, f.call(t, "POST", path, f.operatorCookie, "https://attacker.invalid", map[string]any{}), 403)
	expectStatus(t, f.call(t, "GET", path, f.operatorCookie, "", nil), 405)
	expectStatus(t, f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, map[string]any{"unknown": true}), 400)

	own := func(list []relay.UpstreamBalance) []relay.UpstreamBalance {
		out := []relay.UpstreamBalance{}
		for _, balance := range list {
			if strings.HasPrefix(balance.CredentialID, f.prefix) {
				out = append(out, balance)
			}
		}
		return out
	}
	list := own(adminDeepSeekBalanceList(t, f, false))
	if len(list) != 3 || list[0].CredentialID != a.ID || list[1].CredentialID != b.ID || list[2].CredentialID != c.ID {
		t.Fatalf("balances %+v", list)
	}
	if got := list[0]; got.Vendor != "deepseek" || got.Available == nil || !*got.Available || len(got.Currencies) != 2 || got.Currencies[0].TotalBalance != "123.45" || got.Error != "" {
		t.Fatalf("balance of A %+v", got)
	}
	if got := list[1]; got.Error != "The saved proxy is disabled or missing." || len(got.Currencies) != 0 || stub.count("sk-deepseek-b") != 0 {
		t.Fatalf("balance behind a disabled proxy %+v", got)
	}
	if got := list[2]; got.Error != "DeepSeek's balance could not be read. Try again later." || len(got.Currencies) != 0 {
		t.Fatalf("failed balance %+v", got)
	}
	// Cached, failures included.
	own(adminDeepSeekBalanceList(t, f, false))
	if stub.count("sk-deepseek-a") != 1 || stub.count("sk-deepseek-c") != 1 {
		t.Fatalf("cache bypassed: %v", stub.calls)
	}
	// A refresh reads DeepSeek again.
	own(adminDeepSeekBalanceList(t, f, true))
	if stub.count("sk-deepseek-a") != 2 || stub.count("sk-deepseek-c") != 2 {
		t.Fatalf("refresh did not read again: %v", stub.calls)
	}
	// Saving a key clears its cached balance.
	expectStatus(t, f.call(t, "POST", "/api/admin/credentials", f.operatorCookie, f.s.AdminAppURL, map[string]any{"id": a.ID, "name": "Account A renamed", "endpoint_id": endpoint, "quota_group": "", "rpm": 100, "tpm": 1000, "max_concurrency": 5, "enabled": true}), 200)
	own(adminDeepSeekBalanceList(t, f, false))
	if stub.count("sk-deepseek-a") != 3 || stub.count("sk-deepseek-c") != 2 {
		t.Fatalf("save did not clear the balance: %v", stub.calls)
	}
	// Refreshes share the discovery budget.
	if err := f.s.Redis.Set(f.ctx, "rp:discovery:"+f.operator.ID, 10, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	w := f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, map[string]bool{"refresh": true})
	expectStatus(t, w, 429)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("refresh limit without Retry-After")
	}
	own(adminDeepSeekBalanceList(t, f, false))
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), "sk-deepseek") || strings.Contains(string(raw), "proxy-secret") {
		t.Fatal("balances exposed a key or proxy credential")
	}
	// Redis failure fails the route closed.
	f.s.Redis.Close()
	adminDeepSeekError(t, f, path, map[string]any{}, 503, "balance_unavailable")
}
