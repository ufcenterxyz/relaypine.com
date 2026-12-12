package api

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/store"
)

func TestCredentialUsageCache(t *testing.T) {
	var cache credentialUsageCache
	var calls atomic.Int32
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			_, err := cache.load(context.Background(), func(ctx context.Context) (store.CredentialUsageReport, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("expected bounded query")
				}
				calls.Add(1)
				return store.CredentialUsageReport{}, nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatalf("concurrent misses issued %d queries", calls.Load())
	}
}

func TestAdminCredentialUsage(t *testing.T) {
	f := newAPIFixture(t)
	const path = "/api/admin/credentials/usage"
	body := struct{}{}
	_, customer := f.verifiedCustomer(t, "usage")
	expectStatus(t, f.call(t, "POST", path, customer, f.s.AppURL, body), 404)
	expectStatus(t, f.call(t, "POST", path, customer, f.s.AdminAppURL, body), 401)
	for _, raw := range []string{"null", `{"days":900}`} {
		expectStatus(t, f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, []byte(raw)), 400)
	}
	add := func() string {
		v := f.call(t, "POST", "/api/admin/credentials", f.operatorCookie, f.s.AdminAppURL, map[string]any{"endpoint_id": "openai-official", "secret": "test-only-upstream", "enabled": false})
		expectStatus(t, v, 200)
		c := decodeResponse[domain.Credential](t, v)
		f.credentials = append(f.credentials, c.ID)
		return c.ID
	}
	final, earlier, idle := add(), add(), add()
	now := time.Now().UTC()
	insert := func(status, code, usage, price string, cost int, held bool, at time.Time) string {
		id := f.prefix + testID()
		_, err := f.db.DB.ExecContext(f.ctx, `INSERT INTO requests (id,tenant_id,project_id,access_key_id,credential_id,provider,model,status,phase,error_code,usage_json,price_snapshot,cost_micros,cost_hold_active,reserved_micros,cost_reserved_micros,created_at,updated_at)
   VALUES(?,?,'project','key',?,'openai','sample',?,'settled',?,?,?,?,?,0,0,?,?)`, id, f.operator.TenantID, final, status, code, usage, price, cost, held, at, at)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	const known = `{"known":true,"input_tokens":2,"output_tokens":3,"cached_tokens":5,"cache_write_tokens":7,"image_input_tokens":11,"image_text_tokens":13,"image_output_tokens":17,"reasoning_tokens":2}`
	id := insert("completed", "", known, "{}", 25, false, now)
	insert("success", "", known, `{"billing_mode":"usage_only"}`, 100, false, now)
	insert("failed", "upstream_400", `{"known":false,"cost_basis":"reservation_bound"}`, "{}", 9, false, now)
	insert("pending_usage", "", "{}", "{}", 31, true, now)
	insert("in_progress", "", known, "{}", 1000, true, now)
	insert("success", "", known, "{}", 1000, false, now.AddDate(0, 0, -31))
	for range 2 {
		_, err := f.db.DB.ExecContext(f.ctx, `INSERT INTO attempts(id,request_id,credential_id,status,reserved_micros,created_at,updated_at) VALUES(?,?,?,'failed_over',0,?,?)`, testID(), id, earlier, now, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	w := f.call(t, "POST", path, f.operatorCookie, f.s.AdminAppURL, body)
	expectStatus(t, w, 200)
	if strings.Contains(w.Body.String(), "test-only-upstream") || strings.Contains(w.Body.String(), "masked_key") {
		t.Fatal("unexpected credential material")
	}
	report := decodeResponse[store.CredentialUsageReport](t, w)
	if report.Until.Sub(report.From) != 30*24*time.Hour {
		t.Fatal("wrong period")
	}
	want := map[string]store.CredentialUsageItem{
		final:   {CredentialID: final, Completed: 4, Successful: 2, UnknownUsage: 2, Tokens: 116, CostMicros: 25, BoundedMicros: 9, PendingCost: 1, Untracked: 1},
		earlier: {CredentialID: earlier, FailedOver: 2},
		idle:    {CredentialID: idle},
	}
	for _, item := range report.Items {
		if v, ok := want[item.CredentialID]; ok {
			if item != v {
				t.Errorf("got %+v want %+v", item, v)
			}
			delete(want, item.CredentialID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing rows %+v", want)
	}
}
