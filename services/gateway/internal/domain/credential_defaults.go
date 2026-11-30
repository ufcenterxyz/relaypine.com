package domain

import "strings"

// DefaultCredential supplies local guardrails, not an assertion about provider
// capacity or balance. Unknown keys on one endpoint share a conservative bucket.
//
// DeepSeek publishes no per-key RPM or TPM limit and sends no rate-limit
// headers; it limits concurrent requests per account (2,500 on deepseek-flash,
// 500 on deepseek-v4-pro). Its keys therefore default to RPM and TPM limits
// that never throttle an account before DeepSeek does, and to 20 concurrent
// requests, which bounds the gateway's own memory. They get no quota group:
// keys of one DeepSeek account share its balance and concurrency, and only the
// operator knows which keys belong to the same account.
func DefaultCredential(endpoint Endpoint) Credential {
	name := strings.TrimSpace(endpoint.Name)
	if name == "" {
		name = endpoint.Provider
	}
	runes := []rune(name)
	for len(string(runes)) > 116 {
		runes = runes[:len(runes)-1]
	}
	c := Credential{
		Name: string(runes) + " key", EndpointID: endpoint.ID,
		QuotaGroup: "auto:" + endpoint.ID, Enabled: true,
		RPM: 60, TPM: 100000, MaxConcurrency: 10,
	}
	if endpoint.Provider == VendorDeepSeek && !endpoint.IsBackup() {
		c.QuotaGroup = ""
		c.RPM, c.TPM, c.MaxConcurrency = 10000, 100000000, 20
	}
	return c
}
