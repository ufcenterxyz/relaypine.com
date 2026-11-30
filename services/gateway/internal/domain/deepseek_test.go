package domain

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestDeepSeekModelID(t *testing.T) {
	longest := "deepseek-a" + strings.Repeat("b", 62)
	for _, id := range []string{"deepseek-flash", "deepseek-v4-pro", "deepseek-chat", "deepseek-reasoner", "deepseek-v4.1-flash", "deepseek-0", longest} {
		if !DeepSeekModelID(id) {
			t.Errorf("%q is not a DeepSeek model ID", id)
		}
	}
	for _, id := range []string{"", "deepseek", "deepseek-", "deepseek--flash", "deepseek-.flash", "deepseek-Flash", "DeepSeek-flash", "deepseek_flash",
		"deepseek-flash\n", " deepseek-flash", "deepseek-flash/beta", "deepseek-flash:free", "deepseek/deepseek-flash", "claude-opus-5-5", "gpt-6.1-terra", longest + "c"} {
		if DeepSeekModelID(id) {
			t.Errorf("%q is a DeepSeek model ID", id)
		}
	}
}

func TestDeepSeekHost(t *testing.T) {
	// Any port, an empty one included, any case and one trailing dot.
	for _, base := range []string{"https://api.deepseek.com", "https://API.DeepSeek.COM", "https://Api.Deepseek.Com/anthropic", "https://api.deepseek.com.", "https://api.deepseek.com/anthropic",
		"https://api.deepseek.com/v1/", "https://api.deepseek.com:443", "https://api.deepseek.com:", "https://api.deepseek.com:/v1", "https://api.deepseek.com:8443",
		"http://api.deepseek.com:8443/v1", "https://api.deepseek.com.:443/x", "https://API.DEEPSEEK.COM.:8443", "//api.deepseek.com"} {
		if !DeepSeekHost(base) {
			t.Errorf("%q is not DeepSeek's host", base)
		}
	}
	for _, base := range []string{"", "api.deepseek.com", "https://api.deepseek.com.evil", "https://api.deepseek.com..", "https://api-deepseek.com", "https://xapi.deepseek.com",
		"https://deepseek.com", "https://platform.deepseek.com", "https://evil.com/api.deepseek.com", "https://api.deepseek.com@evil.com", "https://evil.com#api.deepseek.com",
		"https://api.deepseek.com%2E", "https://api%2Edeepseek.com", "https://api.openai.com"} {
		if DeepSeekHost(base) {
			t.Errorf("%q is DeepSeek's host", base)
		}
	}
}

func TestOfficialEndpointRecognisesOnlyCanonicalOrigins(t *testing.T) {
	for _, c := range []struct {
		protocol, base string
		want           bool
	}{
		{"openai", "https://api.openai.com", true}, {"openai", "https://api.openai.com/", true}, {"openai", "https://API.OPENAI.COM/v1", true},
		{"openai", "https://api.openai.com:443/v1/", true}, {"anthropic", "https://api.anthropic.com", true}, {"anthropic", "https://api.anthropic.com/v1", true},
		{"openai", "http://api.openai.com", false}, {"openai", "https://api.openai.com:8443", false}, {"openai", "https://user@api.openai.com", false},
		{"openai", "https://api.openai.com?x=1", false}, {"openai", "https://api.openai.com#v1", false}, {"openai", "https://api.openai.com/beta", false},
		{"openai", "https://api.openai.com/%2Fv1", false}, {"openai", "https://api.openai.com/v1%2F", false}, {"anthropic", "https://api.openai.com", false},
		{"openai", "https://api.anthropic.com", false}, {"deepseek", "https://api.deepseek.com", false}, {"openai", "https://api.deepseek.com", false}, {"", "https://api.openai.com", false},
	} {
		if got := OfficialEndpoint(c.protocol, c.base); got != c.want {
			t.Errorf("OfficialEndpoint(%q, %q) = %v", c.protocol, c.base, got)
		}
	}
}

