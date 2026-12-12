package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

func TestUpstreamPlanAmounts(t *testing.T) {
	for _, tc := range []struct {
		unit, total, left string
		ok                bool
	}{
		{"usd", "1000000000", "999999999.999999", true},
		{"usd", "1000000000.000001", "", false},
		{"usd", "999999999.999998", "999999999.999999", false},
		{"usd", "0.000001", "0", true},
		{"usd", "0", "0.0000001", false},
		{"usd", "0", "0.000001", true},
		{"credits", "1000000000000", "", true},
		{"tokens", "1000000000001", "", false},
		{"requests", "0", "1000000000001", false},
		{"requests", "4", "4.1", false},
		{"requests", "4", "-1", false},
		{"tokens", "", "", false},
		{"other", "10", "", false},
	} {
		p := domain.UpstreamPlan{Name: "test", Kind: "monthly", Unit: tc.unit, Allowance: json.Number(tc.total)}
		if tc.left != "" {
			left := json.Number(tc.left)
			p.Remaining = &left
		}
		if validUpstreamPlan(p) != tc.ok {
			t.Errorf("wrong validation for %+v", tc)
		}
	}
}

func TestUpstreamPlanMetadata(t *testing.T) {
	p := domain.UpstreamPlan{Name: strings.Repeat("月", 33) + "A", Kind: "pack", Unit: "usd", NextDate: "2028-02-29", Allowance: "0", Remaining: new(json.Number("2.00")), CheckedAt: "2026-01-01T00:00:00Z"}
	if !validUpstreamPlan(p) {
		t.Fatal("valid plan")
	}
	for _, change := range []func(*domain.UpstreamPlan){
		func(p *domain.UpstreamPlan) { p.Name += "a" },
		func(p *domain.UpstreamPlan) { p.Name = "" },
		func(p *domain.UpstreamPlan) { p.Kind = "custom" },
		func(p *domain.UpstreamPlan) { p.NextDate = "2027-02-29" },
		func(p *domain.UpstreamPlan) { p.NextDate = "2028-02-29T00:00:00Z" },
	} {
		v := p
		change(&v)
		if validUpstreamPlan(v) {
			t.Errorf("accepted invalid plan %+v", v)
		}
	}
	edit := p
	edit.CheckedAt, edit.Name, edit.NextDate, edit.Remaining = "client", "new", "", new(json.Number("2"))
	if planCheckedAt(edit, p) != p.CheckedAt {
		t.Fatal("metadata edit changed amount timestamp")
	}
	edit.Remaining = new(json.Number("0"))
	now := planCheckedAt(edit, p)
	if _, err := time.Parse(time.RFC3339, now); err != nil || now == p.CheckedAt {
		t.Fatal("amount change did not set timestamp")
	}
	edit.Remaining = nil
	if planCheckedAt(edit, p) != "" {
		t.Fatal("unknown amount retained timestamp")
	}
}

func TestUpstreamPlanJSONPrecision(t *testing.T) {
	p := domain.UpstreamPlan{Allowance: "999999999.999999", Remaining: new(json.Number("0.000001"))}
	saved, err := encodeUpstreamPlan(p)
	if err != nil || !strings.Contains(string(saved), `"allowance":"999999999.999999"`) || !strings.Contains(string(saved), `"remaining":"0.000001"`) {
		t.Fatalf("expected exact decimal text in settings: %s, %v", saved, err)
	}
	var restored domain.UpstreamPlan
	if err = json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(restored)
	if err != nil || !strings.Contains(string(wire), `"allowance":999999999.999999`) || !strings.Contains(string(wire), `"remaining":0.000001`) {
		t.Fatalf("expected JSON numbers on wire: %s, %v", wire, err)
	}
}
