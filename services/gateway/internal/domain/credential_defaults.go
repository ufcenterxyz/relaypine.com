package domain

import "strings"

// DefaultCredential supplies local guardrails, not an assertion about provider
// capacity or balance. Unknown keys on one endpoint share a conservative bucket.
//
// DeepSeek publishes no per-key RPM or TPM limit and sends no rate-limit
// headers; it limits concurrent requests per account (2,500 on deepseek-flash,
// 500 on deepseek-v4-pro). Its keys therefore default to RPM and TPM limits
// that never throttle an account before DeepSeek does, and to 10 concurrent
// requests. That is a per-key guardrail sized for the gateway's memory, not a
// bound on it: a worst-case DeepSeek request (a body near the 2 MiB limit and
// a long streamed reply) holds about 9 MiB of live heap while it streams, and
// 10-15 MiB while it is saved, so three keys at 10 fill about 60% of a 1Gi
// gateway with a 600MiB GOMEMLIMIT (load test of 2026-12-01). They get no
// quota group: keys of one DeepSeek account share its balance and
// concurrency, and only the operator knows which keys belong to the same
// account.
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
		c.RPM, c.TPM, c.MaxConcurrency = 10000, 100000000, 10
	}
	return c
}
