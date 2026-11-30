package domain

import (
	"slices"
	"testing"
)

// flash is deepseek-flash at DeepSeek's published USD prices: the standard
// rates are the peak rates, and off-peak is half of them.
func flash() Model {
	return Model{
		ID: "deepseek-flash", Provider: "deepseek", UpstreamModel: "deepseek-flash", Enabled: true, BillingMode: BillingMetered, MaxOutputTokens: 65536,
		InputRate: 300_000, OutputRate: 1_200_000, CachedRate: 6_000, CacheWriteRate: 300_000,
		CostInputRate: 300_000, CostOutputRate: 1_200_000, CostCachedRate: 6_000, CostCacheWriteRate: 300_000,
		OffPeak: &OffPeakPrice{Schedule: OffPeakScheduleDeepSeek, InputRate: 150_000, OutputRate: 600_000, CachedRate: 3_000, CacheWriteRate: 150_000,
			CostInputRate: 150_000, CostOutputRate: 600_000, CostCachedRate: 3_000, CostCacheWriteRate: 150_000},
		PricingReference: &PriceReference{Provider: "deepseek", Model: "deepseek-flash", Scope: "standard_text", MaxInputTokens: 1048576, AllPromptLengths: true},
	}
}

func TestOffPeakPricedReplacesEveryRate(t *testing.T) {
	m := flash()
	// Distinct values catch two rates swapped with each other.
	m.OffPeak = &OffPeakPrice{Schedule: OffPeakScheduleDeepSeek, InputRate: 1, OutputRate: 2, CachedRate: 3, CacheWriteRate: 4, CostInputRate: 5, CostOutputRate: 6, CostCachedRate: 7, CostCacheWriteRate: 8}
	if !slices.Equal(m.OffPeakRates(), []int64{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("off-peak rates %v", m.OffPeakRates())
	}
	long, flex := &LongContext{AboveInputTokens: 1}, &FlexPrice{}
	m.LongContext, m.Flex = long, flex
	p := m.OffPeakPriced()
	got := []int64{p.InputRate, p.OutputRate, p.CachedRate, p.CacheWriteRate, p.CostInputRate, p.CostOutputRate, p.CostCachedRate, p.CostCacheWriteRate}
	if !slices.Equal(got, []int64{1, 2, 3, 4, 5, 6, 7, 8}) || p.OffPeak != nil || p.LongContext != long || p.Flex != flex {
		t.Fatalf("off-peak priced model %+v", p)
	}
	if m.InputRate != 300_000 || m.OffPeak == nil {
		t.Fatal("pricing off-peak changed the model it was called on")
	}
	plain := flash()
	plain.OffPeak = nil
	if plain.OffPeakRates() != nil || plain.OffPeakPriced().InputRate != 300_000 {
		t.Fatal("a model without an off-peak price changed")
	}
}

// TestOffPeakHalvesTheLiveCacheHitCharge prices the live K1b reply (160
// uncached input, 3,456 cache-hit input and 1 output token) with the
// gateway's integer rule, ceil(sum of tokens x rate / 10^6): example E1.
func TestOffPeakHalvesTheLiveCacheHitCharge(t *testing.T) {
	price := func(m Model) int64 {
		total := 160*m.InputRate + 3456*m.CachedRate + 1*m.OutputRate
		return (total + 999_999) / 1_000_000
	}
	m := flash()
	if peak, off := price(m), price(m.OffPeakPriced()); peak != 70 || off != 35 {
		t.Fatalf("E1 charges %d peak, %d off-peak", peak, off)
	}
}

func TestCheckOffPeak(t *testing.T) {
	if err := CheckOffPeak(flash()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Model){
		"unknown schedule":      func(m *Model) { m.OffPeak.Schedule = "deepseek_2027_01" },
		"no schedule":           func(m *Model) { m.OffPeak.Schedule = "" },
		"openai model":          func(m *Model) { m.Provider = "openai" },
		"anthropic model":       func(m *Model) { m.Provider = "anthropic" },
		"usage only":            func(m *Model) { m.BillingMode = BillingUsageOnly },
		"image model":           func(m *Model) { m.Kind = ModelKindImage },
		"manual price":          func(m *Model) { m.PricingReference = nil },
		"openai reference":      func(m *Model) { m.PricingReference.Provider = "openai" },
		"long context":          func(m *Model) { m.LongContext = &LongContext{AboveInputTokens: 100} },
		"flex":                  func(m *Model) { m.Flex = &FlexPrice{InputRate: 1, OutputRate: 1, CostInputRate: 1, CostOutputRate: 1} },
		"free input":            func(m *Model) { m.OffPeak.InputRate = 0 },
		"free output":           func(m *Model) { m.OffPeak.OutputRate = 0 },
		"free upstream input":   func(m *Model) { m.OffPeak.CostInputRate = 0 },
		"free upstream output":  func(m *Model) { m.OffPeak.CostOutputRate = 0 },
		"negative cache":        func(m *Model) { m.OffPeak.CachedRate = -1 },
		"negative cache write":  func(m *Model) { m.OffPeak.CostCacheWriteRate = -1 },
		"input above standard":  func(m *Model) { m.OffPeak.InputRate = 300_001 },
		"output above standard": func(m *Model) { m.OffPeak.CostOutputRate = 1_200_001 },
		"cache above standard":  func(m *Model) { m.OffPeak.CachedRate = 6_001 },
		"write above standard":  func(m *Model) { m.OffPeak.CostCacheWriteRate = 300_001 },
	} {
		m := flash()
		change(&m)
		if CheckOffPeak(m) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Equal to the standard rate and free cache reads are allowed.
	m := flash()
	m.OffPeak.InputRate, m.OffPeak.CachedRate, m.OffPeak.CostCachedRate = 300_000, 0, 0
	if err := CheckOffPeak(m); err != nil {
		t.Fatal(err)
	}
	// A reference saved without a provider names the model's own vendor.
	m = flash()
	m.PricingReference.Provider = ""
	if err := CheckOffPeak(m); err != nil {
		t.Fatal(err)
	}
	m = flash()
	m.OffPeak = nil
	m.Provider = "openai"
	if CheckOffPeak(m) != nil {
		t.Fatal("a model without an off-peak price failed the off-peak check")
	}
}
