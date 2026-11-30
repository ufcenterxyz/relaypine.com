package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/pricing"
)

// The gateway runs the off-peak check on its store.
var _ pricing.DeepSeekOffPeakStore = (*Store)(nil)

// deepSeekStore is the integration fixture plus a DeepSeek endpoint of its
// own, a key on it, and two DeepSeek models: flash, priced by DeepSeek's
// reference with an off-peak price, and pro, priced manually.
type deepSeekStore struct {
	*fixture
	prefix     string
	endpoint   domain.Endpoint
	cred       domain.Credential
	flash, pro domain.Model
	endpoints  []string
	creds      []string
	models     []string
}

// deepSeekFlashModel is deepseek-flash at DeepSeek's reference prices of
// 2026-11-30: peak standard rates and half of them off-peak.
func deepSeekFlashModel(id string) domain.Model {
	return domain.Model{ID: id, Name: "DeepSeek Flash", Provider: "deepseek", UpstreamModel: "deepseek-flash", Enabled: true, BillingMode: domain.BillingMetered,
		InputRate: 300000, OutputRate: 1200000, CachedRate: 6000, CacheWriteRate: 300000, CostInputRate: 300000, CostOutputRate: 1200000, CostCachedRate: 6000, CostCacheWriteRate: 300000,
		MaxOutputTokens: 65536, ContextWindow: 1048576, OutputLimit: 393216, InputModalities: []string{"text", "image"},
		OffPeak: &domain.OffPeakPrice{Schedule: domain.OffPeakScheduleDeepSeek, InputRate: 150000, OutputRate: 600000, CachedRate: 3000, CacheWriteRate: 150000,
			CostInputRate: 150000, CostOutputRate: 600000, CostCachedRate: 3000, CostCacheWriteRate: 150000},
		PricingReference: &domain.PriceReference{Provider: "deepseek", Model: "deepseek-flash", SourceURL: "https://api-docs.deepseek.com/quick_start/pricing", SourceName: "DeepSeek official reference",
			CheckedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), Scope: "standard_text", MaxInputTokens: 1048576, AllPromptLengths: true}}
}

