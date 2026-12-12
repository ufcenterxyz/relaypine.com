package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
)

func TestCredentialPasteGuard(t *testing.T) {
	for _, bad := range []string{`{"session":"example"}`, "  Cookie: example", "Authorization: example", "Bearer example", "sk-ant-oat01-example", "rp_live_example", "rps_example", "x-api-key: example"} {
		w := httptest.NewRecorder()
		if !rejectSessionInput(w, bad) || w.Code != 400 || strings.Contains(w.Body.String(), bad) {
			t.Fatal("expected a non-echoing refusal")
		}
	}
	for _, allowed := range []string{"", "custom-opaque-key", "sk-ant-api03-example", "sk-proj-example"} {
		if rejectSessionInput(httptest.NewRecorder(), allowed) {
			t.Fatal("API key or empty rotation was rejected")
		}
	}
}

func TestAdminUpstreamCredentialPolicy(t *testing.T) {
	f := newAPIFixture(t)
	post := func(path string, body any, status int, code string) *httptest.ResponseRecorder {
		t.Helper()
		w := f.call(t, "POST", "/api/admin/"+path, f.operatorCookie, f.s.AdminAppURL, body)
		expectStatus(t, w, status)
		if code != "" && !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
			t.Fatalf("%s: expected %s, got %s", path, code, w.Body.String())
		}
		return w
	}
	e := domain.Endpoint{ID: f.prefix + "host", Name: "Example host", Provider: "openai", BaseURL: "https://a.example.test", Enabled: true}
	f.endpoints = append(f.endpoints, e.ID)
	post("endpoints", e, 200, "")
	// Hosts without credentials can still move.
	e.BaseURL = "https://b.example.test"
	post("endpoints", e, 200, "")
	for _, path := range []string{"credentials", "credentials/discover"} {
		post(path, map[string]any{"endpoint_id": e.ID, "secret": "Bearer example"}, 400, "upstream_api_key_required")
	}
	for _, path := range []string{"backups", "backups/check"} {
		post(path, map[string]any{"vendor": "openrouter", "management_key": "Cookie: example"}, 400, "upstream_api_key_required")
	}
	post("credentials", map[string]any{"endpoint_id": e.ID, "secret": "opaque-example", "billing_source": "session"}, 400, "invalid_billing_source")
	created := post("credentials", map[string]any{"endpoint_id": e.ID, "secret": "opaque-example", "billing_source": "plan_credits", "enabled": false}, 200, "")
	c := decodeResponse[domain.Credential](t, created)
	f.credentials = append(f.credentials, c.ID)
	if c.BillingSource != "plan_credits" || c.Enabled || c.MaskedKey == "" || strings.Contains(created.Body.String(), "opaque-example") {
		t.Fatal("wrong metadata or secret echoed")
	}
	// Even a disabled credential can be used for model discovery.
	for _, origin := range []string{"https://c.example.test", "https://b.example.test:8443"} {
		e.BaseURL = origin
		post("endpoints", e, 409, "endpoint_origin_locked")
	}
	e.BaseURL = "https://B.example.test:443/v1"
	post("endpoints", e, 200, "")
	// An older client toggles the credential without resending the label.
	c.BillingSource = ""
	c.Enabled = true
	post("credentials", c, 200, "")
	state := f.call(t, "GET", "/api/state", f.operatorCookie, f.s.AdminAppURL, nil)
	expectStatus(t, state, 200)
	if strings.Contains(state.Body.String(), "opaque-example") {
		t.Fatal("secret in snapshot")
	}
	var found bool
	for _, item := range decodeResponse[domain.Snapshot](t, state).Credentials {
		if item.ID == c.ID {
			found = true
			if !item.Enabled || item.BillingSource != "plan_credits" || item.BudgetMicros != c.BudgetMicros || item.SpentMicros != 0 || item.HeldMicros != 0 {
				t.Fatal("unexpected snapshot after toggle")
			}
		}
	}
	if !found {
		t.Fatal("saved credential missing")
	}
	for _, source := range []string{"metered", "unclassified", "plan_credits"} {
		c.BillingSource = source
		if next := decodeResponse[domain.Credential](t, post("credentials", c, 200, "")); next.BillingSource != source || next.MaskedKey != c.MaskedKey || next.QuotaGroup != c.QuotaGroup {
			t.Fatal("billing label changed the key or quota group")
		}
	}
	update := map[string]any{"id": c.ID, "name": c.Name, "endpoint_id": c.EndpointID, "secret": "another-example", "enabled": true, "rpm": c.RPM, "tpm": c.TPM, "max_concurrency": c.MaxConcurrency, "quota_group": c.QuotaGroup}
	if next := decodeResponse[domain.Credential](t, post("credentials", update, 200, "")); next.BillingSource != "" {
		t.Fatal("a new secret inherited a stale label")
	}
}
