package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

// opsTest is a store opened with OpenOps on the integration database and the
// rows one test inserted, all named with its own prefix and deleted after it.
type opsTest struct {
	t      *testing.T
	s      *Store
	ctx    context.Context
	prefix string
	rows   map[string][]string // table -> IDs
}

func newOpsTest(t *testing.T) *opsTest {
	t.Helper()
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN not set; real MySQL integration test skipped")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	master := os.Getenv("MASTER_KEY")
	if master == "" {
		master = base64.StdEncoding.EncodeToString(make([]byte, 32))
	}
	// Open creates the schema of a fresh database; the operations under test
	// run on OpenOps, which never migrates.
	full, err := Open(ctx, dsn, master, Config{SuperAdminEmail: "administrator@store.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	full.Close()
	s, err := OpenOps(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 5)
	rand.Read(b)
	o := &opsTest{t: t, s: s, ctx: ctx, prefix: "l0ops" + hex.EncodeToString(b) + "-", rows: map[string][]string{}}
	t.Cleanup(func() {
		clean := context.Background()
		for _, table := range []string{"requests", "credentials", "endpoints", "models", "tenants"} {
			for _, id := range o.rows[table] {
				if _, err := s.DB.ExecContext(clean, "DELETE FROM "+table+" WHERE id=?", id); err != nil {
					t.Logf("cleanup %s %s: %v", table, id, err)
				}
			}
		}
		s.Close()
	})
	return o
}

func (o *opsTest) exec(query string, args ...any) {
	o.t.Helper()
	if _, err := o.s.DB.ExecContext(o.ctx, query, args...); err != nil {
		o.t.Fatalf("%s: %v", query, err)
	}
}

// endpoint inserts an endpoint row as raw JSON, as an older or newer release
// could have written it.
func (o *opsTest) endpoint(name string, config map[string]any) string {
	o.t.Helper()
	id := o.prefix + name
	config["id"] = id
	raw, _ := json.Marshal(config)
	o.exec("INSERT INTO endpoints(id,config) VALUES(?,?)", id, raw)
	o.rows["endpoints"] = append(o.rows["endpoints"], id)
	return id
}

func (o *opsTest) credential(name, endpointID string, enabled bool) string {
	o.t.Helper()
	id := o.prefix + name
	raw, _ := json.Marshal(domain.Credential{ID: id, Name: name, EndpointID: endpointID, MaskedKey: "sk-...0000", Enabled: enabled, RPM: 60, TPM: 100000, MaxConcurrency: 10})
	o.exec("INSERT INTO credentials(id,endpoint_id,config,encrypted_secret) VALUES(?,?,?,?)", id, endpointID, raw, []byte("not a sealed secret"))
	o.rows["credentials"] = append(o.rows["credentials"], id)
	return id
}

func (o *opsTest) model(name string, m domain.Model) string {
	o.t.Helper()
	m.ID = o.prefix + name
	raw, _ := json.Marshal(m)
	o.exec("INSERT INTO models(id,config,version) VALUES(?,?,1)", m.ID, raw)
	o.rows["models"] = append(o.rows["models"], m.ID)
	return m.ID
}

// config reads a row's stored JSON as a map.
func (o *opsTest) config(table, id string) map[string]any {
	o.t.Helper()
	var raw []byte
	if err := o.s.DB.QueryRowContext(o.ctx, "SELECT config FROM "+table+" WHERE id=?", id).Scan(&raw); err != nil {
		o.t.Fatalf("%s %s: %v", table, id, err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		o.t.Fatal(err)
	}
	return out
}

// keepForeignRows restores, after the test, every endpoint and credential row
// that existed before it, such as a seeded DeepSeek endpoint the kill switch
// disables along with the test's own rows.
func (o *opsTest) keepForeignRows() {
	o.t.Helper()
	saved := map[string]map[string]string{}
	for _, table := range []string{"endpoints", "credentials"} {
		saved[table] = map[string]string{}
		rows, err := o.s.DB.QueryContext(o.ctx, "SELECT id,CAST(config AS CHAR) FROM "+table)
		if err != nil {
			o.t.Fatal(err)
		}
		for rows.Next() {
			var id, raw string
			if err = rows.Scan(&id, &raw); err != nil {
				o.t.Fatal(err)
			}
			saved[table][id] = raw
		}
		if err = opsCloseRows(rows); err != nil {
			o.t.Fatal(err)
		}
	}
	o.t.Cleanup(func() {
		for table, rows := range saved {
			for id, raw := range rows {
				if _, err := o.s.DB.ExecContext(context.Background(), "UPDATE "+table+" SET config=? WHERE id=? AND CAST(config AS CHAR)<>?", raw, id, raw); err != nil {
					o.t.Logf("restore %s %s: %v", table, id, err)
				}
			}
		}
	})
}

func (o *opsTest) own(changes []DeepSeekSwitchChange) []DeepSeekSwitchChange {
	out := []DeepSeekSwitchChange{}
	for _, c := range changes {
		if strings.HasPrefix(c.ID, o.prefix) {
			out = append(out, c)
		}
	}
	return out
}

func TestOpenOpsRefusesBadDSNs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := OpenOps(ctx, "user@tcp(127.0.0.1:1/db"); err == nil || err.Error() != "invalid MySQL DSN" {
		t.Fatalf("malformed DSN: %v", err)
	}
	_, err := OpenOps(ctx, "user:s3cret-pass-xyz@tcp(127.0.0.1:1)/db")
	if err == nil || strings.Contains(err.Error(), "s3cret-pass-xyz") {
		t.Fatalf("unreachable MySQL: %v", err)
	}
}

func TestMySQLDeepSeekOffPeakState(t *testing.T) {
	o := newOpsTest(t)
	var saved []byte
	err := o.s.DB.QueryRowContext(o.ctx, "SELECT config FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID).Scan(&saved)
	existed := err == nil
	t.Cleanup(func() {
		clean := context.Background()
		if existed {
			o.s.DB.ExecContext(clean, "UPDATE settings SET config=? WHERE id=?", saved, domain.DeepSeekOffPeakSettingID)
		} else {
			o.s.DB.ExecContext(clean, "DELETE FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID)
		}
	})
	o.exec("DELETE FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID)
	if state, err := o.s.DeepSeekOffPeakState(o.ctx); err != nil || state != (domain.OffPeakState{}) {
		t.Fatalf("missing state %+v %v", state, err)
	}
	checked := time.Date(2026, 12, 1, 11, 0, 0, 123000000, time.FixedZone("CST", 8*3600))
	if err := o.s.SetDeepSeekOffPeakState(o.ctx, domain.OffPeakState{Suspended: true, Reason: "DeepSeek's off-peak schedule changed.", CheckedAt: checked}); err != nil {
		t.Fatal(err)
	}
	state, err := o.s.DeepSeekOffPeakState(o.ctx)
	if err != nil || !state.Suspended || state.Reason != "DeepSeek's off-peak schedule changed." || !state.CheckedAt.Equal(checked) || state.CheckedAt.Location() != time.UTC {
		t.Fatalf("suspended state %+v %v", state, err)
	}
	report, err := o.s.DeepSeekStatus(o.ctx)
	if err != nil || !report.OffPeak.Suspended || report.OffPeak.Reason != state.Reason {
		t.Fatalf("status off-peak %+v %v", report.OffPeak, err)
	}
	if err := o.s.SetDeepSeekOffPeakState(o.ctx, domain.OffPeakState{CheckedAt: checked.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if state, err = o.s.DeepSeekOffPeakState(o.ctx); err != nil || state.Suspended || state.Reason != "" || !state.CheckedAt.Equal(checked.Add(time.Hour)) {
		t.Fatalf("cleared state %+v %v", state, err)
	}
	var raw string
	if err := o.s.DB.QueryRowContext(o.ctx, "SELECT CAST(config AS CHAR) FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID).Scan(&raw); err != nil || strings.Contains(raw, "reason") || !strings.Contains(raw, `"suspended": false`) {
		t.Fatalf("stored state %s %v", raw, err)
	}
	if err := o.s.SetDeepSeekOffPeakState(o.ctx, domain.OffPeakState{Suspended: true, Reason: strings.Repeat("x", 1025)}); err == nil {
		t.Fatal("accepted an oversized reason")
	}
	// An unreadable state fails closed: the relay then settles at peak.
	o.exec("UPDATE settings SET config=? WHERE id=?", "[1]", domain.DeepSeekOffPeakSettingID)
	if _, err := o.s.DeepSeekOffPeakState(o.ctx); err == nil {
		t.Fatal("read an invalid state")
	}
	if report, err = o.s.DeepSeekStatus(o.ctx); err != nil || !report.OffPeak.Suspended {
		t.Fatalf("status with an invalid state %+v %v", report.OffPeak, err)
	}
}

func TestMySQLDeepSeekStatus(t *testing.T) {
	o := newOpsTest(t)
	before, err := o.s.DeepSeekStatus(o.ctx)
	if err != nil {
		t.Fatal(err)
	}
	dsA := o.endpoint("ds-a", map[string]any{"name": "DeepSeek A", "provider": "deepseek", "base_url": "https://api.deepseek.com", "auth_mode": "bearer", "enabled": true, "models": []string{}})
	dsB := o.endpoint("ds-b", map[string]any{"name": "DeepSeek B", "provider": "deepseek", "base_url": "https://api.deepseek.com", "auth_mode": "bearer", "enabled": false, "models": []string{"deepseek-flash"}})
	legacyO := o.endpoint("legacy-o", map[string]any{"name": "Old DeepSeek", "provider": "openai", "base_url": "https://API.DeepSeek.com.", "auth_mode": "bearer", "enabled": true, "models": []string{}})
	legacyA := o.endpoint("legacy-a", map[string]any{"name": "Old DeepSeek Anthropic", "provider": "anthropic", "base_url": "https://api.deepseek.com/anthropic", "auth_mode": "bearer", "enabled": true})
	o.endpoint("legacy-off", map[string]any{"name": "Disabled DeepSeek", "provider": "openai", "base_url": "https://api.deepseek.com/v1", "auth_mode": "bearer", "enabled": false, "models": []string{}})
	o.endpoint("compat-a", map[string]any{"name": "Compatible", "provider": "anthropic", "base_url": "https://compatible.example", "auth_mode": "x-api-key", "enabled": true, "models": []string{"*"}})
	o.endpoint("compat-listed", map[string]any{"name": "Listed", "provider": "anthropic", "base_url": "https://compatible.example", "auth_mode": "x-api-key", "enabled": true, "models": []string{"claude-x"}})
	o.endpoint("anthropic", map[string]any{"name": "Anthropic", "provider": "anthropic", "base_url": "https://api.anthropic.com", "auth_mode": "x-api-key", "enabled": true, "models": []string{}})
	credA1 := o.credential("cred-a1", dsA, true)
	o.credential("cred-a2", dsA, false)
	o.credential("cred-b1", dsB, true)
	o.credential("cred-l", legacyO, true)
	ds := domain.Model{Name: "DeepSeek Flash", Provider: "deepseek", UpstreamModel: "deepseek-flash", Enabled: true, PricingReference: &domain.PriceReference{Provider: "deepseek"},
		OffPeak: &domain.OffPeakPrice{Schedule: domain.OffPeakScheduleDeepSeek}}
	flash := o.model("flash", ds)
	named := ds
	named.Name, named.PricingReference, named.OffPeak = "Claude Opus (DeepSeek)", nil, nil
	namedID := o.model("named", named)
	legacyChat := o.model("legacy-chat", domain.Model{Name: "Old chat", Provider: "openai", UpstreamModel: "deepseek-chat", Enabled: true})
	o.model("claude-manual", domain.Model{Name: "Claude", Provider: "anthropic", UpstreamModel: "claude-opus-5-5", Enabled: true})
	o.model("claude-off", domain.Model{Name: "Claude", Provider: "anthropic", UpstreamModel: "Claude-Sonnet-5", Enabled: false})
	o.model("claude-ref", domain.Model{Name: "Claude", Provider: "anthropic", UpstreamModel: "claude-opus-5-5", Enabled: true, PricingReference: &domain.PriceReference{Provider: "anthropic"}})
	o.model("gpt", domain.Model{Name: "GPT", Provider: "openai", UpstreamModel: "gpt-6.1-terra", Enabled: true})

	tenant := o.prefix + "tenant"
	now := time.Now().UTC()
	o.exec("INSERT INTO tenants(id,name,status,created_at) VALUES(?,?,'active',?)", tenant, "Ops test", now)
	o.rows["tenants"] = append(o.rows["tenants"], tenant)
	request := func(name, provider, phase, usage string, customerHeld, costHeld bool, cost, costReserved int64, age time.Duration) {
		t.Helper()
		id := o.prefix + name
		o.exec(`INSERT INTO requests(id,tenant_id,project_id,access_key_id,credential_id,provider,model,status,phase,usage_json,price_snapshot,charge_micros,cost_micros,reserved_micros,cost_reserved_micros,customer_hold_active,cost_hold_active,created_at,updated_at)
VALUES(?,?,'prj','key',?,'openai',?,'completed',?,?,?,0,?,0,?,?,?,?,?)`, id, tenant, credA1, flash, phase, usage, `{"provider":"`+provider+`"}`, cost, costReserved, customerHeld, costHeld, now.Add(-age), now)
		o.rows["requests"] = append(o.rows["requests"], id)
	}
	// Running: only those past an hour count; DeepSeek allows up to 90 minutes.
	request("flight-old", "deepseek", "reserved", `{"known":false}`, true, true, 0, 300, 2*time.Hour)
	request("flight-usage", "deepseek", "pending_usage", `{"known":false}`, true, true, 0, 20, 3*time.Hour)
	request("flight-new", "deepseek", "reserved", `{"known":false}`, true, true, 0, 4000, 10*time.Minute)
	request("flight-openai", "openai", "reserved", `{"known":false}`, true, true, 0, 9000, 2*time.Hour)
	// Ended without usage, waiting for the sweep after 24 hours.
	request("bounding-new", "deepseek", "cost_bounding", `{"known":false}`, false, true, 0, 5000, 10*time.Minute)
	request("bounding-old", "deepseek", "cost_bounding", `{"known":false}`, false, true, 0, 1234, 2*time.Hour)
	request("bounding-due", "deepseek", "cost_bounding", `{"known":false}`, false, true, 0, 70, 24*time.Hour+5*time.Second)
	// Past the sweep that should have bounded them; a cost_pending row, which
	// only a rolled-back gateway leaves, first waits for the hourly pass that
	// moves it to cost_bounding.
	request("bounding-stuck", "deepseek", "cost_bounding", `{"known":false}`, false, true, 0, 800, 25*time.Hour)
	request("pending-stuck", "deepseek", "cost_pending", `{"known":false}`, false, true, 0, 66, 30*time.Hour)
	request("pending-rephasing", "deepseek", "cost_pending", `{"known":false}`, false, true, 0, 9, 24*time.Hour+30*time.Minute)
	request("pending-openai", "openai", "cost_pending", `{"known":false}`, false, true, 0, 7000, 2*time.Hour)
	request("pending-openai-old", "openai", "cost_pending", `{"known":false}`, false, true, 0, 7000, 30*time.Hour)
	request("bounded", "deepseek", "settled", `{"known":true,"cost_basis":"reservation_bound"}`, false, false, 500, 500, 24*time.Hour)
	request("review", "deepseek", "settled", `{"known":true,"cost_basis":"content_review_bound"}`, false, false, 7, 900, 48*time.Hour)
	request("bounded-old", "deepseek", "settled", `{"known":true,"cost_basis":"reservation_bound"}`, false, false, 999, 999, 20*24*time.Hour)
	request("overrun", "deepseek", "settled", `{"known":true,"overrun_micros":6000}`, false, false, 13344, 7344, 24*time.Hour)
	request("no-overrun", "deepseek", "settled", `{"known":true,"overrun_micros":0}`, false, false, 1, 1, time.Hour)
	request("overrun-old", "deepseek", "settled", `{"known":true,"overrun_micros":5}`, false, false, 1, 1, 15*24*time.Hour)

	after, err := o.s.DeepSeekStatus(o.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		before, after DeepSeekReportAmount
		want          DeepSeekReportAmount
	}{
		"in flight over an hour": {before.Costs.InFlightOver1h, after.Costs.InFlightOver1h, DeepSeekReportAmount{Count: 2, Micros: 320}},
		"awaiting the bound":     {before.Costs.AwaitingBound, after.Costs.AwaitingBound, DeepSeekReportAmount{Count: 3, Micros: 6304}},
		"stuck":                  {before.Costs.Stuck, after.Costs.Stuck, DeepSeekReportAmount{Count: 2, Micros: 866}},
	} {
		if got := (DeepSeekReportAmount{Count: c.after.Count - c.before.Count, Micros: c.after.Micros - c.before.Micros}); got != c.want {
			t.Errorf("%s grew by %+v, want %+v", name, got, c.want)
		}
	}
	costs, _ := json.Marshal(after.Costs)
	for _, field := range []string{`"in_flight_over_1h":{"count":`, `"awaiting_bound":{"count":`, `"stuck":{"count":`} {
		if !strings.Contains(string(costs), field) || strings.Contains(string(costs), "pending_over_1h") {
			t.Errorf("costs JSON %s", costs)
		}
	}
	if d := after.Costs.Bounded14d; d.Count-before.Costs.Bounded14d.Count != 2 || d.Micros-before.Costs.Bounded14d.Micros != 507 {
		t.Errorf("bounded %+v, before %+v", d, before.Costs.Bounded14d)
	}
	if after.Costs.Overruns14d-before.Costs.Overruns14d != 1 {
		t.Errorf("overruns %d, before %d", after.Costs.Overruns14d, before.Costs.Overruns14d)
	}
	for name, delta := range map[string][2]int{
		"legacy hosts":                    {after.Risks.LegacyHosts - before.Risks.LegacyHosts, 2},
		"anthropic hosts admitting every": {after.Risks.AnthropicHostsEmptyAllowlist - before.Risks.AnthropicHostsEmptyAllowlist, 2},
		"manual claude models":            {after.Risks.ManualClaudeModels - before.Risks.ManualClaudeModels, 1},
		"vendor-named DeepSeek models":    {after.Risks.VendorNamedIDs - before.Risks.VendorNamedIDs, 1},
		"seed collision":                  {after.Risks.SeedCollision - before.Risks.SeedCollision, 0},
	} {
		if delta[0] != delta[1] {
			t.Errorf("%s grew by %d, want %d", name, delta[0], delta[1])
		}
	}
	endpoints := map[string]DeepSeekReportEndpoint{}
	for _, e := range after.Endpoints {
		if strings.HasPrefix(e.ID, o.prefix) {
			endpoints[strings.TrimPrefix(e.ID, o.prefix)] = e
		}
	}
	want := map[string]DeepSeekReportEndpoint{
		"ds-a":       {ID: dsA, Provider: "deepseek", Enabled: true, Models: []string{}, Credentials: 2, EnabledCredentials: 1},
		"ds-b":       {ID: dsB, Provider: "deepseek", Models: []string{"deepseek-flash"}, Credentials: 1, EnabledCredentials: 1},
		"legacy-o":   {ID: legacyO, Provider: "openai", Enabled: true, Legacy: true, Models: []string{}, Credentials: 1, EnabledCredentials: 1},
		"legacy-a":   {ID: legacyA, Provider: "anthropic", Enabled: true, Legacy: true, BasePath: "/anthropic", Models: []string{}},
		"legacy-off": {ID: o.prefix + "legacy-off", Provider: "openai", Legacy: true, BasePath: "/v1", Models: []string{}},
	}
	if !reflect.DeepEqual(endpoints, want) {
		t.Errorf("endpoints %+v", endpoints)
	}
	models := map[string]DeepSeekReportModel{}
	for _, m := range after.Models {
		if strings.HasPrefix(m.ID, o.prefix) {
			models[m.ID] = m
		}
	}
	if !reflect.DeepEqual(models, map[string]DeepSeekReportModel{
		flash:      {ID: flash, Provider: "deepseek", UpstreamModel: "deepseek-flash", Enabled: true, Reference: "deepseek", OffPeak: true},
		namedID:    {ID: namedID, Provider: "deepseek", UpstreamModel: "deepseek-flash", Enabled: true},
		legacyChat: {ID: legacyChat, Provider: "openai", UpstreamModel: "deepseek-chat", Enabled: true},
	}) {
		t.Errorf("models %+v", models)
	}
	if after.CalendarThrough != "2027-12-31" || after.CheckedAt.IsZero() {
		t.Errorf("calendar through %q at %v", after.CalendarThrough, after.CheckedAt)
	}
	// The report carries no secret or sealed key.
	raw, _ := json.Marshal(after)
	if strings.Contains(string(raw), "not a sealed secret") || strings.Contains(string(raw), "sk-...0000") {
		t.Fatal("the report holds credential data")
	}
}

func TestMySQLDeepSeekKillSwitch(t *testing.T) {
	o := newOpsTest(t)
	o.keepForeignRows()
	dsA := o.endpoint("ds-a", map[string]any{"name": "DeepSeek A", "provider": "deepseek", "base_url": "https://api.deepseek.com", "auth_mode": "bearer", "enabled": true, "models": []string{},
		"x_future_field": map[string]any{"kept": []int{1, 2}}})
	dsB := o.endpoint("ds-b", map[string]any{"name": "DeepSeek B", "provider": "deepseek", "base_url": "https://api.deepseek.com", "auth_mode": "bearer", "enabled": false, "models": []string{}})
	legacyA := o.endpoint("legacy-a", map[string]any{"name": "Old DeepSeek Anthropic", "provider": "anthropic", "base_url": "https://api.deepseek.com/anthropic", "auth_mode": "bearer", "enabled": true, "models": []string{}})
	legacyO := o.endpoint("legacy-o", map[string]any{"name": "Old DeepSeek", "provider": "openai", "base_url": "https://api.deepseek.com", "auth_mode": "bearer", "enabled": true, "models": []string{}})
	openai := o.endpoint("openai", map[string]any{"name": "OpenAI", "provider": "openai", "base_url": "https://api.openai.com", "auth_mode": "bearer", "enabled": true, "models": []string{}})
	credA1 := o.credential("cred-a1", dsA, true)
	credA2 := o.credential("cred-a2", dsA, false)
	credB1 := o.credential("cred-b1", dsB, true)
	credL := o.credential("cred-l", legacyO, true)
	credO := o.credential("cred-o", openai, true)
	tables := map[string]string{dsA: "endpoints", dsB: "endpoints", legacyA: "endpoints", legacyO: "endpoints", openai: "endpoints",
		credA1: "credentials", credA2: "credentials", credB1: "credentials", credL: "credentials", credO: "credentials"}
	original := map[string]map[string]any{}
	for id, table := range tables {
		original[id] = o.config(table, id)
	}
	// wantEnabled checks every row: the listed ones have the given flag, the
	// others their original one, and no other field of any row changed.
	wantEnabled := func(step string, flags map[string]bool) {
		t.Helper()
		for id, table := range tables {
			got := o.config(table, id)
			want := maps.Clone(original[id])
			if enabled, ok := flags[id]; ok {
				want["enabled"] = enabled
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s is %v, want %v", step, strings.TrimPrefix(id, o.prefix), got, want)
			}
		}
	}
	change := func(id, kind, provider string, legacy bool) DeepSeekSwitchChange {
		return DeepSeekSwitchChange{ID: id, Kind: kind, Provider: provider, Legacy: legacy}
	}
	check := func(step string, got DeepSeekSwitch, err error, action, mode string, want ...DeepSeekSwitchChange) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if want == nil {
			want = []DeepSeekSwitchChange{}
		}
		if got.Version != 1 || got.Action != action || got.Mode != mode || !reflect.DeepEqual(o.own(got.Changed), want) {
			t.Fatalf("%s: %+v, want %s %s %+v", step, got, action, mode, want)
		}
	}

	// Default scope: DeepSeek endpoints and their credentials, never legacy hosts.
	result, err := o.s.DisableDeepSeekEndpoints(o.ctx, false, false)
	check("dry run", result, err, "disable", "dry_run", change(dsA, "endpoint", "deepseek", false), change(credA1, "credential", "deepseek", false), change(credB1, "credential", "deepseek", false))
	wantEnabled("dry run", nil)
	result, err = o.s.DisableDeepSeekEndpoints(o.ctx, false, true)
	check("dry run with legacy hosts", result, err, "disable", "dry_run", change(dsA, "endpoint", "deepseek", false), change(legacyA, "endpoint", "anthropic", true), change(legacyO, "endpoint", "openai", true),
		change(credA1, "credential", "deepseek", false), change(credB1, "credential", "deepseek", false), change(credL, "credential", "openai", true))
	wantEnabled("dry run with legacy hosts", nil)

	result, err = o.s.DisableDeepSeekEndpoints(o.ctx, true, false)
	check("disable", result, err, "disable", "apply", change(dsA, "endpoint", "deepseek", false), change(credA1, "credential", "deepseek", false), change(credB1, "credential", "deepseek", false))
	wantEnabled("disable", map[string]bool{dsA: false, credA1: false, credB1: false})
	if raw := o.config("endpoints", dsA); raw["enabled"] != false || raw["x_future_field"] == nil {
		t.Fatalf("disabled endpoint %v", raw)
	}
	result, err = o.s.DisableDeepSeekEndpoints(o.ctx, true, false)
	check("disable again", result, err, "disable", "apply")
	wantEnabled("disable again", map[string]bool{dsA: false, credA1: false, credB1: false})

	// Enable restores exactly the listed rows.
	result, err = o.s.EnableDeepSeekRoutes(o.ctx, []string{credB1}, false)
	check("enable dry run", result, err, "enable", "dry_run", change(credB1, "credential", "deepseek", false))
	wantEnabled("enable dry run", map[string]bool{dsA: false, credA1: false, credB1: false})
	result, err = o.s.EnableDeepSeekRoutes(o.ctx, []string{credA1, " " + dsA, dsA, ""}, true)
	check("enable", result, err, "enable", "apply", change(dsA, "endpoint", "deepseek", false), change(credA1, "credential", "deepseek", false))
	wantEnabled("enable", map[string]bool{credB1: false})
	result, err = o.s.EnableDeepSeekRoutes(o.ctx, []string{dsA}, true)
	check("enable an enabled endpoint", result, err, "enable", "apply")

	// Anything that is not a DeepSeek route fails the whole call.
	for _, ids := range [][]string{{openai}, {credO}, {credB1, credO}, {credB1, o.prefix + "missing"}, {}, {" "}} {
		if result, err := o.s.EnableDeepSeekRoutes(o.ctx, ids, true); err == nil {
			t.Fatalf("enabled %v: %+v", ids, result)
		}
	}
	wantEnabled("refused enables", map[string]bool{credB1: false})

	// Legacy hosts only when asked for, and enable restores them although the
	// admin API refuses to save such a host enabled.
	result, err = o.s.DisableDeepSeekEndpoints(o.ctx, true, true)
	check("disable with legacy hosts", result, err, "disable", "apply", change(dsA, "endpoint", "deepseek", false), change(legacyA, "endpoint", "anthropic", true), change(legacyO, "endpoint", "openai", true),
		change(credA1, "credential", "deepseek", false), change(credL, "credential", "openai", true))
	wantEnabled("disable with legacy hosts", map[string]bool{dsA: false, legacyA: false, legacyO: false, credA1: false, credB1: false, credL: false})
	result, err = o.s.EnableDeepSeekRoutes(o.ctx, []string{legacyO, credL, legacyA, dsA, credA1, credB1}, true)
	check("enable everything", result, err, "enable", "apply", change(dsA, "endpoint", "deepseek", false), change(legacyA, "endpoint", "anthropic", true), change(legacyO, "endpoint", "openai", true),
		change(credA1, "credential", "deepseek", false), change(credB1, "credential", "deepseek", false), change(credL, "credential", "openai", true))
	wantEnabled("enable everything", nil)

	// The flag is a JSON boolean the gateway's own reads decode.
	endpoints, err := opsReadEndpoints(o.ctx, o.s.DB, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range endpoints {
		if e.ID == dsA && (!e.Enabled || !e.IsDeepSeekRoute()) {
			t.Fatalf("restored endpoint %+v", e)
		}
	}
}
