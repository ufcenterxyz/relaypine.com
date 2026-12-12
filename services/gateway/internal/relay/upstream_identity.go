package relay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

var providerReference = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,191}$`)

func singleReference(headers http.Header, key string) string {
	values := headers.Values(key)
	if len(values) != 1 || !providerReference.MatchString(values[0]) {
		return ""
	}
	switch strings.ToLower(values[0]) {
	case "undefined", "null", "none", "default", "unknown", "personal", "individual", "organization", "anonymous", "private", "redacted", "not-set":
		return ""
	}
	return values[0]
}

// A custom host may fabricate upstream headers. Accept identity evidence
// only from a successful metadata response at the provider's own origin.
func upstreamIdentity(endpoint domain.Endpoint, headers http.Header) domain.UpstreamIdentity {
	switch endpoint.OfficialVendor() {
	case domain.VendorOpenAI:
		return domain.VerifiedIdentity(domain.VendorOpenAI, singleReference(headers, "OpenAI-Organization"), singleReference(headers, "OpenAI-Project"))
	case domain.VendorAnthropic:
		return domain.VerifiedIdentity(domain.VendorAnthropic, validOrganizationID(singleReference(headers, "Anthropic-Organization-Id")), singleReference(headers, "Anthropic-Workspace-Id"))
	}
	return domain.UpstreamIdentity{}
}

// DiscoverUpstreamIdentity reads a single page of public model metadata for
// an already configured official key. It never calls inference or billing.
func DiscoverUpstreamIdentity(ctx context.Context, endpoint domain.Endpoint, key domain.Credential, proxyURL string) (domain.UpstreamIdentity, error) {
	if !domain.OfficialEndpoint(endpoint.Provider, endpoint.BaseURL) || endpoint.IsBackup() || endpoint.ID != key.EndpointID || key.Secret == "" || !domain.ValidAnthropicWorkspaceID(key.WorkspaceID) {
		return domain.UpstreamIdentity{}, discoveryError(400, "invalid_target", "Invalid account metadata source.")
	}
	tr, err := transport(proxyURL, false)
	if err != nil {
		return domain.UpstreamIdentity{}, discoveryError(400, "invalid_proxy", "Invalid upstream proxy.")
	}
	defer tr.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	d := discoveryClient{endpoint: endpoint, credential: key, client: client}
	query := url.Values{}
	if endpoint.Provider == domain.VendorAnthropic {
		query.Set("limit", "1")
	}
	var models struct {
		Data []json.RawMessage `json:"data"`
	}
	headers, err := d.get(ctx, "/v1/models", query, &models)
	if err != nil {
		return domain.UpstreamIdentity{}, err
	}
	if len(models.Data) == 0 {
		return domain.UpstreamIdentity{}, discoveryError(400, "no_models_available", "No models in metadata response.")
	}
	return upstreamIdentity(endpoint, headers), nil
}
