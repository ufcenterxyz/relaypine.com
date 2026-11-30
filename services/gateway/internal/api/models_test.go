package api

import (
	"testing"

	"relaypine.com/gateway/internal/domain"
)

func TestModelInputBillingModesAndPublicBounds(t *testing.T) {
	base := domain.Model{ID: "imported", Name: "Imported model", Provider: "anthropic", UpstreamModel: "upstream-model", Enabled: false, BillingMode: domain.BillingUsageOnly, MaxOutputTokens: 4096}
	if problem := validateModelInput(&base); problem != nil {
		t.Fatalf("disabled legacy usage-only draft rejected: %+v", problem)
	}
	enabled := base
	enabled.Enabled = true
	if problem := validateModelInput(&enabled); problem == nil {
		t.Fatal("new usage-only publication allowed")
	}
	for _, field := range []string{"input", "output", "cached", "cache_write", "cost_input", "cost_output", "cost_cached", "cost_cache_write"} {
		t.Run("usage_only_"+field, func(t *testing.T) {
			m := base
			rates := map[string]*int64{"input": &m.InputRate, "output": &m.OutputRate, "cached": &m.CachedRate, "cache_write": &m.CacheWriteRate, "cost_input": &m.CostInputRate, "cost_output": &m.CostOutputRate, "cost_cached": &m.CostCachedRate, "cost_cache_write": &m.CostCacheWriteRate}
			*rates[field] = 1
			if problem := validateModelInput(&m); problem == nil || problem.Code != "invalid_price" {
				t.Fatal("usage-only model accepted a nonzero rate")
			}
		})
	}
	for _, mode := range []string{"", domain.BillingMetered} {
		m := base
		m.BillingMode = mode
		m.Enabled = true
		if problem := validateModelInput(&m); problem == nil || problem.Code != "invalid_price" || m.BillingMode != domain.BillingMetered {
			t.Fatal("missing or metered mode bypassed required rates")
		}
		m.InputRate, m.OutputRate, m.CostInputRate, m.CostOutputRate = 1, 1, 1, 1
		if problem := validateModelInput(&m); problem != nil || m.BillingMode != domain.BillingMetered {
			t.Fatal("priced metered model was not normalized and accepted")
		}
		m.Enabled, m.InputRate = false, 0
		if problem := validateModelInput(&m); problem != nil {
			t.Fatal("incomplete metered draft rejected")
		}
	}
	for _, mode := range []string{"free", "usage-only", "METERED", " usage_only "} {
		m := base
		m.BillingMode = mode
		if problem := validateModelInput(&m); problem == nil || problem.Code != "invalid_billing_mode" {
			t.Fatal("unknown billing mode accepted")
		}
	}
	for _, cap := range []int{0, -1, 65537} {
		m := base
		m.MaxOutputTokens = cap
		if problem := validateModelInput(&m); problem == nil || problem.Code != "invalid_model" {
			t.Fatal("usage-only mode bypassed output cap")
		}
	}
	priced := base
	priced.BillingMode, priced.Enabled, priced.InputRate = domain.BillingMetered, false, 1000000001
	if problem := validateModelInput(&priced); problem == nil || problem.Code != "invalid_price" {
		t.Fatal("draft bypassed public price upper bound")
	}
}

func TestImageModelInputDerivesKindAndRates(t *testing.T) {
	m := domain.Model{ID: "image", Name: "GPT Image 2", Provider: "openai", UpstreamModel: "gpt-image-2-2026-04-21", Enabled: true, MaxOutputTokens: 1, Kind: "",
		InputRate: 5_000_000, ImageInputRate: 8_000_000, ImageOutputRate: 30_000_000, CostInputRate: 5_000_000, CostImageInputRate: 8_000_000, CostImageOutputRate: 30_000_000}
	if problem := validateModelInput(&m); problem != nil || !m.IsImage() {
		t.Fatalf("image model rejected or not marked: %+v %q", problem, m.Kind)
	}
	m.ImageOutputRate = 0
	if problem := validateModelInput(&m); problem == nil || problem.Code != "invalid_price" {
		t.Fatal("enabled image model without an image output rate accepted")
	}
	text := domain.Model{ID: "text", Name: "Text", Provider: "openai", UpstreamModel: "gpt-5.5", Kind: domain.ModelKindImage, MaxOutputTokens: 100, ImageOutputRate: 9}
	if problem := validateModelInput(&text); problem != nil || text.IsImage() || text.ImageOutputRate != 0 {
		t.Fatalf("client kind or image rate kept on a text model: %+v %+v", problem, text)
	}
}

