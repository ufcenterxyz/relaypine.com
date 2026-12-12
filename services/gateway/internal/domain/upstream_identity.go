package domain

import (
	"crypto/sha256"
	"encoding/hex"
)

// UpstreamIdentity contains only pseudonymous references. The provider's
// organization identifier is not evidence of the subscriber's legal status.
type UpstreamIdentity struct {
	AccountID  string
	Vendor     string
	ProjectRef string
}

func upstreamDigest(input string) string {
	digest := sha256.Sum256([]byte(input))
	return hex.EncodeToString(digest[:])
}

func VerifiedIdentity(vendor, org, project string) UpstreamIdentity {
	if org == "" || (vendor != VendorOpenAI && vendor != VendorAnthropic) {
		return UpstreamIdentity{}
	}
	digest := upstreamDigest(vendor + "\x00" + org)
	id := UpstreamIdentity{AccountID: "acct_" + digest[:32], Vendor: vendor}
	if project != "" {
		id.ProjectRef = upstreamDigest(digest + "\x00" + project)[:12]
	}
	return id
}

// Without organization evidence each credential gets its own record, even
// if its name, billing label or quota group matches another credential.
func IndependentIdentity(vendor, credentialID string) UpstreamIdentity {
	return UpstreamIdentity{Vendor: vendor, AccountID: "acct_" + upstreamDigest("independent\x00" + vendor + "\x00" + credentialID)[:32]}
}

func (id UpstreamIdentity) NewAccount(discovered bool) UpstreamAccount {
	label := map[string]string{"openai": "OpenAI", "anthropic": "Anthropic", "deepseek": "DeepSeek", "openrouter": "OpenRouter", "zenmux": "ZenMux"}[id.Vendor]
	if label == "" {
		label = "API"
	}
	return UpstreamAccount{ID: id.AccountID, Name: label + " · " + id.AccountID[5:13], Kind: "unknown", Vendor: id.Vendor,
		PlanIDs: []string{}, Members: []UpstreamAccountMember{}, Discovered: discovered}
}
