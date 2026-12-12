package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/store"
)

func TestAdminUpstreamAccounts(t *testing.T) {
	f := newAPIFixture(t)
	const path = "/api/admin/upstream-accounts"
	const link = path + "/link"
	const setting = store.UpstreamAccountsSettingID
	var prior []byte
	err := f.db.DB.QueryRowContext(f.ctx, "SELECT config FROM settings WHERE id=?", setting).Scan(&prior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if prior == nil {
			f.db.DB.ExecContext(context.Background(), "DELETE FROM settings WHERE id=?", setting)
		} else {
			f.db.DB.ExecContext(context.Background(), "UPDATE settings SET config=? WHERE id=?", prior, setting)
		}
	})
	post := func(path string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, body)
		expectStatus(t, w, status)
		return w
	}
	_, customer := f.verifiedCustomer(t, "accounts")
	for _, route := range []string{path, link} {
		expectStatus(t, f.call(t, "POST", route, customer, f.s.AppURL, nil), 404)
		expectStatus(t, f.call(t, "POST", route, customer, f.s.AdminAppURL, nil), 401)
		expectStatus(t, f.call(t, "GET", route, f.operatorCookie, f.s.AdminAppURL, nil), 405)
	}
	plan, err := f.db.SaveUpstreamPlan(f.ctx, domain.UpstreamPlan{Name: "Monthly", Kind: "monthly", Unit: "requests", Allowance: "10"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.db.DB.ExecContext(context.Background(), "DELETE FROM settings WHERE id=?", plan.ID) })
	entry := map[string]any{"name": "  Primary  ", "kind": "organization", "metered": true, "vendor": "openai", "plan_ids": []string{plan.ID}, "discovered": true}
	post(path, entry, 400)
	delete(entry, "discovered")
	entry["members"] = []any{}
	post(path, entry, 400)
	delete(entry, "members")
	account := decodeResponse[domain.UpstreamAccount](t, post(path, entry, 200))
	if account.Name != "Primary" || account.Discovered || len(account.PlanIDs) != 1 || account.Members == nil {
		t.Fatal("bad account creation response")
	}
	post(path, entry, 409)
	entry["plan_ids"] = []string{plan.ID, plan.ID}
	post(path, entry, 400)
	entry["plan_ids"] = []string{"routing"}
	post(path, entry, 400)
	entry["plan_ids"] = []string{}
	other := decodeResponse[domain.UpstreamAccount](t, post(path, entry, 200))
	entry["vendor"] = "anthropic"
	wrong := decodeResponse[domain.UpstreamAccount](t, post(path, entry, 200))
	entry["id"] = account.ID
	post(path, entry, 409)
	const secret = "fixture-account-secret"
	c := decodeResponse[domain.Credential](t, post("/api/admin/credentials", map[string]any{"endpoint_id": "openai-official", "secret": secret}, 200))
	f.credentials = append(f.credentials, c.ID)
	binding := map[string]string{"credential_id": c.ID}
	post(link, binding, 400)
	binding["account_id"] = wrong.ID
	post(link, binding, 409)
	binding["account_id"] = account.ID
	post(link, binding, 200)
	entry["vendor"], entry["plan_ids"] = "openai", []string{plan.ID}
	edited := decodeResponse[domain.UpstreamAccount](t, post(path, entry, 200))
	if len(edited.Members) != 1 || edited.Members[0].CredentialID != c.ID {
		t.Fatal("account edit changed membership")
	}
	check := func(want string) {
		t.Helper()
		w := f.call(t, "GET", "/api/state", f.operatorCookie, f.s.AdminAppURL, nil)
		expectStatus(t, w, 200)
		if strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), `"stamp"`) {
			t.Fatal("private binding data exposed")
		}
		var got string
		for _, a := range decodeResponse[domain.Snapshot](t, w).UpstreamAccounts {
			for _, m := range a.Members {
				if m.CredentialID == c.ID {
					got += a.ID
				}
			}
		}
		if got != want {
			t.Fatalf("key assigned to %q, want %q", got, want)
		}
	}
	for _, id := range []string{other.ID, "", account.ID} {
		binding["account_id"] = id
		post(link, binding, 200)
		check(id)
	}
	post("/api/admin/credentials", struct {
		domain.Credential
		Secret string `json:"secret"`
	}{c, "rotated-fixture-secret"}, 200)
	check("")
	public := f.call(t, "GET", "/api/state", customer, f.s.AppURL, nil)
	expectStatus(t, public, 200)
	if strings.Contains(public.Body.String(), "upstream_accounts") || strings.Contains(public.Body.String(), account.ID) {
		t.Fatal("account data exposed to customer")
	}
}
