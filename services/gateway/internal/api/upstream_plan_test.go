package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

func TestUpstreamPlanInput(t *testing.T) {
	const start = `{"kind":"monthly","name":"Plan","unit":"usd","allowance":999999999.999999`
	readPlan := func(tail string) (domain.UpstreamPlan, error) {
		r := httptest.NewRequest("POST", "/", strings.NewReader(start+tail))
		r.Header.Set("Content-Type", "application/json")
		return readUpstreamPlan(r)
	}
	for _, tail := range []string{`,"id":null}`, `,"allowance":1}`, `,"name":"other"}`, `,"remaining":"0"}`, `,"remaining":null}`, `,"remaining":true}`, `,"remaining":[]}`, `,"ID":"test"}`, `,"extra":true}`, `} {}`} {
		if _, err := readPlan(tail); err == nil {
			t.Errorf("accepted %s", tail)
		}
	}
	for _, tail := range []string{`,"archived":"false"}`, `,"archived":null}`, `,"archived":false,"archived":true}`} {
		if _, err := readPlan(tail); err == nil {
			t.Errorf("accepted %s", tail)
		}
	}
	p, err := readPlan(`,"remaining":0,"archived":true}`)
	if err != nil || !p.Archived || p.Allowance != "999999999.999999" || p.Remaining == nil || *p.Remaining != "0" {
		t.Fatal("amounts did not round-trip")
	}
}

func TestAdminUpstreamPlans(t *testing.T) {
	f := newAPIFixture(t)
	const path = "/api/admin/upstream-plans"
	post := func(path string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, body)
		expectStatus(t, w, status)
		return w
	}
	p := domain.UpstreamPlan{Name: "  Monthly  ", Kind: "monthly", Unit: "usd", Allowance: "999999999.999999", Remaining: new(json.Number("0.000001")), CheckedAt: "client"}
	_, customer := f.verifiedCustomer(t, "plan")
	expectStatus(t, f.call(t, "POST", path, customer, f.s.AppURL, p), 404)
	expectStatus(t, f.call(t, "POST", path, customer, f.s.AdminAppURL, p), 401)
	expectStatus(t, f.call(t, "GET", path, f.operatorCookie, f.s.AdminAppURL, nil), 405)
	missing := "plan_" + testID() + testID()
	for _, id := range []string{"routing", domain.DeepSeekOffPeakSettingID, "plan_bad", strings.ToUpper(missing)} {
		p.ID = id
		post(path, p, 400)
	}
	p.ID = missing
	post(path, p, 404)
	p.ID = ""
	p = decodeResponse[domain.UpstreamPlan](t, post(path, p, 200))
	if !strings.HasPrefix(p.ID, "plan_") || p.Name != "Monthly" {
		t.Fatal("invalid returned plan")
	}
	t.Cleanup(func() { f.db.DB.ExecContext(context.Background(), "DELETE FROM settings WHERE id=?", p.ID) })
	if _, err := time.Parse(time.RFC3339, p.CheckedAt); err != nil {
		t.Fatal(err)
	}
	checked := p.CheckedAt
	p.Name, p.NextDate, p.CheckedAt = "Edited", "2030-01-01", "spoof"
	p = decodeResponse[domain.UpstreamPlan](t, post(path, p, 200))
	if p.CheckedAt != checked {
		t.Fatal("metadata changed server timestamp")
	}
	const credentials = "/api/admin/credentials"
	entry := map[string]any{"endpoint_id": "openai-official", "secret": "test-only-upstream", "plan_id": p.ID, "billing_source": "metered"}
	post(credentials, entry, 400)
	entry["billing_source"] = "plan_credits"
	for _, id := range []string{"routing", missing} {
		entry["plan_id"] = id
		post(credentials, entry, 400)
	}
	entry["plan_id"] = p.ID
	c := decodeResponse[domain.Credential](t, post(credentials, entry, 200))
	f.credentials = append(f.credentials, c.ID)
	c.PlanID, c.BillingSource, c.Enabled = "", "", false
	c = decodeResponse[domain.Credential](t, post(credentials, c, 200))
	if c.PlanID != p.ID || c.BillingSource != "plan_credits" || c.Enabled {
		t.Fatal("legacy edit lost plan")
	}
	p.Archived = true
	p = decodeResponse[domain.UpstreamPlan](t, post(path, p, 200))
	state := f.call(t, "GET", "/api/state", f.operatorCookie, f.s.AdminAppURL, nil)
	expectStatus(t, state, 200)
	snap := decodeResponse[domain.Snapshot](t, state)
	if !slices.ContainsFunc(snap.UpstreamPlans, func(v domain.UpstreamPlan) bool {
		return v.ID == p.ID && v.Archived && v.Allowance == "999999999.999999" && v.Remaining != nil && *v.Remaining == "0.000001" && v.CheckedAt == checked
	}) {
		t.Fatal("missing plan or inexact values")
	}
	if !slices.ContainsFunc(snap.Credentials, func(v domain.Credential) bool {
		return v.ID == c.ID && v.PlanID == p.ID
	}) {
		t.Fatal("archive changed credential link")
	}
	p.Archived = false
	if restored := decodeResponse[domain.UpstreamPlan](t, post(path, p, 200)); restored.Archived || restored.CheckedAt != checked {
		t.Fatal("restore should resume reminders and preserve the balance timestamp")
	}
	public := f.call(t, "GET", "/api/state", customer, f.s.AppURL, nil)
	expectStatus(t, public, 200)
	if strings.Contains(public.Body.String(), "upstream_plans") || strings.Contains(public.Body.String(), p.ID) {
		t.Fatal("plan leaked")
	}
	c.PlanID = ""
	if next := decodeResponse[domain.Credential](t, post(credentials, c, 200)); next.PlanID != "" || next.BillingSource != "plan_credits" {
		t.Fatal("unbind failed")
	}
	c.PlanID = p.ID
	post(credentials, c, 200)
	rotation := struct {
		domain.Credential
		Secret string `json:"secret"`
	}{c, "next-example"}
	rotation.PlanID, rotation.BillingSource = "", ""
	if next := decodeResponse[domain.Credential](t, post(credentials, rotation, 200)); next.PlanID != "" || next.BillingSource != "" {
		t.Fatal("rotation inherited stale plan")
	}
	p.Remaining = nil
	p = decodeResponse[domain.UpstreamPlan](t, post(path, p, 200))
	if p.CheckedAt != "" || p.Remaining != nil {
		t.Fatal("missing remaining should clear timestamp")
	}
}
