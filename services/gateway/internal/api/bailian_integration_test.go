package api

import (
	"encoding/json"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
)

func TestAdminBailianPreset(t *testing.T) {
	f := newAPIFixture(t)
	id := f.prefix + "bj"
	f.endpoints = append(f.endpoints, id)
	e := domain.Endpoint{ID: id, Name: "Test Beijing workspace", Provider: "bailian", Enabled: true, AuthMode: "bearer", Models: []string{"deepseek-flash"}, BaseURL: "https://ws-example123.cn-beijing.maas.aliyuncs.com/apps/anthropic"}
	save := func(x domain.Endpoint, status int) {
		t.Helper()
		w := f.call(t, "POST", "/api/admin/endpoints", f.operatorCookie, f.s.AdminAppURL, x)
		expectStatus(t, w, status)
	}
	wrong := e
	wrong.BaseURL += "/v1"
	save(wrong, 400)
	wrong = e
	wrong.Models = nil
	save(wrong, 400)
	wrong = e
	wrong.AuthMode = "x-api-key"
	save(wrong, 400)
	save(e, 200)
	w := f.call(t, "POST", "/api/admin/credentials", f.operatorCookie, f.s.AdminAppURL, map[string]any{"endpoint_id": id, "secret": "sk-synthetic-beijing", "tpm": 2000000})
	expectStatus(t, w, 200)
	var c domain.Credential
	if json.Unmarshal(w.Body.Bytes(), &c) != nil || c.ID == "" {
		t.Fatal("missing saved credential")
	}
	f.credentials = append(f.credentials, c.ID)
	if c.EndpointID != id || c.QuotaGroup == "" || c.TPM != 2000000 || strings.Contains(w.Body.String(), "sk-synthetic-beijing") {
		t.Fatal("invalid credential scope or response")
	}
	wrong = e
	wrong.BaseURL = strings.Replace(e.BaseURL, "example123", "another", 1)
	save(wrong, 409)
	wrong = e
	wrong.Provider = "deepseek"
	save(wrong, 409)
}
