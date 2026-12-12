package api

import (
	"context"
	"net/http"
	"strings"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/store"
)

// Reject common paste mistakes before either upstream discovery or storage.
// Opaque secrets cannot be classified reliably. Never infer the billing
// source from a key, or require branded key prefixes on compatible hosts.
func rejectSessionInput(w http.ResponseWriter, secret string) bool {
	value := strings.ToLower(strings.TrimSpace(secret))
	for _, prefix := range []string{"{", "[", "authorization:", "bearer ", "cookie:", "x-api-key:", "sk-ant-oat", "rp_live_", "rps_"} {
		if strings.HasPrefix(value, prefix) {
			fail(w, http.StatusBadRequest, "upstream_api_key_required", "Enter only the upstream API key, without a header, session, sign-in token or RelayPine key.")
			return true
		}
	}
	return false
}

// Pointer fields distinguish omission from an invalid, explicitly supplied zero.
// Creation may omit advanced settings; updates retain the full-object contract.
type credentialInput struct {
	domain.Credential
	AccountProof     string `json:"account_proof"`
	SecretValue      string `json:"secret"`
	RPMValue         *int   `json:"rpm"`
	TPMValue         *int   `json:"tpm"`
	ConcurrencyValue *int   `json:"max_concurrency"`
	EnabledValue     *bool  `json:"enabled"`
}

// credentialValues resolves a credential save against its endpoint, which it
// returns. A new key gets its endpoint's local defaults. A DeepSeek key gets
// no quota group: keys of one DeepSeek account share its balance and
// concurrency, and only the operator knows which keys those are, so the group
// is never filled in automatically.
func (s *Server) credentialValues(ctx context.Context, input credentialInput) (domain.Credential, domain.Endpoint, error) {
	c := input.Credential
	endpoints, err := s.Store.ListEndpoints(ctx)
	if err != nil {
		return c, domain.Endpoint{}, err
	}
	var endpoint domain.Endpoint
	for _, e := range endpoints {
		if e.ID == c.EndpointID {
			endpoint = e
			break
		}
	}
	if endpoint.ID == "" {
		return c, endpoint, store.ErrNotFound
	}
	if c.ID == "" {
		defaults := domain.DefaultCredential(endpoint)
		if strings.TrimSpace(c.Name) == "" {
			c.Name = defaults.Name
		}
		if strings.TrimSpace(c.QuotaGroup) == "" && endpoint.Provider != domain.VendorDeepSeek {
			c.QuotaGroup = defaults.QuotaGroup
		}
		c.RPM, c.TPM, c.MaxConcurrency, c.Enabled = defaults.RPM, defaults.TPM, defaults.MaxConcurrency, defaults.Enabled
	}
	if input.RPMValue != nil {
		c.RPM = *input.RPMValue
	}
	if input.TPMValue != nil {
		c.TPM = *input.TPMValue
	}
	if input.ConcurrencyValue != nil {
		c.MaxConcurrency = *input.ConcurrencyValue
	}
	if input.EnabledValue != nil {
		c.Enabled = *input.EnabledValue
	}
	c.Secret = strings.TrimSpace(input.SecretValue)
	c.Name = strings.TrimSpace(c.Name)
	c.QuotaGroup = strings.TrimSpace(c.QuotaGroup)
	c.WorkspaceID = strings.TrimSpace(c.WorkspaceID)
	return c, endpoint, nil
}