func TestOfficialVendor(t *testing.T) {
	backup := Endpoint{ID: BackupEndpointID("openrouter"), Role: RoleBackup, Vendor: "openrouter", BaseURL: "https://openrouter.ai/api/v1"}
	for _, c := range []struct {
		e    Endpoint
		want string
	}{
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com"}, "openai"},
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com/v1"}, "openai"},
		{Endpoint{Provider: "anthropic", BaseURL: "https://api.anthropic.com"}, "anthropic"},
		// A DeepSeek endpoint is official whatever its stored address: its
		// addresses are constants (Target).
		{Endpoint{Provider: "deepseek", BaseURL: "https://api.deepseek.com"}, "deepseek"},
		{Endpoint{Provider: "deepseek", BaseURL: "https://elsewhere.example"}, "deepseek"},
		{Endpoint{Provider: "openai", BaseURL: "http://api.openai.com"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com:8443"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://user@api.openai.com"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com/v1?x=1"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com/v1#x"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com/beta"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com/%2Fv1"}, ""},
		{Endpoint{Provider: "anthropic", BaseURL: "https://api.openai.com"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://api.deepseek.com"}, ""},
		{Endpoint{Provider: "anthropic", BaseURL: "https://api.deepseek.com/anthropic"}, ""},
		{Endpoint{Provider: "openai", BaseURL: "https://compatible.example/v1"}, ""},
		{backup, ""},
		{Endpoint{Role: RoleBackup, Vendor: "openrouter", Provider: "deepseek"}, ""},
	} {
		if got := c.e.OfficialVendor(); got != c.want {
			t.Errorf("OfficialVendor(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
}

func TestIsDeepSeekRoute(t *testing.T) {
	for _, c := range []struct {
		e    Endpoint
		want bool
	}{
		{Endpoint{Provider: "deepseek", BaseURL: "https://api.deepseek.com"}, true},
		{Endpoint{Provider: "openai", BaseURL: "https://api.deepseek.com"}, true},
		{Endpoint{Provider: "openai", BaseURL: "https://api.deepseek.com/v1"}, true},
		{Endpoint{Provider: "anthropic", BaseURL: "https://API.DEEPSEEK.COM./anthropic"}, true},
		{Endpoint{Provider: "openai", BaseURL: "http://api.deepseek.com:8080"}, true},
		{Endpoint{Provider: "openai", BaseURL: "https://api.openai.com"}, false},
		{Endpoint{Provider: "anthropic", BaseURL: "https://api.anthropic.com"}, false},
		{Endpoint{Provider: "openai", BaseURL: "https://api.deepseek.com.evil"}, false},
		{Endpoint{Role: RoleBackup, Vendor: "openrouter", BaseURL: "https://api.deepseek.com"}, false},
		{Endpoint{Role: RoleBackup, Vendor: "openrouter", Provider: "deepseek"}, false},
	} {
		if got := c.e.IsDeepSeekRoute(); got != c.want {
			t.Errorf("IsDeepSeekRoute(%+v) = %v", c.e, got)
		}
	}
}

func TestModelProtocols(t *testing.T) {
	ds := Model{Provider: "deepseek"}
	for protocol, want := range map[string]bool{"openai": true, "anthropic": true, "deepseek": false, "": false, "OpenAI": false} {
		if ds.Serves(protocol) != want {
			t.Errorf("DeepSeek model serves %q: %v", protocol, !want)
		}
	}
	if !slices.Equal(ds.ProtocolsServed(), []string{"openai", "anthropic"}) {
		t.Errorf("DeepSeek protocols %v", ds.ProtocolsServed())
	}
	for _, provider := range []string{"openai", "anthropic"} {
		m := Model{Provider: provider}
		if !m.Serves(provider) || m.Serves("deepseek") || m.Serves("") || m.IsDeepSeek() || !slices.Equal(m.ProtocolsServed(), []string{provider}) {
			t.Errorf("%s model: serves own %v, protocols %v", provider, m.Serves(provider), m.ProtocolsServed())
		}
	}
	if (Model{Provider: "openai"}).Serves("anthropic") || (Model{Provider: "anthropic"}).Serves("openai") {
		t.Error("an OpenAI or Anthropic model serves the other protocol")
	}
	none := Model{}
	if none.Serves("") || none.Serves("openai") || none.ProtocolsServed() != nil {
		t.Error("a model without a provider is served")
	}
}

func TestAcceptsImages(t *testing.T) {
	for _, c := range []struct {
		m    Model
		want bool
	}{
		{Model{Provider: "openai"}, true},
		{Model{Provider: "anthropic"}, true},
		{Model{Provider: "deepseek", InputModalities: []string{"text", "image"}}, true},
		{Model{Provider: "deepseek", InputModalities: []string{"image"}}, true},
		{Model{Provider: "deepseek", InputModalities: []string{"text"}}, false},
		// An unknown modality list means text only for DeepSeek.
		{Model{Provider: "deepseek"}, false},
		{Model{Provider: "deepseek", InputModalities: []string{"Image", "images"}}, false},
	} {
		if got := c.m.AcceptsImages(); got != c.want {
			t.Errorf("AcceptsImages(%v %v) = %v", c.m.Provider, c.m.InputModalities, got)
		}
	}
}

func TestEffectiveOutputLimitAndHoldContextWindow(t *testing.T) {
	for _, c := range []struct {
		m    Model
		want int
	}{
		{Model{Provider: "deepseek", MaxOutputTokens: 8192}, 393216},
		// An edit can raise DeepSeek's hold ceiling, never lower it.
		{Model{Provider: "deepseek", OutputLimit: 1000, MaxOutputTokens: 1000}, 393216},
		{Model{Provider: "deepseek", OutputLimit: 500000}, 500000},
		{Model{Provider: "openai", MaxOutputTokens: 4096}, 4096},
		{Model{Provider: "openai", OutputLimit: 128000, MaxOutputTokens: 4096}, 128000},
		{Model{Provider: "anthropic", MaxOutputTokens: 65536}, 65536},
	} {
		if got := c.m.EffectiveOutputLimit(); got != c.want {
			t.Errorf("EffectiveOutputLimit(%+v) = %d, want %d", c.m, got, c.want)
		}
	}
	for _, c := range []struct {
		m    Model
		want int64
	}{
		{Model{Provider: "deepseek"}, 0},
		{Model{Provider: "deepseek", ContextWindow: 1000}, 1048576},
		{Model{Provider: "deepseek", ContextWindow: 1048576}, 1048576},
		{Model{Provider: "deepseek", ContextWindow: 2000000}, 2000000},
		{Model{Provider: "openai", ContextWindow: 2000000}, 0},
	} {
		if got := c.m.HoldContextWindow(); got != c.want {
			t.Errorf("HoldContextWindow(%+v) = %d, want %d", c.m, got, c.want)
		}
	}
}

func TestRefVendor(t *testing.T) {
	if RefVendor(Model{Provider: "openai"}) != "" {
		t.Error("a manually priced model has a reference vendor")
	}
	if RefVendor(Model{Provider: "deepseek", PricingReference: &PriceReference{Provider: "deepseek"}}) != "deepseek" {
		t.Error("the reference's own vendor is not used")
	}
	if RefVendor(Model{Provider: "anthropic", PricingReference: &PriceReference{}}) != "anthropic" {
		t.Error("a reference without a provider does not fall back to the model's")
	}
}

func TestDeepSeekPresetAddressing(t *testing.T) {
	// The stored address and mode are never used.
	e := Endpoint{ID: DeepSeekEndpointID, Provider: "deepseek", BaseURL: "https://elsewhere.example", AuthMode: "x-api-key"}
	if !e.Serves("openai") || !e.Serves("anthropic") || e.Serves("deepseek") || e.Serves("") {
		t.Fatal("a DeepSeek endpoint does not serve exactly both protocols")
	}
	if base, mode := e.Target("openai"); base != "https://api.deepseek.com" || mode != "bearer" {
		t.Fatalf("OpenAI format at %q %q", base, mode)
	}
	if base, mode := e.Target("anthropic"); base != "https://api.deepseek.com/anthropic" || mode != "bearer" {
		t.Fatalf("Anthropic format at %q %q", base, mode)
	}
	if base, mode := e.Target("deepseek"); base != "" || mode != "" {
		t.Fatalf("unknown protocol at %q %q", base, mode)
	}
	// Other endpoints keep their addressing.
	official := Endpoint{Provider: "anthropic", BaseURL: "https://api.anthropic.com", AuthMode: "x-api-key"}
	if base, mode := official.Target("anthropic"); base != official.BaseURL || mode != "x-api-key" || !official.Serves("anthropic") || official.Serves("openai") {
		t.Fatalf("primary endpoint addressing changed: %q %q", base, mode)
	}
	for _, vendor := range BackupVendors() {
		b := Endpoint{Role: RoleBackup, Vendor: vendor.ID}
		if !b.Serves("openai") || !b.Serves("anthropic") {
			t.Fatalf("%s backup protocols changed", vendor.ID)
		}
		if base, mode := b.Target("anthropic"); base != vendor.AnthropicBaseURL || mode != vendor.AnthropicAuthMode {
			t.Fatalf("%s backup Anthropic address changed", vendor.ID)
		}
		if base, mode := b.Target("openai"); base != vendor.OpenAIBaseURL || mode != "bearer" {
			t.Fatalf("%s backup OpenAI address changed", vendor.ID)
		}
	}
}

// todayRoutable is the routing predicate of the release before DeepSeek
// (relay/handler.go and store Reserve at 963303a) for primary endpoints.
func todayRoutable(m Model, e Endpoint, protocol string) bool {
	if m.Provider != protocol || e.Provider != protocol {
		return false
	}
	if m.PricingReference != nil && !OfficialEndpoint(e.Provider, e.BaseURL) {
		return false
	}
	return AllowedModel(e.Models, m.ID) || AllowedModel(e.Models, m.UpstreamModel)
}

func TestRoutingMatrix(t *testing.T) {
	ref := func(vendor string) *PriceReference { return &PriceReference{Provider: vendor} }
	models := map[string]Model{
		"gpt-ref":     {ID: "gpt", Provider: "openai", UpstreamModel: "gpt-6.1-terra", PricingReference: ref("openai")},
		"claude-ref":  {ID: "claude", Provider: "anthropic", UpstreamModel: "claude-opus-5-5", PricingReference: ref("anthropic")},
		"old-ref":     {ID: "old", Provider: "openai", UpstreamModel: "gpt-5.4", PricingReference: ref("")},
		"gpt-manual":  {ID: "gpt-m", Provider: "openai", UpstreamModel: "gpt-6.1-terra"},
		"claude-man":  {ID: "claude-m", Provider: "anthropic", UpstreamModel: "claude-opus-5-5"},
		"ds-ref":      {ID: "ds", Provider: "deepseek", UpstreamModel: "deepseek-v4-pro", PricingReference: ref("deepseek")},
		"ds-manual":   {ID: "ds-m", Provider: "deepseek", UpstreamModel: "deepseek-flash"},
		"legacy-chat": {ID: "legacy-chat", Provider: "openai", UpstreamModel: "deepseek-chat"},
		"legacy-anth": {ID: "legacy-anth", Provider: "anthropic", UpstreamModel: "deepseek-flash"},
	}
	endpoints := map[string]Endpoint{
		"openai-official":    {ID: "openai-official", Provider: "openai", BaseURL: "https://api.openai.com"},
		"anthropic-official": {ID: "anthropic-official", Provider: "anthropic", BaseURL: "https://api.anthropic.com"},
		"deepseek-official":  {ID: DeepSeekEndpointID, Provider: "deepseek", BaseURL: DeepSeekOpenAIBase},
		"legacy-openai":      {ID: "legacy-openai", Provider: "openai", BaseURL: "https://api.deepseek.com"},
		"legacy-anthropic":   {ID: "legacy-anthropic", Provider: "anthropic", BaseURL: "https://api.deepseek.com/anthropic"},
		"compat-openai":      {ID: "compat-openai", Provider: "openai", BaseURL: "https://compatible.example/v1"},
		"compat-anthropic":   {ID: "compat-anthropic", Provider: "anthropic", BaseURL: "https://compatible.example/anthropic"},
		"backup":             {ID: BackupEndpointID("openrouter"), Role: RoleBackup, Vendor: "openrouter", BaseURL: "https://openrouter.ai/api/v1"},
	}
	// The only intended changes for OpenAI and Anthropic models on OpenAI- and
	// Anthropic-provider endpoints. Each must refuse at least one route that
	// today's predicate allows.
	deviations := []struct {
		name    string
		applies func(Model, Endpoint) bool
		changed int
	}{
		{name: "a legacy endpoint at DeepSeek's host with a non-deepseek-* upstream ID", applies: func(m Model, e Endpoint) bool {
			return DeepSeekHost(e.BaseURL) && !DeepSeekModelID(m.UpstreamModel)
		}},
		{name: "a deepseek-* upstream ID on OpenAI's or Anthropic's official endpoint", applies: func(m Model, e Endpoint) bool {
			return OfficialEndpoint(e.Provider, e.BaseURL) && DeepSeekModelID(m.UpstreamModel)
		}},
	}
	checked, unchanged := 0, 0
	for mName, m := range models {
		for eName, base := range endpoints {
			for _, protocol := range []string{"openai", "anthropic"} {
				for _, list := range [][]string{nil, {}, {"*"}, {m.ID}, {m.UpstreamModel}, {"other"}} {
					e := base
					e.Models = list
					got := Routable(m, e, protocol)
					checked++
					admits := AllowedModel(e.Models, m.ID) || AllowedModel(e.Models, m.UpstreamModel)
					var want bool
					rule := "today's predicate"
					switch {
					case e.IsBackup():
						rule = "backups are never routable here"
					case m.IsDeepSeek():
						rule, want = "DeepSeek models only on DeepSeek endpoints", e.Provider == "deepseek" && admits
					case e.Provider == "deepseek":
						rule = "DeepSeek endpoints carry only DeepSeek models"
					default:
						want = todayRoutable(m, e, protocol)
						matched := false
						for i := range deviations {
							if deviations[i].applies(m, e) {
								rule, matched = deviations[i].name, true
								if want {
									deviations[i].changed++
								}
								want = false
								break
							}
						}
						if !matched {
							unchanged++
						}
					}
					if got != want {
						t.Errorf("Routable(%s, %s, %s, %v) = %v, want %v (%s)", mName, eName, protocol, list, got, want, rule)
					}
				}
			}
		}
	}
	if checked != 9*8*2*6 || unchanged == 0 {
		t.Fatalf("matrix covered %d routes, %d unchanged", checked, unchanged)
	}
	for _, d := range deviations {
		if d.changed == 0 {
			t.Errorf("no route changed for the intended deviation: %s", d.name)
		}
	}
	// Named cases, independent of the rule above.
	for _, c := range []struct {
		model, endpoint, protocol string
		want                      bool
	}{
		{"gpt-ref", "openai-official", "openai", true},
		{"gpt-ref", "compat-openai", "openai", false},
		{"gpt-ref", "deepseek-official", "openai", false},
		{"gpt-ref", "legacy-openai", "openai", false},
		{"claude-ref", "anthropic-official", "anthropic", true},
		{"claude-ref", "deepseek-official", "anthropic", false},
		{"old-ref", "openai-official", "openai", true},
		{"old-ref", "compat-openai", "openai", false},
		{"gpt-manual", "compat-openai", "openai", true},
		{"claude-man", "compat-anthropic", "anthropic", true},
		// Replay M: DeepSeek would answer for a Claude-priced model.
		{"claude-man", "legacy-anthropic", "anthropic", false},
		{"gpt-manual", "legacy-openai", "openai", false},
		{"ds-ref", "deepseek-official", "openai", true},
		{"ds-ref", "deepseek-official", "anthropic", true},
		{"ds-manual", "deepseek-official", "anthropic", true},
		{"ds-ref", "openai-official", "openai", false},
		{"ds-ref", "anthropic-official", "anthropic", false},
		{"ds-ref", "legacy-openai", "openai", false},
		{"ds-manual", "compat-openai", "openai", false},
		{"ds-ref", "backup", "openai", false},
		{"legacy-chat", "legacy-openai", "openai", true},
		{"legacy-chat", "legacy-anthropic", "anthropic", false},
		{"legacy-anth", "legacy-anthropic", "anthropic", true},
		{"legacy-chat", "openai-official", "openai", false},
		{"legacy-anth", "anthropic-official", "anthropic", false},
		{"legacy-chat", "compat-openai", "openai", true},
		{"legacy-chat", "deepseek-official", "openai", false},
	} {
		if got := Routable(models[c.model], endpoints[c.endpoint], c.protocol); got != c.want {
			t.Errorf("Routable(%s, %s, %s) = %v", c.model, c.endpoint, c.protocol, got)
		}
	}
	// A DeepSeek model needs a deepseek-* upstream ID and no other vendor's
	// reference price, and the allowlist still applies.
	ds, preset := models["ds-ref"], endpoints["deepseek-official"]
	for name, change := range map[string]func(*Model, *Endpoint){
		"claude upstream":    func(m *Model, e *Endpoint) { m.UpstreamModel = "claude-opus-5-5" },
		"openai reference":   func(m *Model, e *Endpoint) { m.PricingReference = ref("openai") },
		"other allowlist":    func(m *Model, e *Endpoint) { e.Models = []string{"deepseek-flash"} },
		"unknown protocol":   func(m *Model, e *Endpoint) {},
		"endpoint as backup": func(m *Model, e *Endpoint) { e.Role, e.Vendor = RoleBackup, "openrouter" },
	} {
		m, e := ds, preset
		protocol := "openai"
		if name == "unknown protocol" {
			protocol = "deepseek"
		}
		change(&m, &e)
		if Routable(m, e, protocol) {
			t.Errorf("%s: routable", name)
		}
	}
	if !Routable(Model{ID: "ds", Provider: "deepseek", UpstreamModel: "deepseek-v4-pro", PricingReference: &PriceReference{}}, preset, "anthropic") {
		t.Error("a DeepSeek reference without a provider is refused")
	}
}

func TestReferenceEligible(t *testing.T) {
	gpt := Model{ID: "gpt", Provider: "openai", UpstreamModel: "gpt-6.1-terra"}
	claude := Model{ID: "claude", Provider: "anthropic", UpstreamModel: "claude-opus-5-5"}
	ds := Model{ID: "ds", Provider: "deepseek", UpstreamModel: "deepseek-v4-pro"}
	openai := Endpoint{Provider: "openai", BaseURL: "https://api.openai.com", Enabled: true}
	anthropic := Endpoint{Provider: "anthropic", BaseURL: "https://api.anthropic.com/v1", Enabled: true}
	deepseek := Endpoint{Provider: "deepseek", BaseURL: DeepSeekOpenAIBase, Enabled: true}
	with := func(e Endpoint, change func(*Endpoint)) Endpoint { change(&e); return e }
	for _, c := range []struct {
		name string
		m    Model
		e    Endpoint
		want bool
	}{
		{"openai official", gpt, openai, true},
		{"anthropic official", claude, anthropic, true},
		{"deepseek official", ds, deepseek, true},
		{"allowlist by ID", gpt, with(openai, func(e *Endpoint) { e.Models = []string{"gpt"} }), true},
		{"allowlist by upstream", ds, with(deepseek, func(e *Endpoint) { e.Models = []string{"deepseek-v4-pro"} }), true},
		// Unlike the preview before DeepSeek, "*" admits every model, as routing does.
		{"allowlist star", gpt, with(openai, func(e *Endpoint) { e.Models = []string{"*"} }), true},
		{"other allowlist", ds, with(deepseek, func(e *Endpoint) { e.Models = []string{"deepseek-flash"} }), false},
		{"disabled", gpt, with(openai, func(e *Endpoint) { e.Enabled = false }), false},
		{"compatible host", gpt, with(openai, func(e *Endpoint) { e.BaseURL = "https://compatible.example/v1" }), false},
		{"other vendor", gpt, anthropic, false},
		{"deepseek on openai", ds, openai, false},
		{"openai on deepseek", gpt, deepseek, false},
		{"legacy deepseek host", ds, Endpoint{Provider: "openai", BaseURL: "https://api.deepseek.com", Enabled: true}, false},
		{"legacy host for openai", gpt, Endpoint{Provider: "openai", BaseURL: "https://api.deepseek.com", Enabled: true}, false},
		{"backup", gpt, Endpoint{Role: RoleBackup, Vendor: "openrouter", Enabled: true}, false},
	} {
		if got := ReferenceEligible(c.m, c.e); got != c.want {
			t.Errorf("%s: ReferenceEligible = %v", c.name, got)
		}
	}
}

func TestDeepSeekUserID(t *testing.T) {
	key := []byte("relaypine-test-identity-key")
	shape := regexp.MustCompile(`^rp_[0-9a-f]{40}$`)
	// Known answers from an independent HMAC-SHA256 implementation.
	for _, c := range []struct{ tenant, project, client, want string }{
		{"ten_1", "prj_1", "user@example.com", "rp_594d9a687878dd0fddd43d98e3628ac66d107682"},
		{"ten_1", "prj_1", "", "rp_2cf21848f31a516cfb752d27e8e073c75eb8e69a"},
		{"a", "bc", "", "rp_0c89cc15245fd5bfeae64b8849196d60f655a741"},
		{"ab", "c", "", "rp_a5979bbe0ab90352f5eaf5ca72a2b1c8cbb36694"},
	} {
		got := DeepSeekUserID(key, c.tenant, c.project, c.client)
		if got != c.want || len(got) != 43 || !shape.MatchString(got) {
			t.Errorf("DeepSeekUserID(%q, %q, %q) = %q", c.tenant, c.project, c.client, got)
		}
	}
	base := DeepSeekUserID(key, "ten_1", "prj_1", "u")
	if DeepSeekUserID(key, "ten_1", "prj_1", "u") != base {
		t.Fatal("not deterministic")
	}
	for name, other := range map[string]string{
		"tenant":  DeepSeekUserID(key, "ten_2", "prj_1", "u"),
		"project": DeepSeekUserID(key, "ten_1", "prj_2", "u"),
		"client":  DeepSeekUserID(key, "ten_1", "prj_1", "v"),
		"key":     DeepSeekUserID([]byte("another-key"), "ten_1", "prj_1", "u"),
		"shifted": DeepSeekUserID(key, "ten_1prj_1", "", "u"),
	} {
		if other == base {
			t.Errorf("changing the %s keeps the ID", name)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("an empty key did not panic")
		}
	}()
	DeepSeekUserID(nil, "ten_1", "prj_1", "u")
}

func TestVendorNamedID(t *testing.T) {
	for _, s := range []string{"claude-opus-5-5", "Claude Opus 5.5", "CLAUDE", "anthropic/claude", "Anthropic", "gpt-6.1-terra", "GPT-5", "gpt", "chatgpt-4o-latest",
		"ChatGPT", "codex-mini", "Codex", "o1", "o3-mini", "O4", "o9x", "  claude-sonnet"} {
		if !VendorNamedID(s) {
			t.Errorf("%q does not name another vendor's model", s)
		}
	}
	for _, s := range []string{"", "deepseek-flash", "DeepSeek-V4-Pro", "deepseek-chat", "o", "omni", "open-model", "my-claude", "flash-gpt", "gp", "cod", "x-o1"} {
		if VendorNamedID(s) {
			t.Errorf("%q names another vendor's model", s)
		}
	}
}

func TestDefaultThinking(t *testing.T) {
	alias := Model{Provider: "deepseek", UpstreamModel: "deepseek-flash", DefaultThinking: DefaultThinkingDisabled}
	if !alias.ThinkingOffByDefault() || CheckDefaultThinking(alias) != nil {
		t.Fatal("a DeepSeek model with thinking off by default is refused")
	}
	for _, m := range []Model{{Provider: "deepseek"}, {Provider: "openai"}} {
		if m.ThinkingOffByDefault() || CheckDefaultThinking(m) != nil {
			t.Fatalf("%s model without a default thinking mode", m.Provider)
		}
	}
	for _, m := range []Model{
		{Provider: "openai", DefaultThinking: DefaultThinkingDisabled},
		{Provider: "anthropic", DefaultThinking: DefaultThinkingDisabled},
		{Provider: "deepseek", DefaultThinking: "enabled"},
		{Provider: "deepseek", DefaultThinking: "Disabled"},
		{Provider: "deepseek", DefaultThinking: " disabled"},
	} {
		if CheckDefaultThinking(m) == nil {
			t.Errorf("accepted %s model with default_thinking %q", m.Provider, m.DefaultThinking)
		}
		if m.Provider != "deepseek" && m.ThinkingOffByDefault() {
			t.Errorf("%s model runs with thinking off", m.Provider)
		}
	}
}
