package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDefaultCredentialForDeepSeek(t *testing.T) {
	// No quota group: only the operator knows which keys share an account.
	// Ten concurrent requests per key: three busy keys of worst-case requests
	// fit the gateway's memory (review round 1, R9).
	c := DefaultCredential(Endpoint{ID: DeepSeekEndpointID, Name: "DeepSeek official", Provider: "deepseek"})
	want := Credential{Name: "DeepSeek official key", EndpointID: DeepSeekEndpointID, QuotaGroup: "", Enabled: true, RPM: 10000, TPM: 100000000, MaxConcurrency: 10}
	if c != want {
		t.Fatalf("DeepSeek defaults %+v", c)
	}
	// The admin API accepts RPM 1-100,000, TPM 1-100,000,000 and concurrency
	// 1-1,000 (api/server.go), so the limits can be saved unchanged.
	if c.RPM < 1 || c.RPM > 100000 || c.TPM < 1 || c.TPM > 100000000 || c.MaxConcurrency < 1 || c.MaxConcurrency > 1000 {
		t.Fatalf("DeepSeek defaults outside the API bounds: %+v", c)
	}
	if c := DefaultCredential(Endpoint{ID: "end_ds", Provider: "deepseek"}); c.Name != "deepseek key" || c.QuotaGroup != "" || c.RPM != 10000 || c.MaxConcurrency != 10 {
		t.Fatalf("unnamed DeepSeek endpoint defaults %+v", c)
	}
}

func TestDefaultCredentialUnchangedForOtherEndpoints(t *testing.T) {
	for _, e := range []Endpoint{
		{ID: "openai-official", Name: "OpenAI official", Provider: "openai", BaseURL: "https://api.openai.com"},
		{ID: "anthropic-official", Name: "Anthropic official", Provider: "anthropic", BaseURL: "https://api.anthropic.com"},
		// A legacy endpoint at DeepSeek's host keeps the conservative defaults.
		{ID: "legacy", Name: "Legacy", Provider: "openai", BaseURL: "https://api.deepseek.com"},
		// As the backup API builds it.
		{ID: BackupEndpointID("openrouter"), Name: "OpenRouter"},
		{ID: "backup-odd", Name: "Odd", Role: RoleBackup, Vendor: "openrouter", Provider: "deepseek"},
	} {
		c := DefaultCredential(e)
		if c.RPM != 60 || c.TPM != 100000 || c.MaxConcurrency != 10 || c.QuotaGroup != "auto:"+e.ID || c.Name != e.Name+" key" || !c.Enabled || c.EndpointID != e.ID {
			t.Errorf("%s defaults %+v", e.ID, c)
		}
	}
	long := DefaultCredential(Endpoint{ID: "x", Name: strings.Repeat("密钥", 40), Provider: "deepseek"})
	if len(long.Name) > 120 || !strings.HasSuffix(long.Name, " key") || !utf8.ValidString(long.Name) {
		t.Fatalf("long name became %q", long.Name)
	}
}
