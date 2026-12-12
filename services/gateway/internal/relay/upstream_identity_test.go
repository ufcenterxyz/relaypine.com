package relay

import (
	"net/http"
	"testing"

	"relaypine.com/gateway/internal/domain"
)

func TestUpstreamIdentityEvidence(t *testing.T) {
	e := domain.Endpoint{Provider: "openai", BaseURL: "https://api.openai.com/v1"}
	headers := http.Header{}
	headers.Set("OpenAI-Organization", "org-test-team-a")
	headers.Set("OpenAI-Project", "proj-x")
	first := upstreamIdentity(e, headers)
	headers.Set("OpenAI-Project", "proj-y")
	second := upstreamIdentity(e, headers)
	if first.AccountID == "" || first.AccountID != second.AccountID || first.ProjectRef == "" || first.ProjectRef == second.ProjectRef {
		t.Fatal("projects must remain separate in one account")
	}
	headers.Add("OpenAI-Organization", "org-other")
	if upstreamIdentity(e, headers).AccountID != "" {
		t.Fatal("conflicting headers used")
	}
	for _, v := range []string{"", "none", "null", "default", "personal", "unknown", "org-one, org-two"} {
		headers.Set("OpenAI-Organization", v)
		if upstreamIdentity(e, headers).AccountID != "" {
			t.Errorf("accepted placeholder or invalid reference %q", v)
		}
	}
	headers.Set("OpenAI-Organization", "org-test-team-a")
	e.BaseURL = "https://compatible.example.test"
	if upstreamIdentity(e, headers).AccountID != "" {
		t.Fatal("trusted compatible host")
	}
	e = domain.Endpoint{Provider: "anthropic", BaseURL: "https://api.anthropic.com"}
	headers.Set("Anthropic-Organization-Id", "12345678-1234-1234-1234-123456789abc")
	headers.Set("Anthropic-Workspace-Id", "wrkspc_123")
	a := upstreamIdentity(e, headers)
	if a.AccountID == "" || a.ProjectRef == "" || a.Vendor != "anthropic" {
		t.Fatal("missing workspace reference")
	}
	headers.Set("Anthropic-Organization-Id", "not-a-uuid")
	if upstreamIdentity(e, headers).AccountID != "" {
		t.Fatal("trusted invalid organization")
	}
}