func newDeepSeekStore(t *testing.T) *deepSeekStore {
	t.Helper()
	f := integrationFixture(t)
	d := &deepSeekStore{fixture: f, prefix: "dsst" + newID("")[:12]}
	// Registered after the fixture's, so it runs first: requests on these
	// keys go before the keys, the keys before their endpoints.
	t.Cleanup(func() {
		clean := context.Background()
		for _, id := range d.creds {
			for _, q := range []string{"DELETE a FROM attempts a JOIN requests r ON r.id=a.request_id WHERE r.credential_id=?", "DELETE FROM requests WHERE credential_id=?", "DELETE FROM credentials WHERE id=?"} {
				if _, err := f.s.DB.ExecContext(clean, q, id); err != nil {
					t.Logf("cleanup: %v", err)
				}
			}
		}
		for _, id := range d.endpoints {
			f.s.DB.ExecContext(clean, "DELETE FROM endpoints WHERE id=?", id)
		}
		for _, id := range d.models {
			f.s.DB.ExecContext(clean, "DELETE FROM models WHERE id=?", id)
		}
	})
	var err error
	if d.endpoint, err = f.s.SaveEndpoint(f.ctx, domain.Endpoint{ID: d.prefix + "-ep", Name: "DeepSeek test", Provider: "deepseek", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	d.endpoints = append(d.endpoints, d.endpoint.ID)
	d.cred = d.credential(t, d.endpoint.ID, "key")
	d.flash = deepSeekFlashModel(d.prefix + "-flash")
	if _, err = f.s.CreateModels(f.ctx, []domain.Model{d.flash}); err != nil {
		t.Fatal(err)
	}
	d.models = append(d.models, d.flash.ID)
	d.flash.Version = 1
	pro := domain.Model{ID: d.prefix + "-pro", Name: "DeepSeek Pro", Provider: "deepseek", UpstreamModel: "deepseek-v4-pro", Enabled: true,
		InputRate: 2000000, OutputRate: 6000000, CachedRate: 60000, CacheWriteRate: 2000000, CostInputRate: 1320000, CostOutputRate: 3960000, CostCachedRate: 44000, CostCacheWriteRate: 1320000, MaxOutputTokens: 65536}
	if d.pro, err = f.s.SaveModel(f.ctx, pro); err != nil {
		t.Fatal(err)
	}
	d.models = append(d.models, d.pro.ID)
	if err = f.s.Credit(f.ctx, f.user.TenantID, 100000000, "deepseek-test-credit-"+d.prefix, "DeepSeek integration test"); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *deepSeekStore) credential(t *testing.T, endpointID, name string) domain.Credential {
	t.Helper()
	c, err := d.s.SaveCredential(d.ctx, domain.Credential{ID: d.prefix + "-" + name, Name: "DeepSeek " + name, EndpointID: endpointID, Secret: "sk-deepseek-store-" + name, Enabled: true, RPM: 100, TPM: 100000, MaxConcurrency: 10})
	if err != nil {
		t.Fatal(err)
	}
	d.creds = append(d.creds, c.ID)
	return c
}

// legacyCredential is a key on an enabled legacy endpoint at DeepSeek's host,
// saved before DeepSeek's preset existed: SaveEndpoint refuses one now.
func (d *deepSeekStore) legacyCredential(t *testing.T, name, provider, base string) domain.Credential {
	t.Helper()
	id := d.prefix + "-" + name
	raw, _ := json.Marshal(domain.Endpoint{ID: id, Name: "Legacy DeepSeek", Provider: provider, BaseURL: base, AuthMode: "bearer", Enabled: true, Models: []string{}})
	if _, err := d.s.DB.ExecContext(d.ctx, "INSERT INTO endpoints(id,config) VALUES(?,?)", id, raw); err != nil {
		t.Fatal(err)
	}
	d.endpoints = append(d.endpoints, id)
	return d.credential(t, id, name)
}

func (d *deepSeekStore) reservation(m domain.Model, credential, protocol string, amount, cost int64) domain.Reservation {
	return domain.Reservation{Request: domain.Request{ID: newID("req_"), TenantID: d.user.TenantID, ProjectID: d.key.ProjectID, AccessKeyID: d.key.ID, CredentialID: credential, Provider: protocol, Model: m.ID, ReservedMicros: amount}, CredentialID: credential, Model: m, CostReserve: cost}
}

func (d *deepSeekStore) reserve(t *testing.T, m domain.Model, amount, cost int64) string {
	t.Helper()
	r := d.reservation(m, d.cred.ID, "openai", amount, cost)
	if err := d.s.Reserve(d.ctx, r); err != nil {
		t.Fatal(err)
	}
	return r.Request.ID
}

type deepSeekRow struct {
	status, phase, errorCode string
	charge, cost             int64
	customerHeld, costHeld   bool
	usage                    domain.Usage
	usageRaw                 string
}

func (d *deepSeekStore) row(t *testing.T, id string) deepSeekRow {
	t.Helper()
	var r deepSeekRow
	if err := d.s.DB.QueryRowContext(d.ctx, "SELECT status,phase,error_code,charge_micros,cost_micros,customer_hold_active,cost_hold_active,CAST(usage_json AS CHAR) FROM requests WHERE id=?", id).Scan(&r.status, &r.phase, &r.errorCode, &r.charge, &r.cost, &r.customerHeld, &r.costHeld, &r.usageRaw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(r.usageRaw), &r.usage); err != nil {
		t.Fatal(err)
	}
	return r
}

func (d *deepSeekStore) ledger(t *testing.T, id string) (string, int64) {
	t.Helper()
	var reason string
	var amount int64
	if err := d.s.DB.QueryRowContext(d.ctx, "SELECT reason,amount_micros FROM ledger_entries WHERE tenant_id=? AND reference=?", d.user.TenantID, "request:"+id).Scan(&reason, &amount); err != nil {
		t.Fatalf("ledger of %s: %v", id, err)
	}
	return reason, amount
}

func (d *deepSeekStore) attempts(t *testing.T, id string) []string {
	t.Helper()
	rows, err := d.s.DB.QueryContext(d.ctx, "SELECT CONCAT(status,':',cost_micros) FROM attempts WHERE request_id=? ORDER BY id", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err = rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// age moves a request's start and last update into the past.
func (d *deepSeekStore) age(t *testing.T, id string, created, updated time.Time) {
	t.Helper()
	if _, err := d.s.DB.ExecContext(d.ctx, "UPDATE requests SET created_at=?,updated_at=? WHERE id=?", created.UTC(), updated.UTC(), id); err != nil {
		t.Fatal(err)
	}
}

// keepOffPeakState restores the off-peak check's verdict after the test.
func (d *deepSeekStore) keepOffPeakState(t *testing.T) {
	t.Helper()
	var saved []byte
	err := d.s.DB.QueryRowContext(d.ctx, "SELECT config FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID).Scan(&saved)
	existed := err == nil
	t.Cleanup(func() {
		if existed {
			d.s.DB.ExecContext(context.Background(), "UPDATE settings SET config=? WHERE id=?", saved, domain.DeepSeekOffPeakSettingID)
		} else {
			d.s.DB.ExecContext(context.Background(), "DELETE FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID)
		}
	})
}

// The DeepSeek endpoint is seeded once and never overwritten; saving a
// DeepSeek endpoint forces DeepSeek's preset; an enabled OpenAI- or
// Anthropic-provider endpoint at DeepSeek's host is refused; and a saved
// endpoint keeps its provider.
func TestMySQLDeepSeekEndpointRules(t *testing.T) {
	d := newDeepSeekStore(t)
	var raw []byte
	if err := d.s.DB.QueryRowContext(d.ctx, "SELECT config FROM endpoints WHERE id=?", domain.DeepSeekEndpointID).Scan(&raw); err != nil {
		t.Fatalf("DeepSeek endpoint not seeded: %v", err)
	}
	var seeded domain.Endpoint
	if err := json.Unmarshal(raw, &seeded); err != nil || seeded.Provider != "deepseek" || seeded.BaseURL != "https://api.deepseek.com" || seeded.AuthMode != "bearer" || seeded.Models == nil {
		t.Fatalf("seed %s %v", raw, err)
	}
	// An operator's edit survives a restart, which seeds again.
	original := slices.Clone(raw)
	t.Cleanup(func() {
		d.s.DB.ExecContext(context.Background(), "UPDATE endpoints SET config=? WHERE id=?", original, domain.DeepSeekEndpointID)
	})
	renamed := seeded
	renamed.Name = "DeepSeek main account"
	if _, err := d.s.SaveEndpoint(d.ctx, renamed); err != nil {
		t.Fatal(err)
	}
	master := os.Getenv("MASTER_KEY")
	if master == "" {
		master = base64.StdEncoding.EncodeToString(make([]byte, 32))
	}
	again, err := Open(d.ctx, os.Getenv("MYSQL_TEST_DSN"), master, Config{SuperAdminEmail: "administrator@store.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	if err = d.s.DB.QueryRowContext(d.ctx, "SELECT config FROM endpoints WHERE id=?", domain.DeepSeekEndpointID).Scan(&raw); err != nil || !strings.Contains(string(raw), "DeepSeek main account") {
		t.Fatalf("a restart overwrote the operator's edit: %s %v", raw, err)
	}

	// The preset's address and authentication are fixed; official is never stored.
	preset, err := d.s.SaveEndpoint(d.ctx, domain.Endpoint{ID: d.prefix + "-ep2", Name: "Second DeepSeek account", Provider: "deepseek", BaseURL: "https://evil.example.test/v1", AuthMode: "x-api-key", Official: "openai", Enabled: true})
	d.endpoints = append(d.endpoints, d.prefix+"-ep2")
	if err != nil || preset.BaseURL != "https://api.deepseek.com" || preset.AuthMode != "bearer" || preset.Official != "" {
		t.Fatalf("preset %+v %v", preset, err)
	}
	if err = d.s.DB.QueryRowContext(d.ctx, "SELECT config FROM endpoints WHERE id=?", preset.ID).Scan(&raw); err != nil || strings.Contains(string(raw), "official") || strings.Contains(string(raw), "evil") {
		t.Fatalf("stored preset %s %v", raw, err)
	}

	// Legacy hosts at DeepSeek's address are refused enabled, in any spelling.
	for i, e := range []domain.Endpoint{
		{Provider: "openai", BaseURL: "https://api.deepseek.com"},
		{Provider: "openai", BaseURL: "https://API.DeepSeek.com.:443/v1"},
		{Provider: "anthropic", BaseURL: "https://api.deepseek.com/anthropic"},
	} {
		e.ID, e.Name, e.Enabled = fmt.Sprintf("%s-legacy%d", d.prefix, i), "Legacy DeepSeek", true
		d.endpoints = append(d.endpoints, e.ID)
		if _, err := d.s.SaveEndpoint(d.ctx, e); !errors.Is(err, ErrDeepSeekPreset) {
			t.Fatalf("enabled legacy host %s: %v", e.BaseURL, err)
		}
		e.Enabled = false
		if _, err := d.s.SaveEndpoint(d.ctx, e); err != nil {
			t.Fatalf("disabled legacy host %s: %v", e.BaseURL, err)
		}
	}
	// A compatible host elsewhere is unchanged.
	compatible, err := d.s.SaveEndpoint(d.ctx, domain.Endpoint{ID: d.prefix + "-compat", Name: "Compatible", Provider: "openai", BaseURL: "https://api.deepseek.com.example.test/v1", Enabled: true})
	d.endpoints = append(d.endpoints, d.prefix+"-compat")
	if err != nil {
		t.Fatal(err)
	}

	// Providers never change, and deepseek-official belongs to DeepSeek.
	for _, e := range []domain.Endpoint{
		{ID: compatible.ID, Name: "Compatible", Provider: "anthropic", BaseURL: "https://api.deepseek.com.example.test", Enabled: true},
		{ID: d.endpoint.ID, Name: "DeepSeek test", Provider: "openai", BaseURL: "https://api.openai.com", Enabled: true},
		{ID: "openai-official", Name: "OpenAI official", Provider: "deepseek", Enabled: true},
		{ID: domain.DeepSeekEndpointID, Name: "Hijack", Provider: "openai", BaseURL: "https://api.openai.com", Enabled: true},
	} {
		if _, err := d.s.SaveEndpoint(d.ctx, e); !errors.Is(err, ErrEndpointProviderLocked) {
			t.Fatalf("provider change of %s: %v", e.ID, err)
		}
	}

	// Reads compute the official vendor.
	endpoints, err := d.s.ListEndpoints(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	official := map[string]string{}
	for _, e := range endpoints {
		official[e.ID] = e.Official
	}
	for id, want := range map[string]string{"openai-official": "openai", "anthropic-official": "anthropic", d.endpoint.ID: "deepseek", domain.DeepSeekEndpointID: "deepseek", compatible.ID: "", d.prefix + "-legacy0": ""} {
		if official[id] != want {
			t.Fatalf("official of %s is %q", id, official[id])
		}
	}
}

// Moving a saved key to another endpoint needs the key again.
func TestMySQLStoredKeyStaysWithItsEndpoint(t *testing.T) {
	d := newDeepSeekStore(t)
	moved := d.cred
	moved.EndpointID, moved.Secret = "openai-official", ""
	if _, err := d.s.SaveCredential(d.ctx, moved); !errors.Is(err, ErrStoredKeyEndpointMismatch) {
		t.Fatalf("moved a stored key: %v", err)
	}
	moved.Secret = "sk-new-openai-key"
	if _, err := d.s.SaveCredential(d.ctx, moved); err != nil {
		t.Fatalf("a key entered again could not move: %v", err)
	}
	// An edit on the same endpoint keeps the stored key.
	same := d.credential(t, d.endpoint.ID, "same")
	same.Secret, same.Name = "", "Renamed"
	if _, err := d.s.SaveCredential(d.ctx, same); err != nil {
		t.Fatal(err)
	}
	// A DeepSeek key may have no quota group, and never a workspace.
	same.QuotaGroup, same.WorkspaceID = "", "wrkspc_Test"
	if _, err := d.s.SaveCredential(d.ctx, same); !errors.Is(err, ErrWorkspaceProviderMismatch) {
		t.Fatalf("workspace on a DeepSeek key: %v", err)
	}
}

// DeepSeek models: deepseek-* upstream IDs only, no other vendor's name, no
// long context price, DeepSeek's limits and output cap, and an off-peak price
// only with DeepSeek's reference. Other models have none of these fields.
func TestMySQLDeepSeekModelRules(t *testing.T) {
	d := newDeepSeekStore(t)
	base := domain.Model{ID: d.prefix + "-m", Name: "DeepSeek model", Provider: "deepseek", UpstreamModel: "deepseek-flash", MaxOutputTokens: 393216}
	d.models = append(d.models, base.ID)
	if _, err := d.s.SaveModel(d.ctx, base); err != nil {
		t.Fatalf("valid DeepSeek model: %v", err)
	}
	raised := base
	raised.OutputLimit, raised.MaxOutputTokens, raised.ContextWindow, raised.InputModalities, raised.DefaultThinking = 500000, 500000, 2000000, []string{"text", "image"}, "disabled"
	if _, err := d.s.SaveModel(d.ctx, raised); err != nil {
		t.Fatalf("raised limits: %v", err)
	}
	for name, change := range map[string]func(*domain.Model){
		"claude upstream":   func(m *domain.Model) { m.UpstreamModel = "claude-sonnet-4-5" },
		"bare upstream":     func(m *domain.Model) { m.UpstreamModel = "flash" },
		"cap above limit":   func(m *domain.Model) { m.MaxOutputTokens = 393217 },
		"negative limit":    func(m *domain.Model) { m.OutputLimit = -1 },
		"huge limit":        func(m *domain.Model) { m.OutputLimit = 1000001 },
		"huge window":       func(m *domain.Model) { m.ContextWindow = 100000001 },
		"unknown modality":  func(m *domain.Model) { m.InputModalities = []string{"text", "audio"} },
		"repeated modality": func(m *domain.Model) { m.InputModalities = []string{"text", "text"} },
		"enabled thinking":  func(m *domain.Model) { m.DefaultThinking = "enabled" },
		"long context":      func(m *domain.Model) { m.LongContext = &domain.LongContext{AboveInputTokens: 1000} },
		"openai with limits": func(m *domain.Model) {
			m.Provider, m.UpstreamModel, m.MaxOutputTokens, m.OutputLimit = "openai", "gpt-5", 1000, 1000
		},
		"openai with thinking": func(m *domain.Model) {
			m.Provider, m.UpstreamModel, m.MaxOutputTokens, m.DefaultThinking = "openai", "gpt-5", 1000, "disabled"
		},
		"anthropic modalities": func(m *domain.Model) {
			m.Provider, m.UpstreamModel, m.MaxOutputTokens, m.InputModalities = "anthropic", "claude", 1000, []string{"text"}
		},
	} {
		m := base
		change(&m)
		if _, err := d.s.SaveModel(d.ctx, m); err == nil {
			t.Fatalf("%s: saved", name)
		}
	}
	for _, named := range []domain.Model{{ID: "claude-cheap-" + d.prefix}, {Name: "GPT-5 compatible"}, {Name: " o3 mini"}, {ID: "Codex-" + d.prefix}} {
		m := base
		if named.ID != "" {
			m.ID = named.ID
			d.models = append(d.models, m.ID)
		} else {
			m.Name = named.Name
		}
		if _, err := d.s.SaveModel(d.ctx, m); !errors.Is(err, ErrModelVendorName) {
			t.Fatalf("vendor-named %+v: %v", named, err)
		}
	}
	// An off-peak price needs DeepSeek's reference.
	unreferenced := deepSeekFlashModel(d.prefix + "-unref")
	unreferenced.PricingReference = nil
	if _, err := d.s.CreateModels(d.ctx, []domain.Model{unreferenced}); err == nil {
		d.models = append(d.models, unreferenced.ID)
		t.Fatal("an off-peak price without a reference was imported")
	}
	// Reads compute the protocols; they are never stored.
	models, err := d.s.ListModels(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range models {
		switch m.ID {
		case d.flash.ID:
			if !slices.Equal(m.Protocols, []string{"openai", "anthropic"}) || m.OffPeak == nil || m.ContextWindow != 1048576 {
				t.Fatalf("flash read %+v", m)
			}
		case d.model.ID:
			if !slices.Equal(m.Protocols, []string{"openai"}) {
				t.Fatalf("OpenAI model protocols %v", m.Protocols)
			}
		}
	}
	var raw string
	if err = d.s.DB.QueryRowContext(d.ctx, "SELECT CAST(config AS CHAR) FROM models WHERE id=?", d.flash.ID).Scan(&raw); err != nil || strings.Contains(raw, "protocols") {
		t.Fatalf("stored model %s %v", raw, err)
	}
}

// A save that keeps a referenced model's rates, provider and upstream keeps
// its reference and off-peak price; a client's off-peak price is never
// taken; a rate edit or manual pricing drops both. Price updates carry
// DeepSeek's limits beside its price.
func TestMySQLDeepSeekReferenceAndOffPeakSurviveOnlyUnchangedSaves(t *testing.T) {
	d := newDeepSeekStore(t)
	renamed := d.flash
	renamed.Name, renamed.MaxOutputTokens, renamed.Enabled = "Flash renamed", 8192, false
	forged := *renamed.OffPeak
	forged.InputRate, forged.CostInputRate = 1, 1
	renamed.OffPeak = &forged
	saved, err := d.s.SaveModel(d.ctx, renamed)
	if err != nil || saved.PricingReference == nil || saved.OffPeak == nil || *saved.OffPeak != *d.flash.OffPeak {
		t.Fatalf("unchanged save %+v %v", saved.OffPeak, err)
	}
	edited := saved
	edited.InputRate = 310000
	if saved, err = d.s.SaveModel(d.ctx, edited); err != nil || saved.PricingReference != nil || saved.OffPeak != nil {
		t.Fatalf("rate edit kept the reference: %+v %v", saved, err)
	}
	// A manual model's client off-peak price is dropped too.
	manual := d.pro
	manual.OffPeak = d.flash.OffPeak
	if saved, err = d.s.SaveModel(d.ctx, manual); err != nil || saved.OffPeak != nil {
		t.Fatalf("manual model took an off-peak price: %+v %v", saved.OffPeak, err)
	}
	referenced := d.flash
	referenced.ID = d.pro.ID
	referenced.UpstreamModel, referenced.Name = "deepseek-v4-pro", "DeepSeek Pro"
	referenced.PricingReference.Model = "deepseek-v4-pro"
	referenced.ContextWindow, referenced.OutputLimit, referenced.InputModalities = 1048576, 393216, []string{"text"}
	if _, err = d.s.UpdateModelPrices(d.ctx, []ModelPriceUpdate{{Model: referenced, ExpectedVersion: saved.Version}}); err != nil {
		t.Fatal(err)
	}
	models, err := d.s.ListModels(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range models {
		if m.ID == d.pro.ID && (m.OffPeak == nil || m.ContextWindow != 1048576 || m.OutputLimit != 393216 || !slices.Equal(m.InputModalities, []string{"text"}) || m.Name != "DeepSeek Pro" || m.MaxOutputTokens != 65536 || m.PricingReference == nil) {
			t.Fatalf("updated prices %+v", m)
		}
	}
	// SaveManualModel drops reference and off-peak price at once.
	var current domain.Model
	for _, m := range models {
		if m.ID == d.pro.ID {
			current = m
		}
	}
	if saved, err = d.s.SaveManualModel(d.ctx, current); err != nil || saved.PricingReference != nil || saved.OffPeak != nil {
		t.Fatalf("manual pricing %+v %v", saved, err)
	}
}

// The store refuses, beside the relay, to book a request on a route its
// model must not take, and a reservation with an invalid off-peak price.
func TestMySQLDeepSeekReservationsFollowRoutes(t *testing.T) {
	d := newDeepSeekStore(t)
	refused := func(name string, r domain.Reservation) {
		t.Helper()
		if err := d.s.Reserve(d.ctx, r); err == nil {
			t.Fatalf("%s: reserved", name)
		}
		var n int
		if d.s.DB.QueryRowContext(d.ctx, "SELECT COUNT(*) FROM requests WHERE id=?", r.Request.ID).Scan(&n); n != 0 {
			t.Fatalf("%s: left a request", name)
		}
	}
	refused("DeepSeek model on OpenAI's endpoint", onCredential(d.reservation(d.flash, d.cred.ID, "openai", 10, 5), d.fixture.cred.ID))
	referencedGPT := d.model
	referencedGPT.PricingReference = &domain.PriceReference{Provider: "openai", Model: "gpt-5"}
	refused("GPT reference on DeepSeek's endpoint", d.reservation(referencedGPT, d.cred.ID, "openai", 10, 5))
	refused("manual OpenAI model on DeepSeek's endpoint", d.reservation(d.model, d.cred.ID, "openai", 10, 5))
	refused("DeepSeek model for an unknown protocol", d.reservation(d.flash, d.cred.ID, "gemini", 10, 5))
	bad := d.flash
	offPeak := *bad.OffPeak
	offPeak.InputRate = bad.InputRate + 1
	bad.OffPeak = &offPeak
	refused("off-peak above peak", d.reservation(bad, d.cred.ID, "openai", 10, 5))
	// A legacy endpoint at DeepSeek's host, enabled before this release,
	// carries deepseek-* upstream IDs only.
	legacyCred := d.legacyCredential(t, "legacy", "anthropic", "https://api.deepseek.com/anthropic")
	claude, err := d.s.SaveModel(d.ctx, domain.Model{ID: d.prefix + "-claude", Name: "Claude manual", Provider: "anthropic", UpstreamModel: "claude-sonnet-4-5", Enabled: true, InputRate: 1, OutputRate: 1, CostInputRate: 1, CostOutputRate: 1, MaxOutputTokens: 100})
	d.models = append(d.models, d.prefix+"-claude")
	if err != nil {
		t.Fatal(err)
	}
	refused("Claude model on a legacy DeepSeek host", d.reservation(claude, legacyCred.ID, "anthropic", 10, 5))
	aliased := claude
	aliased.ID, aliased.UpstreamModel = d.prefix+"-alias", "deepseek-flash"
	if _, err = d.s.SaveModel(d.ctx, aliased); err != nil {
		t.Fatal(err)
	}
	d.models = append(d.models, aliased.ID)
	if err = d.s.Reserve(d.ctx, d.reservation(aliased, legacyCred.ID, "anthropic", 10, 5)); err != nil {
		t.Fatalf("deepseek-* model on a legacy host: %v", err)
	}
	// Backups never carry DeepSeek models.
	backup := backupFixture(t, d.fixture, "zenmux")
	refused("DeepSeek model on a backup", d.reservation(d.flash, backup.ID, "openai", 10, 5))
	if err = d.s.Reserve(d.ctx, d.reservation(d.model, backup.ID, "openai", 10, 5)); err != nil {
		t.Fatalf("OpenAI model on a backup: %v", err)
	}
	// A DeepSeek request is served under one ID on both protocols, and its
	// price snapshot holds no computed field.
	for _, protocol := range []string{"openai", "anthropic"} {
		r := d.reservation(d.flash, d.cred.ID, protocol, 10, 5)
		r.Model.Protocols = []string{"openai", "anthropic"}
		if err = d.s.Reserve(d.ctx, r); err != nil {
			t.Fatalf("%s: %v", protocol, err)
		}
		var snapshot string
		if err = d.s.DB.QueryRowContext(d.ctx, "SELECT CAST(price_snapshot AS CHAR) FROM requests WHERE id=?", r.Request.ID).Scan(&snapshot); err != nil || strings.Contains(snapshot, "protocols") || !strings.Contains(snapshot, `"off_peak"`) {
			t.Fatalf("snapshot %s %v", snapshot, err)
		}
	}
	// A reroute follows the same routes.
	id := d.reserve(t, d.flash, 10, 5)
	if err = d.s.Reroute(d.ctx, id, domain.Reroute{FromCredentialID: d.cred.ID, ToCredentialID: d.fixture.cred.ID, CostReserve: 5}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("rerouted a DeepSeek request to OpenAI: %v", err)
	}
	second := d.credential(t, d.endpoint.ID, "second")
	if err = d.s.Reroute(d.ctx, id, domain.Reroute{FromCredentialID: d.cred.ID, ToCredentialID: second.ID, CostReserve: 5, ErrorCode: "upstream_429"}); err != nil {
		t.Fatalf("reroute between DeepSeek keys: %v", err)
	}
}

func onCredential(r domain.Reservation, id string) domain.Reservation {
	r.CredentialID, r.Request.CredentialID = id, id
	return r
}

// Settlement of DeepSeek requests: the price period's ledger reason, the
// overrun computed by the store, the content review's bounded charge and
// cost, and the immediate release of a reservation whose usage will never
// be known, with its cost left to the sweep.
func TestMySQLDeepSeekSettlement(t *testing.T) {
	d := newDeepSeekStore(t)
	spent0, held0 := held(t, d.fixture, d.cred.ID)
	// E1 off-peak: 160 miss + 3,456 hit + 1 output, 35 micro-USD.
	offPeak := d.reserve(t, d.flash, 1000, 500)
	usage := domain.Usage{InputTokens: 160, CachedTokens: 3456, OutputTokens: 1, ReasoningTokens: 1, PricePeriod: domain.PricePeriodOffPeak, OverrunMicros: 999, Known: true}
	if err := d.s.Settle(d.ctx, offPeak, domain.Settlement{Status: "completed", Usage: usage, ChargeMicros: 35, CostMicros: 35}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, offPeak); r.status != "completed" || r.phase != "settled" || r.charge != 35 || r.cost != 35 || r.usage.OverrunMicros != 0 || r.usage.PricePeriod != "off_peak" || r.usage.ReasoningTokens != 1 || strings.Contains(r.usageRaw, "overrun") {
		t.Fatalf("off-peak settlement %+v", r)
	}
	if reason, amount := d.ledger(t, offPeak); reason != "API usage settlement at DeepSeek off-peak rates" || amount != -35 {
		t.Fatalf("ledger %q %d", reason, amount)
	}
	// E12 overrun at peak: priced 13,344 over a 7,344 hold.
	overrun := d.reserve(t, d.flash, 7344, 7344)
	usage = domain.Usage{InputTokens: 28096, OutputTokens: 4096, PricePeriod: domain.PricePeriodPeak, Known: true}
	if err := d.s.Settle(d.ctx, overrun, domain.Settlement{Status: "completed", Usage: usage, ChargeMicros: 13344, CostMicros: 13344}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, overrun); r.charge != 7344 || r.cost != 13344 || r.usage.OverrunMicros != 6000 {
		t.Fatalf("overrun settlement %+v", r)
	}
	if reason, amount := d.ledger(t, overrun); reason != "API usage settlement at DeepSeek peak rates" || amount != -7344 {
		t.Fatalf("ledger %q %d", reason, amount)
	}
	// E11 content review: the input bound at the cache-hit price, charged
	// and recorded as an upper bound although the request failed.
	review := d.reserve(t, d.flash, 5000, 4000)
	usage = domain.Usage{PricePeriod: domain.PricePeriodOffPeak, CostBasis: domain.CostBasisContentReview, Known: true}
	if err := d.s.Settle(d.ctx, review, domain.Settlement{Status: "failed", ErrorCode: "upstream_400", Usage: usage, ChargeMicros: 2291, CostMicros: 2291}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, review); r.status != "failed" || r.phase != "settled" || r.charge != 2291 || r.cost != 2291 || r.usage.CostBasis != domain.CostBasisContentReview || r.customerHeld || r.costHeld {
		t.Fatalf("content review settlement %+v", r)
	}
	if reason, amount := d.ledger(t, review); reason != "DeepSeek content review refused the input; DeepSeek bills refused input at the cache-hit price." || amount != -2291 {
		t.Fatalf("ledger %q %d", reason, amount)
	}
	if got := requestFromSnapshot(t, d.fixture, review); got.CostStatus != "bounded" {
		t.Fatalf("content review cost status %q", got.CostStatus)
	}
	capped := d.reserve(t, d.flash, 100, 4000)
	if err := d.s.Settle(d.ctx, capped, domain.Settlement{Status: "failed", ErrorCode: "upstream_400", Usage: usage, ChargeMicros: 2291, CostMicros: 2291}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, capped); r.charge != 100 || r.cost != 2291 {
		t.Fatalf("content review charge above the reservation %+v", r)
	}
	// Unknown usage: the customer is released now, the cost stays held.
	before := d.wallet(t)
	canceled := d.reserve(t, d.flash, 3000, 2000)
	if err := d.s.Settle(d.ctx, canceled, domain.Settlement{Status: "canceled", ErrorCode: "client_disconnected", Usage: domain.Usage{PricePeriod: domain.PricePeriodPeak}}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, canceled); r.status != "canceled" || r.phase != "cost_bounding" || r.charge != 0 || r.customerHeld || !r.costHeld || r.errorCode != "client_disconnected" {
		t.Fatalf("unknown usage settlement %+v", r)
	}
	if w := d.wallet(t); w.BalanceMicros != before.BalanceMicros || w.HeldMicros != before.HeldMicros {
		t.Fatalf("wallet %+v, before %+v", w, before)
	}
	if reason, amount := d.ledger(t, canceled); reason != "No verifiable DeepSeek usage; no customer charge" || amount != 0 {
		t.Fatalf("ledger %q %d", reason, amount)
	}
	if got := requestFromSnapshot(t, d.fixture, canceled); got.CostStatus != "pending" {
		t.Fatalf("cost status %q", got.CostStatus)
	}
	invalidUsage := d.reserve(t, d.flash, 3000, 2000)
	if err := d.s.Settle(d.ctx, invalidUsage, domain.Settlement{Status: "completed", ErrorCode: "invalid_usage"}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, invalidUsage); r.status != "usage_unavailable" || r.phase != "cost_bounding" || r.customerHeld {
		t.Fatalf("completed without usage %+v", r)
	}
	// A second unknown settlement keeps the phase; late usage settles the cost.
	if err := d.s.Settle(d.ctx, canceled, domain.Settlement{Status: "canceled"}); err != nil || d.row(t, canceled).phase != "cost_bounding" {
		t.Fatalf("repeated unknown settlement: %v", err)
	}
	if err := d.s.Settle(d.ctx, invalidUsage, domain.Settlement{Status: "completed", Usage: domain.Usage{InputTokens: 10, OutputTokens: 10, Known: true}, ChargeMicros: 50, CostMicros: 15}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, invalidUsage); r.phase != "settled" || r.cost != 15 || r.charge != 0 {
		t.Fatalf("late usage %+v", r)
	}
	// count_tokens holds nothing and settles known zero.
	count := d.reserve(t, d.flash, 0, 0)
	if err := d.s.Settle(d.ctx, count, domain.Settlement{Status: "completed", Usage: domain.Usage{InputTokens: 38, Known: true}}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, count); r.phase != "settled" || r.charge != 0 || r.cost != 0 || r.usage.InputTokens != 38 {
		t.Fatalf("count_tokens %+v", r)
	}
	spent, holds := held(t, d.fixture, d.cred.ID)
	if spent-spent0 != 35+13344+2291+2291+15 || holds-held0 != 2000 {
		t.Fatalf("credential spent %d held %d", spent-spent0, holds-held0)
	}

	// Refused settlements change nothing.
	open := d.reserve(t, d.flash, 1000, 500)
	manual := d.reserve(t, d.pro, 1000, 500)
	openai := d.fixture.reservation(1000, 500)
	if err := d.s.Reserve(d.ctx, openai); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		id string
		v  domain.Settlement
	}{
		"unknown period":         {open, domain.Settlement{Status: "completed", Usage: domain.Usage{InputTokens: 1, PricePeriod: "night", Known: true}}},
		"off-peak without price": {manual, domain.Settlement{Status: "completed", Usage: domain.Usage{InputTokens: 1, PricePeriod: domain.PricePeriodOffPeak, Known: true}}},
		"reasoning above output": {open, domain.Settlement{Status: "completed", Usage: domain.Usage{OutputTokens: 1, ReasoningTokens: 2, Known: true}}},
		"negative reasoning":     {open, domain.Settlement{Status: "completed", Usage: domain.Usage{ReasoningTokens: -1, Known: true}}},
		"negative removals":      {open, domain.Settlement{Status: "completed", Usage: domain.Usage{ImagesRemoved: -1, Known: true}}},
		"reservation bound":      {open, domain.Settlement{Status: "failed", Usage: domain.Usage{CostBasis: domain.CostBasisReservation, Known: true}, CostMicros: 500}},
		"review with tokens":     {open, domain.Settlement{Status: "failed", Usage: domain.Usage{InputTokens: 1, CostBasis: domain.CostBasisContentReview, Known: true}, CostMicros: 5}},
		"review completed":       {open, domain.Settlement{Status: "completed", Usage: domain.Usage{CostBasis: domain.CostBasisContentReview, Known: true}, CostMicros: 5}},
		"review unknown":         {open, domain.Settlement{Status: "failed", Usage: domain.Usage{CostBasis: domain.CostBasisContentReview}, CostMicros: 5}},
		"review on OpenAI":       {openai.Request.ID, domain.Settlement{Status: "failed", Usage: domain.Usage{CostBasis: domain.CostBasisContentReview, Known: true}, CostMicros: 5}},
		"cost without usage":     {open, domain.Settlement{Status: "completed", Usage: domain.Usage{Known: true}, ChargeMicros: 5, CostMicros: 5}},
	} {
		if err := d.s.Settle(d.ctx, tc.id, tc.v); err == nil {
			t.Fatalf("%s: settled", name)
		}
		if r := d.row(t, tc.id); r.phase != "reserved" || !r.customerHeld || !r.costHeld {
			t.Fatalf("%s: changed %+v", name, r)
		}
	}
	// Other vendors keep their behaviour: no overrun is recorded.
	if err := d.s.Settle(d.ctx, openai.Request.ID, domain.Settlement{Status: "completed", Usage: domain.Usage{InputTokens: 9, OverrunMicros: 7, Known: true}, ChargeMicros: 2000, CostMicros: 600}); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, openai.Request.ID); r.charge != 1000 || r.usage.OverrunMicros != 0 || strings.Contains(r.usageRaw, "overrun") {
		t.Fatalf("OpenAI settlement %+v", r)
	}
	if reason, _ := d.ledger(t, openai.Request.ID); reason != "API usage settlement" {
		t.Fatalf("OpenAI ledger reason %q", reason)
	}
}

// DeepSeek's content review answers on every DeepSeek route, so a legacy
// OpenAI- or Anthropic-provider endpoint at DeepSeek's host settles its
// refusal as a DeepSeek endpoint does: the bound is charged within the
// reservation and its cost recorded, also after the host was switched off
// while the request ran, and also for a usage-only model. Every other route
// refuses that settlement and changes nothing.
func TestMySQLDeepSeekContentReviewSettlesOnLegacyRoutes(t *testing.T) {
	d := newDeepSeekStore(t)
	refusal := func(charge, cost int64) domain.Settlement {
		return domain.Settlement{Status: "failed", ErrorCode: "upstream_400", Usage: domain.Usage{CostBasis: domain.CostBasisContentReview, Known: true}, ChargeMicros: charge, CostMicros: cost}
	}
	alias := func(provider string, mode string) domain.Model {
		t.Helper()
		m := domain.Model{ID: d.prefix + "-alias-" + provider + mode, Name: "DeepSeek alias", Provider: provider, UpstreamModel: "deepseek-flash", Enabled: true, BillingMode: mode, MaxOutputTokens: 100}
		if mode != domain.BillingUsageOnly {
			m.InputRate, m.OutputRate, m.CachedRate, m.CostInputRate, m.CostOutputRate, m.CostCachedRate = 300000, 1200000, 6000, 300000, 1200000, 6000
		}
		saved, err := d.s.SaveModel(d.ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		d.models = append(d.models, saved.ID)
		return saved
	}
	for _, host := range []struct{ provider, base string }{{"openai", "https://api.deepseek.com"}, {"anthropic", "https://api.deepseek.com/anthropic"}} {
		key := d.legacyCredential(t, "legacy-"+host.provider, host.provider, host.base)
		model := alias(host.provider, domain.BillingMetered)
		spent0, held0 := held(t, d.fixture, key.ID)
		before := d.wallet(t)
		// E11's refusal: the input bound at the cache-hit price.
		r := d.reservation(model, key.ID, host.provider, 5000, 4000)
		if err := d.s.Reserve(d.ctx, r); err != nil {
			t.Fatal(err)
		}
		if err := d.s.Settle(d.ctx, r.Request.ID, refusal(4581, 4581)); err != nil {
			t.Fatalf("%s legacy host refused the content review: %v", host.provider, err)
		}
		if row := d.row(t, r.Request.ID); row.status != "failed" || row.phase != "settled" || row.errorCode != "upstream_400" || row.charge != 4581 || row.cost != 4581 || row.usage.CostBasis != domain.CostBasisContentReview || row.usage.OverrunMicros != 0 || row.customerHeld || row.costHeld {
			t.Fatalf("%s legacy content review %+v", host.provider, row)
		}
		if reason, amount := d.ledger(t, r.Request.ID); reason != "DeepSeek content review refused the input; DeepSeek bills refused input at the cache-hit price." || amount != -4581 {
			t.Fatalf("%s ledger %q %d", host.provider, reason, amount)
		}
		if got := requestFromSnapshot(t, d.fixture, r.Request.ID); got.CostStatus != "bounded" {
			t.Fatalf("%s cost status %q", host.provider, got.CostStatus)
		}
		// A bound above the reservation, settled after the kill switch turned
		// the host off mid-request: the customer pays the reservation.
		capped := d.reservation(model, key.ID, host.provider, 100, 4000)
		if err := d.s.Reserve(d.ctx, capped); err != nil {
			t.Fatal(err)
		}
		if _, err := d.s.DB.ExecContext(d.ctx, "UPDATE endpoints SET config=JSON_SET(config,'$.enabled',false) WHERE id=?", key.EndpointID); err != nil {
			t.Fatal(err)
		}
		if err := d.s.Settle(d.ctx, capped.Request.ID, refusal(4581, 4581)); err != nil {
			t.Fatalf("%s disabled legacy host: %v", host.provider, err)
		}
		if row := d.row(t, capped.Request.ID); row.phase != "settled" || row.charge != 100 || row.cost != 4581 || row.usage.OverrunMicros != 4481 {
			t.Fatalf("%s capped content review %+v", host.provider, row)
		}
		// Every hold is released, and the bounds are booked exactly once.
		if spent, holds := held(t, d.fixture, key.ID); spent-spent0 != 2*4581 || holds != held0 {
			t.Fatalf("%s credential spent %d held %d", host.provider, spent-spent0, holds-held0)
		}
		if w := d.wallet(t); w.BalanceMicros != before.BalanceMicros-4681 || w.HeldMicros != before.HeldMicros {
			t.Fatalf("%s wallet %+v, before %+v", host.provider, w, before)
		}
	}
	// A usage-only model records the refusal without money.
	usageKey := d.legacyCredential(t, "legacy-usage", "openai", "https://api.deepseek.com/v1")
	usage := d.reservation(alias("openai", domain.BillingUsageOnly), usageKey.ID, "openai", 0, 0)
	if err := d.s.Reserve(d.ctx, usage); err != nil {
		t.Fatal(err)
	}
	if err := d.s.Settle(d.ctx, usage.Request.ID, refusal(0, 0)); err != nil {
		t.Fatalf("usage-only content review: %v", err)
	}
	if row := d.row(t, usage.Request.ID); row.status != "failed" || row.phase != "settled" || row.charge != 0 || row.cost != 0 || row.usage.CostBasis != domain.CostBasisContentReview {
		t.Fatalf("usage-only content review %+v", row)
	}

	// OpenAI's and Anthropic's official hosts, a compatible host and a backup
	// never reach DeepSeek's content review.
	anthropicKey := d.credential(t, "anthropic-official", "anthropic")
	claude, err := d.s.SaveModel(d.ctx, domain.Model{ID: d.prefix + "-claude", Name: "Claude manual", Provider: "anthropic", UpstreamModel: "claude-sonnet-4-5", Enabled: true, InputRate: 1, OutputRate: 1, CostInputRate: 1, CostOutputRate: 1, MaxOutputTokens: 100})
	d.models = append(d.models, d.prefix+"-claude")
	if err != nil {
		t.Fatal(err)
	}
	compatible, err := d.s.SaveEndpoint(d.ctx, domain.Endpoint{ID: d.prefix + "-compat", Name: "Compatible", Provider: "openai", BaseURL: "https://api.deepseek.com.example.test/v1", Enabled: true})
	d.endpoints = append(d.endpoints, d.prefix+"-compat")
	if err != nil {
		t.Fatal(err)
	}
	compatibleKey := d.credential(t, compatible.ID, "compat")
	backup := backupFixture(t, d.fixture, "zenmux")
	for name, r := range map[string]domain.Reservation{
		"OpenAI official":    d.fixture.reservation(1000, 500),
		"Anthropic official": d.reservation(claude, anthropicKey.ID, "anthropic", 1000, 500),
		"compatible host":    d.reservation(d.model, compatibleKey.ID, "openai", 1000, 500),
		"backup":             d.reservation(d.model, backup.ID, "openai", 1000, 500),
	} {
		if err := d.s.Reserve(d.ctx, r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := d.s.Settle(d.ctx, r.Request.ID, refusal(5, 5)); err == nil {
			t.Fatalf("%s: settled a content review", name)
		}
		if row := d.row(t, r.Request.ID); row.phase != "reserved" || !row.customerHeld || !row.costHeld || row.charge != 0 {
			t.Fatalf("%s: changed %+v", name, row)
		}
	}
}

// After 24 hours the sweep books a DeepSeek request whose usage will never be
// known at its upstream reservation, as an upper bound: a request the gateway
// settled without usage, and one it never settled. It runs once per request.
func TestMySQLDeepSeekCostBoundingSweep(t *testing.T) {
	d := newDeepSeekStore(t)
	d.keepOffPeakState(t)
	if _, err := d.s.DB.ExecContext(d.ctx, "DELETE FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID); err != nil {
		t.Fatal(err)
	}
	spent0, held0 := held(t, d.fixture, d.cred.ID)
	wallet0 := d.wallet(t)
	// Settled without usage, at peak on a Wednesday.
	settled := d.reserve(t, d.flash, 3000, 2001)
	if err := d.s.Settle(d.ctx, settled, domain.Settlement{Status: "failed", ErrorCode: "upstream_stream_incomplete"}); err != nil {
		t.Fatal(err)
	}
	wednesday := time.Date(2026, 11, 25, 2, 0, 0, 0, time.UTC)
	d.age(t, settled, wednesday, wednesday.Add(5*time.Minute))
	// Never settled: the gateway stopped with both holds active.
	crashed := d.reserve(t, d.pro, 4000, 2500)
	d.age(t, crashed, time.Now().Add(-25*time.Hour), time.Now().Add(-25*time.Hour))
	// A fresh one waits for its window.
	fresh := d.reserve(t, d.flash, 3000, 1000)
	if err := d.s.Settle(d.ctx, fresh, domain.Settlement{Status: "canceled"}); err != nil {
		t.Fatal(err)
	}
	// An OpenAI cost stays pending as before.
	openai := d.fixture.reservation(100, 50)
	if err := d.s.Reserve(d.ctx, openai); err != nil {
		t.Fatal(err)
	}
	if err := d.s.Settle(d.ctx, openai.Request.ID, domain.Settlement{Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	d.age(t, openai.Request.ID, time.Now().Add(-30*time.Hour), time.Now().Add(-30*time.Hour))
	for i := 0; i < 2; i++ {
		if err := d.s.Recover(d.ctx); err != nil {
			t.Fatal(err)
		}
	}
	for id, cost := range map[string]int64{settled: 2001, crashed: 2500} {
		r := d.row(t, id)
		if r.phase != "settled" || r.costHeld || r.customerHeld || r.cost != cost || r.usage.CostBasis != domain.CostBasisReservation || r.usage.Known || r.charge != 0 {
			t.Fatalf("bounded %s %+v", id, r)
		}
		if a := d.attempts(t, id); !slices.Equal(a, []string{fmt.Sprintf("cost_bounded:%d", cost)}) {
			t.Fatalf("attempts of %s %v", id, a)
		}
		if got := requestFromSnapshot(t, d.fixture, id); got.CostStatus != "bounded" || got.Usage.CostBasis != domain.CostBasisReservation {
			t.Fatalf("view of %s %+v", id, got)
		}
	}
	if r := d.row(t, crashed); r.status != "usage_unavailable" || r.errorCode != "reconciliation_expired" {
		t.Fatalf("crashed request %+v", r)
	}
	if r := d.row(t, fresh); r.phase != "cost_bounding" || !r.costHeld {
		t.Fatalf("fresh request bounded early %+v", r)
	}
	if r := d.row(t, openai.Request.ID); r.phase != "cost_pending" || !r.costHeld || r.usage.CostBasis != "" {
		t.Fatalf("OpenAI request %+v", r)
	}
	spent, holds := held(t, d.fixture, d.cred.ID)
	if spent-spent0 != 2001+2500 || holds-held0 != 1000 {
		t.Fatalf("credential spent %d held %d", spent-spent0, holds-held0)
	}
	// No customer was charged, and every customer hold is released: the
	// fresh request's at its settlement, the crashed one's after 24 hours.
	if w := d.wallet(t); w.BalanceMicros != wallet0.BalanceMicros || w.HeldMicros != wallet0.HeldMicros {
		t.Fatalf("wallet %+v, before %+v", w, wallet0)
	}
}

// The sweep books half of the reservation only for a request that lay
// wholly off-peak, priced with a valid off-peak price, while off-peak prices
// are not suspended; otherwise all of it.
func TestMySQLDeepSeekCostBoundingOffPeak(t *testing.T) {
	d := newDeepSeekStore(t)
	d.keepOffPeakState(t)
	saturday := time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC)
	wednesday := time.Date(2026, 11, 25, 9, 59, 30, 0, time.UTC)
	bound := func(m domain.Model, start time.Time, suspended bool) int64 {
		t.Helper()
		if err := d.s.SetDeepSeekOffPeakState(d.ctx, domain.OffPeakState{Suspended: suspended, CheckedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		id := d.reserve(t, m, 3000, 2001)
		if err := d.s.Settle(d.ctx, id, domain.Settlement{Status: "canceled"}); err != nil {
			t.Fatal(err)
		}
		d.age(t, id, start, start.Add(4*time.Minute))
		if err := d.s.Recover(d.ctx); err != nil {
			t.Fatal(err)
		}
		r := d.row(t, id)
		if r.phase != "settled" || r.usage.CostBasis != domain.CostBasisReservation {
			t.Fatalf("not bounded %+v", r)
		}
		return r.cost
	}
	if cost := bound(d.flash, saturday, false); cost != 1001 {
		t.Fatalf("off-peak request booked %d", cost)
	}
	if cost := bound(d.flash, saturday, true); cost != 2001 {
		t.Fatalf("suspended off-peak request booked %d", cost)
	}
	if cost := bound(d.flash, wednesday, false); cost != 2001 {
		t.Fatalf("peak request booked %d", cost)
	}
	if cost := bound(d.pro, saturday, false); cost != 2001 {
		t.Fatalf("request without an off-peak price booked %d", cost)
	}
	// A verdict that cannot be read counts as suspended.
	if _, err := d.s.DB.ExecContext(d.ctx, "UPDATE settings SET config='[1]' WHERE id=?", domain.DeepSeekOffPeakSettingID); err != nil {
		t.Fatal(err)
	}
	id := d.reserve(t, d.flash, 3000, 2001)
	if err := d.s.Settle(d.ctx, id, domain.Settlement{Status: "canceled"}); err != nil {
		t.Fatal(err)
	}
	d.age(t, id, saturday, saturday.Add(time.Minute))
	if err := d.s.Recover(d.ctx); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, id); r.cost != 2001 {
		t.Fatalf("unreadable verdict booked %d", r.cost)
	}
}

// The sweep selects DeepSeek requests by their own phase, so older pending
// OpenAI costs never starve it, and a request it cannot bound is logged and
// skipped without stopping the others.
func TestMySQLDeepSeekCostBoundingIsNotBlocked(t *testing.T) {
	d := newDeepSeekStore(t)
	old := time.Now().UTC().Add(-30 * time.Hour)
	values := []string{}
	args := []any{}
	for i := 0; i < 600; i++ {
		values = append(values, "(?,?,?,?,?,'openai',?,'failed','cost_pending','{\"known\":false}',?,100,50,FALSE,TRUE,?,?)")
		args = append(args, fmt.Sprintf("%s-oa%03d", d.prefix, i), d.user.TenantID, d.key.ProjectID, d.key.ID, d.fixture.cred.ID, d.model.ID, `{"provider":"openai"}`, old.Add(time.Duration(i)*time.Millisecond), old)
	}
	if _, err := d.s.DB.ExecContext(d.ctx, "INSERT INTO requests(id,tenant_id,project_id,access_key_id,credential_id,provider,model,status,phase,usage_json,price_snapshot,reserved_micros,cost_reserved_micros,customer_hold_active,cost_hold_active,created_at,updated_at) VALUES"+strings.Join(values, ","), args...); err != nil {
		t.Fatal(err)
	}
	// The oldest DeepSeek-phase row cannot be bounded: its snapshot is not a
	// DeepSeek model's.
	poisoned := d.reserve(t, d.pro, 1000, 500)
	if err := d.s.Settle(d.ctx, poisoned, domain.Settlement{Status: "canceled"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.s.DB.ExecContext(d.ctx, "UPDATE requests SET price_snapshot=JSON_SET(price_snapshot,'$.provider','openai') WHERE id=?", poisoned); err != nil {
		t.Fatal(err)
	}
	d.age(t, poisoned, old.Add(-time.Hour), old.Add(-time.Hour))
	good := d.reserve(t, d.pro, 1000, 400)
	if err := d.s.Settle(d.ctx, good, domain.Settlement{Status: "failed", ErrorCode: "gateway_deadline"}); err != nil {
		t.Fatal(err)
	}
	d.age(t, good, time.Now().Add(-25*time.Hour), time.Now().Add(-25*time.Hour))
	if err := d.s.Recover(d.ctx); err != nil {
		t.Fatal(err)
	}
	if r := d.row(t, good); r.phase != "settled" || r.cost != 400 || r.usage.CostBasis != domain.CostBasisReservation {
		t.Fatalf("DeepSeek request not bounded in one sweep: %+v", r)
	}
	if r := d.row(t, poisoned); r.phase != "cost_bounding" || !r.costHeld {
		t.Fatalf("poisoned request %+v", r)
	}
	var pending int
	if err := d.s.DB.QueryRowContext(d.ctx, "SELECT COUNT(*) FROM requests WHERE tenant_id=? AND phase='cost_pending' AND cost_hold_active=TRUE AND id LIKE ?", d.user.TenantID, d.prefix+"-oa%").Scan(&pending); err != nil || pending != 600 {
		t.Fatalf("OpenAI rows changed: %d %v", pending, err)
	}
}

// A gateway rolled back to a release without DeepSeek (v0.1.33) recovers a
// DeepSeek request it finds unsettled after 24 hours as any other: it
// releases the customer hold and leaves the cost held in cost_pending. After
// the upgrade the sweep still bounds that cost, once; a pending OpenAI cost
// in the same state stays pending.
func TestMySQLDeepSeekCostsLeftPendingByARollbackAreBounded(t *testing.T) {
	d := newDeepSeekStore(t)
	spent0, held0 := held(t, d.fixture, d.cred.ID)
	wallet0 := d.wallet(t)
	// v0.1.33's recoverRequest for a request with both holds active, run 25
	// hours after the request started.
	oldRecover := func(id string, reserved int64) {
		t.Helper()
		created := time.Now().UTC().Add(-30 * time.Hour)
		for _, q := range []struct {
			query string
			args  []any
		}{
			{"UPDATE wallets SET held_micros=held_micros-? WHERE tenant_id=?", []any{reserved, d.user.TenantID}},
			{"UPDATE requests SET status='usage_unavailable',phase='cost_pending',customer_hold_active=FALSE,charge_micros=0,error_code='reconciliation_expired',created_at=?,updated_at=? WHERE id=?", []any{created, created.Add(25 * time.Hour), id}},
			{"UPDATE attempts SET status='pending_usage' WHERE request_id=?", []any{id}},
		} {
			if _, err := d.s.DB.ExecContext(d.ctx, q.query, q.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	id := d.reserve(t, d.flash, 3000, 2001)
	oldRecover(id, 3000)
	openai := d.fixture.reservation(100, 50)
	if err := d.s.Reserve(d.ctx, openai); err != nil {
		t.Fatal(err)
	}
	oldRecover(openai.Request.ID, 100)
	for i := 0; i < 2; i++ {
		if err := d.s.Recover(d.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r := d.row(t, id)
	if r.phase != "settled" || r.costHeld || r.customerHeld || r.cost != 2001 || r.charge != 0 || r.usage.CostBasis != domain.CostBasisReservation || r.status != "usage_unavailable" || r.errorCode != "reconciliation_expired" {
		t.Fatalf("rolled-back request %+v", r)
	}
	if a := d.attempts(t, id); !slices.Equal(a, []string{"cost_bounded:2001"}) {
		t.Fatalf("attempts %v", a)
	}
	if got := requestFromSnapshot(t, d.fixture, id); got.CostStatus != "bounded" {
		t.Fatalf("cost status %q", got.CostStatus)
	}
	if spent, holds := held(t, d.fixture, d.cred.ID); spent-spent0 != 2001 || holds != held0 {
		t.Fatalf("credential spent %d held %d", spent-spent0, holds-held0)
	}
	if w := d.wallet(t); w.BalanceMicros != wallet0.BalanceMicros || w.HeldMicros != wallet0.HeldMicros {
		t.Fatalf("wallet %+v, before %+v", w, wallet0)
	}
	if o := d.row(t, openai.Request.ID); o.phase != "cost_pending" || !o.costHeld || o.cost != 0 || o.usage.CostBasis != "" {
		t.Fatalf("OpenAI request %+v", o)
	}
}

// Operators see the official vendor, DeepSeek's calendar and the off-peak
// verdict; customers see DeepSeek's selling rates and protocols, but no cost,
// bound, overrun or trace ID.
func TestMySQLDeepSeekViews(t *testing.T) {
	d := newDeepSeekStore(t)
	d.keepOffPeakState(t)
	if _, err := d.s.DB.ExecContext(d.ctx, "DELETE FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID); err != nil {
		t.Fatal(err)
	}
	operator, err := d.s.Snapshot(d.ctx, d.user)
	if err != nil {
		t.Fatal(err)
	}
	if operator.DeepSeekCalendarThrough != domain.DeepSeekCalendarThrough().Format(time.DateOnly) || operator.DeepSeekCalendarThrough == "" || operator.DeepSeekOffPeak != nil {
		t.Fatalf("operator DeepSeek fields %q %+v", operator.DeepSeekCalendarThrough, operator.DeepSeekOffPeak)
	}
	checked := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err = d.s.SetDeepSeekOffPeakState(d.ctx, domain.OffPeakState{Suspended: true, Reason: "DeepSeek's off-peak schedule note changed.", CheckedAt: checked}); err != nil {
		t.Fatal(err)
	}
	if operator, err = d.s.Snapshot(d.ctx, d.user); err != nil || operator.DeepSeekOffPeak == nil || !operator.DeepSeekOffPeak.Suspended || !operator.DeepSeekOffPeak.CheckedAt.Equal(checked) {
		t.Fatalf("operator verdict %+v %v", operator.DeepSeekOffPeak, err)
	}
	if _, err = d.s.DB.ExecContext(d.ctx, "UPDATE settings SET config='[1]' WHERE id=?", domain.DeepSeekOffPeakSettingID); err != nil {
		t.Fatal(err)
	}
	if operator, err = d.s.Snapshot(d.ctx, d.user); err != nil || operator.DeepSeekOffPeak == nil || !operator.DeepSeekOffPeak.Suspended {
		t.Fatalf("unreadable verdict %+v %v", operator.DeepSeekOffPeak, err)
	}
	for _, e := range operator.Endpoints {
		if e.ID == d.endpoint.ID && e.Official != "deepseek" {
			t.Fatalf("operator endpoint %+v", e)
		}
	}

	// A settled overrun and a content review, seen by both sides.
	d.s.payloadCapture = true
	overrun := d.reserve(t, d.flash, 7344, 7344)
	if err = d.s.Settle(d.ctx, overrun, domain.Settlement{Status: "completed", Usage: domain.Usage{InputTokens: 28096, OutputTokens: 4096, ReasoningTokens: 100, PricePeriod: domain.PricePeriodPeak, Known: true}, ChargeMicros: 13344, CostMicros: 13344}); err != nil {
		t.Fatal(err)
	}
	payload := domain.RequestPayload{Request: domain.CapturedRequest{Method: "POST", Path: "/openai/v1/chat/completions", Body: "{}", Bytes: 2}, Response: domain.CapturedResponse{Status: 200, Body: "{}", Bytes: 2}, UpstreamTraceID: "54694d889e4e942809e71b178f6c1345"}
	if err = d.s.SavePayload(d.ctx, overrun, payload); err != nil {
		t.Fatal(err)
	}
	review := d.reserve(t, d.flash, 5000, 4000)
	if err = d.s.Settle(d.ctx, review, domain.Settlement{Status: "failed", ErrorCode: "upstream_400", Usage: domain.Usage{PricePeriod: domain.PricePeriodPeak, CostBasis: domain.CostBasisContentReview, Known: true}, ChargeMicros: 4581, CostMicros: 4581}); err != nil {
		t.Fatal(err)
	}
	payload.UpstreamTraceID = "not a trace id"
	if err = d.s.SavePayload(d.ctx, review, payload); err != nil {
		t.Fatal(err)
	}
	detail, err := d.s.RequestDetail(d.ctx, d.user, overrun)
	if err != nil || detail.Payload == nil || detail.Payload.UpstreamTraceID != "54694d889e4e942809e71b178f6c1345" || detail.Request.Usage.OverrunMicros != 6000 || detail.Request.CredentialID != d.cred.ID {
		t.Fatalf("operator detail %+v %v", detail, err)
	}
	if detail, err = d.s.RequestDetail(d.ctx, d.user, review); err != nil || detail.Payload == nil || detail.Payload.UpstreamTraceID != "" || detail.Request.CostStatus != "bounded" || detail.Request.Usage.CostBasis != domain.CostBasisContentReview {
		t.Fatalf("operator review detail %+v %v", detail, err)
	}

	// Customers see off-peak selling rates under a verdict that is not
	// suspended (TestMySQLDeepSeekCustomerOffPeakFollowsTheVerdict).
	if err = d.s.SetDeepSeekOffPeakState(d.ctx, domain.OffPeakState{CheckedAt: checked}); err != nil {
		t.Fatal(err)
	}
	customer := d.user
	customer.Operator = false
	snapshot, err := d.s.Snapshot(d.ctx, customer)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.DeepSeekCalendarThrough != "" || snapshot.DeepSeekOffPeak != nil || len(snapshot.Endpoints) != 0 || len(snapshot.Credentials) != 0 {
		t.Fatalf("customer saw operator fields %+v", snapshot)
	}
	found := false
	for _, m := range snapshot.Models {
		if m.ID != d.flash.ID {
			continue
		}
		found = true
		o := m.OffPeak
		if o == nil || o.InputRate != 150000 || o.OutputRate != 600000 || o.CachedRate != 3000 || o.CostInputRate != 0 || o.CostOutputRate != 0 || o.CostCachedRate != 0 || o.CostCacheWriteRate != 0 {
			t.Fatalf("customer off-peak price %+v", o)
		}
		if m.Provider != "deepseek" || !slices.Equal(m.Protocols, []string{"openai", "anthropic"}) || m.UpstreamModel != "" || m.PricingReference != nil || m.CostInputRate != 0 {
			t.Fatalf("customer model %+v", m)
		}
	}
	if !found {
		t.Fatal("customer snapshot lacks the DeepSeek model")
	}
	for _, id := range []string{overrun, review} {
		detail, err := d.s.RequestDetail(d.ctx, customer, id)
		if err != nil || detail.Payload == nil {
			t.Fatalf("customer detail %v", err)
		}
		r := detail.Request
		if r.CredentialID != "" || r.CostMicros != 0 || r.Usage.CostBasis != "" || r.Usage.OverrunMicros != 0 || detail.Payload.UpstreamTraceID != "" || detail.Payload.Upstream != nil {
			t.Fatalf("customer detail exposed operator fields %+v %+v", r, detail.Payload)
		}
		// The serving vendor comes from the request's own price snapshot.
		if r.Vendor != domain.VendorDeepSeek {
			t.Fatalf("customer request lacks its vendor %+v", r)
		}
		if id == overrun && (r.Usage.PricePeriod != "peak" || r.Usage.ReasoningTokens != 100) {
			t.Fatalf("customer lost DeepSeek usage fields %+v", r.Usage)
		}
	}
}

type deepSeekPageTransport func(*http.Request) (*http.Response, error)

func (f deepSeekPageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The off-peak check stores its verdict in the settings row the relay and the
// sweep read: a changed page suspends off-peak prices, a matching page lifts
// the suspension, and a page that cannot be read leaves it.
func TestMySQLDeepSeekOffPeakCheckRecordsItsVerdict(t *testing.T) {
	d := newDeepSeekStore(t)
	d.keepOffPeakState(t)
	page, err := os.ReadFile("../pricing/testdata/deepseek.md")
	if err != nil {
		t.Fatal(err)
	}
	serve := func(body string, fail error) *http.Client {
		return &http.Client{Transport: deepSeekPageTransport(func(*http.Request) (*http.Response, error) {
			if fail != nil {
				return nil, fail
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
		})}
	}
	stored, err := pricing.RunDeepSeekOffPeakCheck(d.ctx, d.s, serve(string(page), nil))
	if err != nil || !stored {
		t.Fatal(stored, err)
	}
	if state, err := d.s.DeepSeekOffPeakState(d.ctx); err != nil || state.Suspended || state.CheckedAt.IsZero() {
		t.Fatalf("matching page %+v %v", state, err)
	}
	changed := strings.Replace(string(page), "06:00 - 10:00 UTC", "06:00 - 11:00 UTC", 1)
	if stored, err = pricing.RunDeepSeekOffPeakCheck(d.ctx, d.s, serve(changed, nil)); err != nil || !stored {
		t.Fatal(stored, err)
	}
	suspended, err := d.s.DeepSeekOffPeakState(d.ctx)
	if err != nil || !suspended.Suspended || suspended.Reason != "DeepSeek's off-peak schedule note changed." {
		t.Fatalf("changed page %+v %v", suspended, err)
	}
	if stored, err = pricing.RunDeepSeekOffPeakCheck(d.ctx, d.s, serve("", errors.New("connection refused"))); err != nil || stored {
		t.Fatal(stored, err)
	}
	if state, err := d.s.DeepSeekOffPeakState(d.ctx); err != nil || state != suspended {
		t.Fatalf("unreadable page changed the verdict %+v %v", state, err)
	}
	if stored, err = pricing.RunDeepSeekOffPeakCheck(d.ctx, d.s, serve(string(page), nil)); err != nil || !stored {
		t.Fatal(stored, err)
	}
	if state, err := d.s.DeepSeekOffPeakState(d.ctx); err != nil || state.Suspended {
		t.Fatalf("matching page did not lift the suspension %+v %v", state, err)
	}
}

// Customers see a DeepSeek model's off-peak selling rates only while they
// apply. A suspended verdict, or one that cannot be read, settles every
// DeepSeek request at peak, so customer models then carry no off_peak at all.
// The verdict and its reason stay with the operator, who still sees each
// model's stored off-peak price.
func TestMySQLDeepSeekCustomerOffPeakFollowsTheVerdict(t *testing.T) {
	d := newDeepSeekStore(t)
	d.keepOffPeakState(t)
	customer := d.user
	customer.Operator = false
	reason := "DeepSeek's price table has no OFF-PEAK row for 1M OUTPUT TOKENS."
	checked := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	view := func(t *testing.T, user domain.User) (domain.Model, domain.Snapshot, string) {
		t.Helper()
		snapshot, err := d.s.Snapshot(d.ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range snapshot.Models {
			if m.ID == d.flash.ID {
				return m, snapshot, string(raw)
			}
		}
		t.Fatal("the snapshot lacks the DeepSeek model")
		return domain.Model{}, snapshot, ""
	}
	for _, tc := range []struct {
		name   string
		config string // the stored verdict; empty for none
		shown  bool
	}{
		{"no verdict yet", "", true},
		{"verdict not suspended", `{"suspended":false,"checked_at":"2026-12-01T06:00:00Z"}`, true},
		{"suspended verdict", `{"suspended":true,"reason":"` + reason + `","checked_at":"2026-12-01T06:00:00Z"}`, false},
		{"unreadable verdict", `[1]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := d.s.DB.ExecContext(d.ctx, "DELETE FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID); err != nil {
				t.Fatal(err)
			}
			if tc.config != "" {
				if _, err := d.s.DB.ExecContext(d.ctx, "INSERT INTO settings(id,config) VALUES(?,?)", domain.DeepSeekOffPeakSettingID, tc.config); err != nil {
					t.Fatal(err)
				}
			}
			m, snapshot, raw := view(t, customer)
			if tc.shown {
				o := m.OffPeak
				if o == nil || o.Schedule != domain.OffPeakScheduleDeepSeek || o.InputRate != 150000 || o.OutputRate != 600000 || o.CachedRate != 3000 || o.CacheWriteRate != 150000 ||
					o.CostInputRate != 0 || o.CostOutputRate != 0 || o.CostCachedRate != 0 || o.CostCacheWriteRate != 0 {
					t.Fatalf("customer off-peak price %+v", o)
				}
			} else {
				for _, m := range snapshot.Models {
					if m.OffPeak != nil {
						t.Fatalf("customer model %s keeps off-peak rates the gateway does not bill: %+v", m.ID, m.OffPeak)
					}
				}
				if strings.Contains(raw, `"off_peak":`) {
					t.Fatal("the customer snapshot names off-peak rates")
				}
			}
			// The peak rates are what every request then settles at.
			if m.InputRate != 300000 || m.OutputRate != 1200000 || m.CachedRate != 6000 || m.CostInputRate != 0 {
				t.Fatalf("customer standard rates %+v", m)
			}
			if snapshot.DeepSeekOffPeak != nil || strings.Contains(raw, "deepseek_offpeak") || strings.Contains(raw, reason) || strings.Contains(raw, "could not be read") {
				t.Fatalf("the customer snapshot carries the off-peak verdict: %s", raw)
			}
			operator, snapshot, _ := view(t, d.user)
			if operator.OffPeak == nil || *operator.OffPeak != *d.flash.OffPeak {
				t.Fatalf("operator off-peak price %+v", operator.OffPeak)
			}
			if tc.config != "" && (snapshot.DeepSeekOffPeak == nil || snapshot.DeepSeekOffPeak.Suspended == tc.shown) {
				t.Fatalf("operator verdict %+v", snapshot.DeepSeekOffPeak)
			}
			if tc.config != "" && tc.config != `[1]` && !snapshot.DeepSeekOffPeak.CheckedAt.Equal(checked) {
				t.Fatalf("operator verdict time %+v", snapshot.DeepSeekOffPeak)
			}
		})
	}
}
