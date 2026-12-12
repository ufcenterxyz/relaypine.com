package api

import (
	"context"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/relay"
	"relaypine.com/gateway/internal/store"
)

func TestUpstreamAccountDiscoveryRoundTrip(t *testing.T) {
	f := newAPIFixture(t)
	f.enablePublicRequests(t)
	const path = "/api/admin/credentials"
	var n int
	if err := f.db.DB.QueryRow("SELECT COUNT(*) FROM settings WHERE id=?", store.UpstreamAccountsSettingID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Skip("requires an empty account directory")
	}
	t.Cleanup(func() { f.db.DB.Exec("DELETE FROM settings WHERE id=?", store.UpstreamAccountsSettingID) })
	identity := domain.VerifiedIdentity("anthropic", "example-organization", "wrkspc_Sample")
	f.s.discoverFunc = func(ctx context.Context, e domain.Endpoint, c domain.Credential, proxy string, private bool) (relay.DiscoveryResult, error) {
		return relay.DiscoveryResult{Status: "verified", Identity: identity, WorkspaceID: "wrkspc_Sample"}, nil
	}
	body := map[string]string{"secret": "test-only-example", "endpoint_id": "anthropic-official"}
	w := f.call(t, "POST", path+"/discover", f.operatorCookie, f.s.AdminAppURL, body)
	expectStatus(t, w, 200)
	proof := decodeResponse[relay.DiscoveryResult](t, w).AccountProof
	if proof == "" || strings.Contains(w.Body.String(), identity.AccountID) || strings.Contains(w.Body.String(), body["secret"]) {
		t.Fatal("missing proof or internal data exposed")
	}
	body["account_proof"] = proof
	// The workspace selected by discovery is part of the evidence.
	expectStatus(t, f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, body), 400)
	body["workspace_id"] = "wrkspc_Sample"
	w = f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, body)
	expectStatus(t, w, 200)
	saved := decodeResponse[domain.Credential](t, w)
	f.credentials = append(f.credentials, saved.ID)
	w = f.call(t, "GET", "/api/state", f.operatorCookie, f.s.AdminAppURL, nil)
	expectStatus(t, w, 200)
	accounts := decodeResponse[domain.Snapshot](t, w).UpstreamAccounts
	if len(accounts) != 1 || accounts[0].ID != identity.AccountID || !accounts[0].Discovered || len(accounts[0].Members) != 1 || accounts[0].Members[0].ProjectRef != identity.ProjectRef || accounts[0].Members[0].CredentialID != saved.ID {
		t.Fatal("missing verified membership")
	}
	if strings.Contains(w.Body.String(), proof) || strings.Contains(w.Body.String(), body["secret"]) {
		t.Fatal("temporary proof or secret in snapshot")
	}
}