// DeepSeek models may hold up to their effective output limit, 393,216 or a
// raised output limit; other models keep 65,536 and none of DeepSeek's fields.
func TestAdminDeepSeekModelInputBounds(t *testing.T) {
	base := domain.Model{ID: "flash", Name: "DeepSeek Flash", Provider: "deepseek", UpstreamModel: "deepseek-flash", MaxOutputTokens: 393216}
	m := base
	if problem := validateModelInput(&m); problem != nil {
		t.Fatalf("DeepSeek model at 393,216: %+v", problem)
	}
	for name, tc := range map[string]struct {
		change  func(*domain.Model)
		code    string
		message string
	}{
		"above the limit":  {func(m *domain.Model) { m.MaxOutputTokens = 393217 }, "invalid_model", "Enter a model ID, provider and an output cap between 1 and 393,216."},
		"zero cap":         {func(m *domain.Model) { m.MaxOutputTokens = 0 }, "invalid_model", "Enter a model ID, provider and an output cap between 1 and 393,216."},
		"above raised":     {func(m *domain.Model) { m.OutputLimit, m.MaxOutputTokens = 1000000, 1000001 }, "invalid_model", "Enter a model ID, provider and an output cap between 1 and 1,000,000."},
		"limit too large":  {func(m *domain.Model) { m.OutputLimit = 1000001 }, "invalid_model", "Enter an upstream output limit between 0 and 1,000,000 tokens."},
		"other upstream":   {func(m *domain.Model) { m.UpstreamModel = "gpt-5" }, "invalid_model", "DeepSeek models need an upstream model ID that starts with deepseek-."},
		"vendor name":      {func(m *domain.Model) { m.Name = "ChatGPT clone" }, "model_vendor_name_mismatch", "A model ID must not name another vendor's model."},
		"long context":     {func(m *domain.Model) { m.LongContext = &domain.LongContext{AboveInputTokens: 1} }, "invalid_price", "DeepSeek models have no long context price."},
		"repeated input":   {func(m *domain.Model) { m.InputModalities = []string{"image", "image"} }, "invalid_model", "Input modalities can be text and image, each once."},
		"thinking enabled": {func(m *domain.Model) { m.DefaultThinking = "enabled" }, "invalid_model", `Set the default thinking mode to "disabled", or leave it empty.`},
	} {
		m := base
		tc.change(&m)
		if problem := validateModelInput(&m); problem == nil || problem.Code != tc.code || problem.Message != tc.message {
			t.Fatalf("%s: %+v", name, problem)
		}
	}
	raised := base
	raised.OutputLimit, raised.MaxOutputTokens, raised.ContextWindow, raised.InputModalities, raised.DefaultThinking = 1000000, 1000000, 2000000, []string{"text", "image"}, "disabled"
	if problem := validateModelInput(&raised); problem != nil {
		t.Fatalf("raised DeepSeek limits: %+v", problem)
	}
	for _, change := range []func(*domain.Model){
		func(m *domain.Model) { m.OutputLimit = 1 },
		func(m *domain.Model) { m.ContextWindow = 1 },
		func(m *domain.Model) { m.InputModalities = []string{"text"} },
		func(m *domain.Model) { m.DefaultThinking = "disabled" },
	} {
		m := domain.Model{ID: "gpt", Name: "GPT", Provider: "openai", UpstreamModel: "gpt-5", MaxOutputTokens: 100}
		change(&m)
		if problem := validateModelInput(&m); problem == nil || problem.Code != "invalid_model" {
			t.Fatalf("OpenAI model with a DeepSeek field: %+v", m)
		}
	}
	if got := formatTokens(393216); got != "393,216" {
		t.Fatalf("formatTokens %q", got)
	}
}
