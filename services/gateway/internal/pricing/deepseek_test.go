package pricing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"relaypine.com/gateway/internal/domain"
)

// deepSeekSectionHash is the sha256 of the model table section of the page
// fetched on 2026-11-30 (testdata/deepseek.md, whole file d4b1ee69…).
const deepSeekSectionHash = "dd289f2af44c7a6d3dde50bf4fabea53a898362d73140dc5bc21840d949d440f"

// changeDeepSeekRow rewrites the cells of every table row whose leading cells
// are match; change returns nil to delete the row.
func changeDeepSeekRow(t *testing.T, doc string, match []string, change func([]string) []string) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	out := []string{}
	changed := false
	for _, line := range lines {
		c := cells(line)
		if len(c) >= len(match) && slices.Equal(c[:len(match)], match) {
			changed = true
			c = change(append([]string(nil), c...))
			if c == nil {
				continue
			}
			line = "| " + strings.Join(c, " | ") + " |"
		}
		out = append(out, line)
	}
	if !changed {
		t.Fatalf("no row %q", match)
	}
	return strings.Join(out, "\n")
}

// setCell returns a change that sets one cell.
func setCell(index int, value string) func([]string) []string {
	return func(c []string) []string { c[index] = value; return c }
}

func deepSeekRates(t *testing.T, doc string) map[string]Rate {
	t.Helper()
	rates, err := Parse("deepseek", doc, time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return rates
}

// The page's two models at the §4.2 rates: standard rates at the peak prices
// (cache writes at the cache-miss price), off-peak rates at exactly half.
func TestDeepSeekOfficialPrices(t *testing.T) {
	checked := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	rates := deepSeekRates(t, fixture(t, "deepseek"))
	if len(rates) != 2 {
		t.Fatalf("%d DeepSeek models", len(rates))
	}
	for _, tc := range []struct {
		id                    string
		in, out, cache, write int64
		off                   OffPeakRate
		modalities            []string
	}{
		{"deepseek-flash", 300_000, 1_200_000, 6_000, 300_000, OffPeakRate{150_000, 600_000, 3_000, 150_000}, []string{"text", "image"}},
		{"deepseek-v4-pro", 1_320_000, 3_960_000, 44_000, 1_320_000, OffPeakRate{660_000, 1_980_000, 22_000, 660_000}, []string{"text"}},
	} {
		r := rates[tc.id]
		if r.Input != tc.in || r.Output != tc.out || r.Cached != tc.cache || r.CacheWrite != tc.write || r.CacheWrite != r.Input || r.OffPeak == nil || *r.OffPeak != tc.off || r.Note != "" {
			t.Fatalf("%s rate %+v off-peak %+v", tc.id, r, r.OffPeak)
		}
		if r.Long != nil || r.Flex != nil || r.Image || r.ContextWindow != 1_048_576 || r.OutputLimit != 393_216 || !slices.Equal(r.InputModalities, tc.modalities) {
			t.Fatalf("%s limits %+v", tc.id, r)
		}
		want := domain.PriceReference{Provider: "deepseek", Model: tc.id, SourceURL: DeepSeekURL, SourceName: "DeepSeek official reference", CheckedAt: checked,
			Hash: deepSeekSectionHash, Scope: "standard_text", MaxInputTokens: 1_048_576, AllPromptLengths: true}
		if r.Reference != want {
			t.Fatalf("%s reference %+v", tc.id, r.Reference)
		}
	}
	// The hash covers the model table only: a change elsewhere on the page
	// keeps it, a change inside it does not.
	doc := fixture(t, "deepseek")
	if r := deepSeekRates(t, strings.Replace(doc, "Per 1,000 pages", "Per 1,000 PDF pages", 1))["deepseek-flash"]; r.Reference.Hash != deepSeekSectionHash {
		t.Fatal("a change outside the model table changed the hash")
	}
	if r := deepSeekRates(t, strings.Replace(doc, "DeepSeek-V4-Pro-0813", "DeepSeek-V4-Pro-0901", 1))["deepseek-flash"]; r.Reference.Hash == deepSeekSectionHash {
		t.Fatal("a change inside the model table kept the hash")
	}
}

// Any shape the parser does not know fails DeepSeek's source, so existing
// prices stay as they are.
func TestDeepSeekChangedTableFailsClosed(t *testing.T) {
	doc := fixture(t, "deepseek")
	peakOutput := []string{"PRICING(2)", "1M OUTPUT TOKENS", "PEAK"}
	offMiss := []string{"PRICING(2)", "1M INPUT TOKENS / (CACHE MISS)", "OFF-PEAK"}
	peakMiss := []string{"PRICING(2)", "1M INPUT TOKENS / (CACHE MISS)", "PEAK"}
	header := []string{"MODEL", "MODEL", "MODEL"}
	row := func(cells ...string) string { return "| " + strings.Join(cells, " | ") + " |" }
	// insertAfter adds a table row after the first row whose leading cells
	// are match.
	insertAfter := func(match []string, line string) string {
		lines := strings.Split(doc, "\n")
		for i, l := range lines {
			if c := cells(l); len(c) >= len(match) && slices.Equal(c[:len(match)], match) {
				return strings.Join(slices.Insert(lines, i+1, line), "\n")
			}
		}
		t.Fatalf("no row %q", match)
		return ""
	}
	for name, changed := range map[string]string{
		"missing section":      strings.Replace(doc, "## Model Details", "## Model Overview", 1),
		"missing boundary":     strings.Replace(doc, "## Search & Fetch API Pricing", "## Search Pricing", 1),
		"changed header":       changeDeepSeekRow(t, doc, header, setCell(1, "NAME")),
		"bad model ID":         changeDeepSeekRow(t, doc, header, setCell(4, "DeepSeek-V5")),
		"duplicate model ID":   changeDeepSeekRow(t, doc, header, setCell(4, "deepseek-flash")),
		"missing period row":   changeDeepSeekRow(t, doc, peakOutput, func([]string) []string { return nil }),
		"duplicate period row": insertAfter(peakOutput, row("PRICING(2)", "1M OUTPUT TOKENS", "PEAK", "$1.2", "$3.96")),
		"new price kind":       changeDeepSeekRow(t, doc, peakMiss, setCell(1, "1M INPUT TOKENS / (CACHE MISS, >256K)")),
		"new period":           changeDeepSeekRow(t, doc, peakOutput, setCell(2, "NIGHT")),
		"unknown price row":    insertAfter(peakOutput, row("LONG CONTEXT", "Above 256K", "PEAK", "$2.4", "$7.92")),
		"unknown tokens row":   insertAfter(peakOutput, row("CACHE STORAGE", "1M TOKENS PER HOUR", "ANY", "free", "free")),
		"unknown yuan row":     insertAfter(peakOutput, row("CNY PRICE", "Output", "PEAK", "￥8", "￥24")),
		// Rows the parser ignores still fail on a price or a token count.
		"price in thinking row": changeDeepSeekRow(t, doc, []string{"THINKING MODE"}, setCell(4, "$9 per 1M TOKENS")),
		"price in version row":  changeDeepSeekRow(t, doc, []string{"MODEL VERSION"}, setCell(3, "$1")),
		"off-peak not half":     changeDeepSeekRow(t, doc, offMiss, setCell(3, "$0.14")),
		"cache hit above miss":  changeDeepSeekRow(t, changeDeepSeekRow(t, doc, []string{"PRICING(2)", "1M INPUT TOKENS / (CACHE HIT)", "PEAK"}, setCell(3, "$0.4")), []string{"PRICING(2)", "1M INPUT TOKENS / (CACHE HIT)", "OFF-PEAK"}, setCell(3, "$0.2")),
		"yuan price":            changeDeepSeekRow(t, doc, peakMiss, setCell(3, "¥2")),
		"changed OpenAI base":   changeDeepSeekRow(t, doc, []string{"BASE URL (OpenAI Format)"}, setCell(4, "<https://api.deepseek.com/v2>")),
		"changed Anthropic URL": changeDeepSeekRow(t, doc, []string{"BASE URL (Anthropic Format)"}, setCell(4, "<https://api.deepseek.com/claude>")),
		"changed context":       changeDeepSeekRow(t, doc, []string{"CONTEXT LENGTH"}, setCell(3, "2M")),
		"changed max output":    changeDeepSeekRow(t, doc, []string{"MAX OUTPUT"}, setCell(4, "MAXIMUM: 512K")),
		"missing context row":   changeDeepSeekRow(t, doc, []string{"CONTEXT LENGTH"}, func([]string) []string { return nil }),
		"short row":             changeDeepSeekRow(t, doc, []string{"MODEL VERSION"}, func(c []string) []string { return c[:4] }),
		"zero price":            changeDeepSeekRow(t, doc, peakOutput, setCell(3, "$0")),
	} {
		if changed == doc {
			t.Fatalf("%s: fixture unchanged", name)
		}
		if rates, err := Parse("deepseek", changed, time.Now()); err == nil {
			t.Fatalf("%s: accepted %d rates", name, len(rates))
		}
	}
	// An off-peak price above its peak price fails under any footnote.
	changed := strings.Replace(doc, "06:00 - 10:00 UTC", "06:00 - 11:00 UTC", 1)
	if _, err := Parse("deepseek", changeDeepSeekRow(t, changed, offMiss, setCell(3, "$0.31")), time.Now()); err == nil {
		t.Fatal("accepted an off-peak price above its peak price")
	}
}

// A changed schedule footnote keeps the peak prices, which every hold uses,
// and drops only the off-peak prices, with a note for the preview.
func TestDeepSeekChangedScheduleDropsOnlyOffPeakPrices(t *testing.T) {
	// Without the schedule, off-peak prices need not be half.
	doc := changeDeepSeekRow(t, fixture(t, "deepseek"), []string{"PRICING(2)", "1M INPUT TOKENS / (CACHE MISS)", "OFF-PEAK"}, setCell(3, "$0.2"))
	if _, err := Parse("deepseek", doc, time.Now()); err == nil {
		t.Fatal("an off-peak price that is not half was accepted under the schedule")
	}
	for name, changed := range map[string]string{
		"changed hours":     strings.Replace(doc, "06:00 - 10:00 UTC", "06:00 - 11:00 UTC", 1),
		"changed holidays":  strings.Replace(doc, "including weekends and Chinese public holidays in full.", "including weekends.", 1),
		"missing footnote":  strings.Replace(doc, "(2) Off-peak rates", "Off-peak rates", 1),
		"repeated footnote": strings.Replace(doc, "(3) For more details", "(2) "+deepSeekSchedule+"\n\n(3) For more details", 1),
		"unmarked rows":     strings.ReplaceAll(doc, "| PRICING(2) ", "| PRICING "),
		"mixed marks":       changeDeepSeekRow(t, doc, []string{"PRICING(2)", "1M OUTPUT TOKENS", "PEAK"}, setCell(0, "PRICING(3)")),
	} {
		if changed == doc {
			t.Fatalf("%s: fixture unchanged", name)
		}
		rates := deepSeekRates(t, changed)
		for id, r := range rates {
			if r.OffPeak != nil || r.Note != DeepSeekScheduleChanged || r.Input == 0 || r.Output == 0 {
				t.Fatalf("%s: %s rate %+v", name, id, r)
			}
		}
		if r := rates["deepseek-flash"]; r.Input != 300_000 || r.Output != 1_200_000 || r.Cached != 6_000 {
			t.Fatalf("%s: peak prices changed %+v", name, r)
		}
	}
}

// Image input follows the Vision feature row: exactly "✓" accepts images, and
// anything else, or no such row, means text only, which is not an error.
func TestDeepSeekVisionRowDecidesImageInput(t *testing.T) {
	doc := fixture(t, "deepseek")
	vision := []string{"FEATURES", "[Vision](https://api-docs.deepseek.com/guides/vision.md)"}
	for name, changed := range map[string]string{
		"missing row":   changeDeepSeekRow(t, doc, vision, func([]string) []string { return nil }),
		"other text":    changeDeepSeekRow(t, doc, vision, setCell(3, "Supported")),
		"repeated row":  strings.Replace(doc, "| FEATURES                    | [Json Output]", "| FEATURES | [Vision](x) | [Vision](x) | ✓ | ✓ |\n| FEATURES                    | [Json Output]", 1),
		"renamed label": changeDeepSeekRow(t, doc, vision, setCell(1, "[Image input](https://api-docs.deepseek.com/guides/vision.md)")),
	} {
		if changed == doc {
			t.Fatalf("%s: fixture unchanged", name)
		}
		for id, r := range deepSeekRates(t, changed) {
			if !slices.Equal(r.InputModalities, []string{"text"}) {
				t.Fatalf("%s: %s modalities %v", name, id, r.InputModalities)
			}
		}
	}
}

// Applying a DeepSeek reference sets the peak prices as the standard sales and
// cost rates, the off-peak price under DeepSeek's schedule, and the page's
// limits, never lowering a model's own. Other vendors' references drop any
// off-peak price and leave the limits alone.
func TestApplyDeepSeekReference(t *testing.T) {
	rates := deepSeekRates(t, fixture(t, "deepseek"))
	base := domain.Model{ID: "flash", Name: "DeepSeek Flash", Provider: "deepseek", UpstreamModel: "deepseek-flash", MaxOutputTokens: 65536, Enabled: true,
		LongContext: &domain.LongContext{AboveInputTokens: 1}, Flex: &domain.FlexPrice{InputRate: 1}, DefaultThinking: "disabled"}
	m := ApplyRate(base, rates["deepseek-flash"])
	if m.InputRate != 300_000 || m.CostInputRate != 300_000 || m.CachedRate != 6_000 || m.CostCachedRate != 6_000 || m.CacheWriteRate != 300_000 || m.CostCacheWriteRate != 300_000 || m.OutputRate != 1_200_000 || m.CostOutputRate != 1_200_000 {
		t.Fatalf("standard rates %+v", m)
	}
	want := domain.OffPeakPrice{Schedule: domain.OffPeakScheduleDeepSeek, InputRate: 150_000, OutputRate: 600_000, CachedRate: 3_000, CacheWriteRate: 150_000,
		CostInputRate: 150_000, CostOutputRate: 600_000, CostCachedRate: 3_000, CostCacheWriteRate: 150_000}
	if m.OffPeak == nil || *m.OffPeak != want || m.LongContext != nil || m.Flex != nil || m.BillingMode != domain.BillingMetered {
		t.Fatalf("off-peak %+v long %+v flex %+v", m.OffPeak, m.LongContext, m.Flex)
	}
	if m.ContextWindow != 1_048_576 || m.OutputLimit != 393_216 || !slices.Equal(m.InputModalities, []string{"text", "image"}) || m.DefaultThinking != "disabled" || m.MaxOutputTokens != 65536 {
		t.Fatalf("limits %+v", m)
	}
	if err := domain.CheckOffPeak(m); err != nil || !HasRates(m) {
		t.Fatalf("applied price is invalid: %v", err)
	}
	raised := base
	raised.ContextWindow, raised.OutputLimit = 2_000_000, 500_000
	if m := ApplyRate(raised, rates["deepseek-flash"]); m.ContextWindow != 2_000_000 || m.OutputLimit != 500_000 {
		t.Fatalf("the page lowered a model's limits: %+v", m)
	}
	// A changed schedule applies the peak prices without an off-peak price.
	changed := deepSeekRates(t, strings.Replace(fixture(t, "deepseek"), "06:00 - 10:00 UTC", "06:00 - 11:00 UTC", 1))
	if m := ApplyRate(m, changed["deepseek-flash"]); m.OffPeak != nil || m.InputRate != 300_000 || m.PricingReference.Provider != "deepseek" {
		t.Fatalf("changed schedule applied %+v", m)
	}
	openai, err := Parse("openai", fixture(t, "openai"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	other := domain.Model{ID: "gpt", Provider: "openai", UpstreamModel: "gpt-6.1-sol", OffPeak: offPeakPointer(want), ContextWindow: 5, OutputLimit: 7, InputModalities: []string{"text"}}
	if m := ApplyRate(other, openai["gpt-6.1-sol"]); m.OffPeak != nil || m.ContextWindow != 5 || m.OutputLimit != 7 || !slices.Equal(m.InputModalities, []string{"text"}) {
		t.Fatalf("OpenAI reference kept an off-peak price or changed limits: %+v", m)
	}
}

func offPeakPointer(o domain.OffPeakPrice) *domain.OffPeakPrice { return &o }

// DeepSeek's page is fetched as Markdown without credentials or redirects,
// only when a DeepSeek model needs it; a vendor without a source is never
// fetched.
func TestFetchDeepSeekPrices(t *testing.T) {
	doc := fixture(t, "deepseek")
	var requested []string
	client := sourceClient()
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requested = append(requested, r.URL.String())
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Accept") != "text/markdown" {
			t.Error("unexpected price page request headers")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(doc)), Header: http.Header{}}, nil
	})
	c := FetchWithClient(context.Background(), []string{"deepseek", "mistral"}, client)
	if !slices.Equal(requested, []string{DeepSeekURL + ".md"}) || len(c.Sources) != 1 || c.Sources[0].Provider != "deepseek" || c.Sources[0].URL != DeepSeekURL || c.Sources[0].Error != "" {
		t.Fatalf("requests %v sources %+v", requested, c.Sources)
	}
	if r, ok := c.Match("deepseek", "deepseek-v4-pro"); !ok || r.Input != 1_320_000 {
		t.Fatalf("DeepSeek price missing: %+v", r)
	}
	// The HTML address redirects; a redirect fails the source.
	requested = nil
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requested = append(requested, r.URL.String())
		return &http.Response{StatusCode: 302, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{"Location": {"/quick_start/pricing/"}}}, nil
	})
	c = FetchWithClient(context.Background(), []string{"deepseek"}, client)
	if len(requested) != 1 || len(c.Rates) != 0 || len(c.Sources) != 1 || c.Sources[0].Error == "" {
		t.Fatalf("redirect followed or accepted: %v %+v", requested, c.Sources)
	}
	requested = nil
	if c = FetchWithClient(context.Background(), []string{"mistral", "other"}, client); len(requested) != 0 || len(c.Sources) != 0 {
		t.Fatalf("fetched a vendor without a source: %v", requested)
	}
}

func catalogOf(t *testing.T, providers ...string) Catalog {
	t.Helper()
	c := Catalog{Rates: map[string]Rate{}}
	for _, provider := range providers {
		rates, err := Parse(provider, fixture(t, provider), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for id, r := range rates {
			c.Rates[provider+":"+id] = r
		}
		c.Sources = append(c.Sources, Source{Provider: provider})
	}
	return c
}

// A price is matched by the model's own vendor and exact upstream ID, so no
// model takes another vendor's price.
func TestDeepSeekPricesMatchOnlyDeepSeekModels(t *testing.T) {
	c := catalogOf(t, "anthropic", "openai", "deepseek")
	for _, pair := range [][2]string{{"deepseek", "claude-opus-5-5"}, {"deepseek", "gpt-6.1-sol"}, {"anthropic", "deepseek-flash"}, {"openai", "deepseek-flash"}, {"deepseek", "deepseek-chat"}, {"deepseek", "deepseek-v4-flash"}} {
		if _, ok := c.Match(pair[0], pair[1]); ok {
			t.Fatalf("matched %v", pair)
		}
	}
	if _, ok := c.Match("deepseek", "deepseek-flash"); !ok {
		t.Fatal("DeepSeek price not matched")
	}
}

// DeepSeek models are eligible for DeepSeek's reference only through an
// enabled DeepSeek endpoint; OpenAI's endpoint gives them nothing, and OpenAI
// models are priced exactly as before. A source error marks only its own
// vendor's models.
func TestDeepSeekPreviewEligibility(t *testing.T) {
	c := catalogOf(t, "openai", "deepseek")
	openaiOfficial := domain.Endpoint{ID: "openai-official", Provider: "openai", BaseURL: "https://api.openai.com", Enabled: true}
	deepseekOfficial := domain.Endpoint{ID: "deepseek-official", Provider: "deepseek", BaseURL: domain.DeepSeekOpenAIBase, Enabled: true}
	flash := domain.Model{ID: "flash", Name: "Flash", Provider: "deepseek", UpstreamModel: "deepseek-flash", MaxOutputTokens: 65536, Version: 3}
	gpt := domain.Model{ID: "gpt", Name: "GPT", Provider: "openai", UpstreamModel: "gpt-6.1-sol", MaxOutputTokens: 1000, Version: 1}
	manual := domain.Model{ID: "manual", Name: "Manual", Provider: "openai", UpstreamModel: "deepseek-flash", MaxOutputTokens: 1000, Version: 1}
	items := func(endpoints ...domain.Endpoint) []Item {
		return Build(c, []domain.Model{flash, gpt, manual}, endpoints, "update").Items
	}
	got := items(openaiOfficial, deepseekOfficial)
	if got[0].Status != "matched" || got[0].After.OffPeak == nil || got[0].After.PricingReference.Provider != "deepseek" || got[0].SourceURL != DeepSeekURL || got[0].ReferenceModel != "deepseek-flash" || got[0].Reason != "" {
		t.Fatalf("DeepSeek model %+v", got[0])
	}
	if got[1].Status != "matched" || got[1].After.InputRate != 2_000_000 || got[1].After.OffPeak != nil {
		t.Fatalf("OpenAI model %+v", got[1])
	}
	if got[2].Status != "unmatched" || got[2].After.Enabled || got[2].After.PricingReference != nil {
		t.Fatalf("OpenAI model with a DeepSeek upstream took a price: %+v", got[2])
	}
	for name, endpoints := range map[string][]domain.Endpoint{
		"OpenAI only":       {openaiOfficial},
		"DeepSeek disabled": {openaiOfficial, {ID: "deepseek-official", Provider: "deepseek", BaseURL: domain.DeepSeekOpenAIBase}},
		"other allowlist":   {{ID: "deepseek-official", Provider: "deepseek", BaseURL: domain.DeepSeekOpenAIBase, Enabled: true, Models: []string{"deepseek-v4-pro"}}},
		"legacy host":       {{ID: "legacy", Provider: "openai", BaseURL: "https://api.deepseek.com", Enabled: true}},
		"backup":            {{ID: "backup-openrouter", Role: domain.RoleBackup, Vendor: "openrouter", Enabled: true}},
	} {
		if item := items(endpoints...)[0]; item.Status != "unmatched" || item.After.PricingReference != nil {
			t.Fatalf("%s: DeepSeek model priced %+v", name, item)
		}
	}
	for name, allowlist := range map[string][]string{"wildcard": {"*"}, "model ID": {"flash"}, "upstream ID": {"deepseek-flash"}} {
		e := deepseekOfficial
		e.Models = allowlist
		if item := items(e)[0]; item.Status != "matched" {
			t.Fatalf("%s allowlist: %+v", name, item)
		}
	}
	// A wildcard allowlist admits OpenAI models too, as routing does.
	wildcard := openaiOfficial
	wildcard.Models = []string{"*"}
	if item := items(wildcard)[1]; item.Status != "matched" {
		t.Fatalf("wildcard OpenAI allowlist: %+v", item)
	}
	broken := catalogOf(t, "openai")
	broken.Sources = append(broken.Sources, Source{Provider: "deepseek", Error: "Official pricing could not be verified. Existing prices were not changed."})
	got = Build(broken, []domain.Model{flash, gpt}, []domain.Endpoint{openaiOfficial, deepseekOfficial}, "update").Items
	if got[0].Status != "unmatched" || got[0].Reason != broken.Sources[1].Error || got[1].Status != "matched" {
		t.Fatalf("source error attribution %+v", got)
	}
	// A changed schedule explains the price it still matches.
	changed := Catalog{Rates: map[string]Rate{}}
	for id, r := range deepSeekRates(t, strings.Replace(fixture(t, "deepseek"), "06:00 - 10:00 UTC", "06:00 - 11:00 UTC", 1)) {
		changed.Rates["deepseek:"+id] = r
	}
	item := Build(changed, []domain.Model{flash}, []domain.Endpoint{deepseekOfficial}, "update").Items[0]
	if item.Status != "matched" || item.Reason != DeepSeekScheduleChanged || item.After.OffPeak != nil {
		t.Fatalf("changed schedule item %+v", item)
	}
}

func TestLiveDeepSeekPricingCatalog(t *testing.T) {
	if os.Getenv("PRICING_LIVE_TEST") != "1" {
		t.Skip("explicit opt-in live public source check")
	}
	c := Fetch(context.Background(), []string{"deepseek"})
	if len(c.Sources) != 1 || c.Sources[0].Error != "" {
		t.Fatalf("DeepSeek source %+v", c.Sources)
	}
	for _, tc := range []struct {
		id         string
		in, out    int64
		modalities []string
	}{{"deepseek-flash", 300_000, 1_200_000, []string{"text", "image"}}, {"deepseek-v4-pro", 1_320_000, 3_960_000, []string{"text"}}} {
		r, ok := c.Match("deepseek", tc.id)
		if !ok || r.Input != tc.in || r.Output != tc.out || r.OffPeak == nil || !slices.Equal(r.InputModalities, tc.modalities) {
			t.Fatalf("live DeepSeek price of %s %+v", tc.id, r)
		}
	}
}

type offPeakStore struct {
	models          []domain.Model
	listErr, setErr error
	state           domain.OffPeakState
	writes          []domain.OffPeakState
}

func (s *offPeakStore) ListModels(context.Context) ([]domain.Model, error) {
	return s.models, s.listErr
}
func (s *offPeakStore) DeepSeekOffPeakState(context.Context) (domain.OffPeakState, error) {
	return s.state, nil
}
func (s *offPeakStore) SetDeepSeekOffPeakState(_ context.Context, state domain.OffPeakState) error {
	if s.setErr != nil {
		return s.setErr
	}
	s.state = state
	s.writes = append(s.writes, state)
	return nil
}

func pageClient(t *testing.T, doc string, err error) *http.Client {
	t.Helper()
	client := sourceClient()
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != DeepSeekURL+".md" || r.Header.Get("Authorization") != "" {
			t.Errorf("off-peak check requested %s", r.URL)
		}
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(doc)), Header: http.Header{}}, nil
	})
	return client
}

// The runtime off-peak check suspends off-peak prices on a verified
// difference from DeepSeek's page, lifts the suspension when the page matches
// again, and changes nothing when the page cannot be fetched or read.
func TestDeepSeekOffPeakCheck(t *testing.T) {
	doc := fixture(t, "deepseek")
	rates := deepSeekRates(t, doc)
	referenced := func(id, upstream string) domain.Model {
		return ApplyRate(domain.Model{ID: id, Name: id, Provider: "deepseek", UpstreamModel: upstream, MaxOutputTokens: 65536, Enabled: true}, rates[upstream])
	}
	flash, pro := referenced("flash", "deepseek-flash"), referenced("pro", "deepseek-v4-pro")
	ctx := context.Background()
	st := &offPeakStore{models: []domain.Model{flash, pro}}
	before := time.Now().UTC()
	if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, doc, nil)); err != nil || !stored {
		t.Fatal(stored, err)
	}
	if len(st.writes) != 1 || st.state.Suspended || st.state.Reason != "" || st.state.CheckedAt.Before(before) {
		t.Fatalf("matching page verdict %+v", st.writes)
	}
	offMiss := []string{"PRICING(2)", "1M INPUT TOKENS / (CACHE MISS)", "OFF-PEAK"}
	peakMiss := []string{"PRICING(2)", "1M INPUT TOKENS / (CACHE MISS)", "PEAK"}
	gone := referenced("gone", "deepseek-flash")
	gone.PricingReference.Model = "deepseek-v3-retired"
	for _, tc := range []struct {
		name, page, reason string
		models             []domain.Model
	}{
		{"changed footnote", strings.Replace(doc, "06:00 - 10:00 UTC", "06:00 - 11:00 UTC", 1), "DeepSeek's off-peak schedule note changed.", nil},
		{"not half", changeDeepSeekRow(t, doc, offMiss, setCell(3, "$0.14")), "DeepSeek's off-peak price of deepseek-flash is no longer half its peak price.", nil},
		{"changed cell", changeDeepSeekRow(t, changeDeepSeekRow(t, doc, offMiss, setCell(4, "$0.5")), peakMiss, setCell(4, "$1")), "DeepSeek's off-peak price of deepseek-v4-pro changed.", nil},
		{"model gone", doc, "deepseek-v3-retired is no longer on DeepSeek's price page.", []domain.Model{flash, gone}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &offPeakStore{models: []domain.Model{flash, pro}}
			if tc.models != nil {
				st.models = tc.models
			}
			if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, tc.page, nil)); err != nil || !stored {
				t.Fatal(stored, err)
			}
			if len(st.writes) != 1 || !st.state.Suspended || !strings.HasPrefix(st.state.Reason, tc.reason) {
				t.Fatalf("verdict %+v", st.writes)
			}
			// A matching page lifts the suspension.
			st.models = []domain.Model{flash, pro}
			if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, doc, nil)); err != nil || !stored || st.state.Suspended || len(st.writes) != 2 {
				t.Fatalf("suspension not lifted: %+v %v %v", st.writes, stored, err)
			}
		})
	}
	// Only enabled models priced by DeepSeek's reference with an off-peak
	// price are compared; the others never suspend anything.
	disabled, manual, withoutOffPeak := gone, gone, gone
	disabled.Enabled = false
	manual.PricingReference = nil
	withoutOffPeak.OffPeak = nil
	st = &offPeakStore{models: []domain.Model{flash, disabled, manual, withoutOffPeak}}
	if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, doc, nil)); err != nil || !stored || st.state.Suspended {
		t.Fatalf("unused models suspended off-peak prices: %+v %v %v", st.state, stored, err)
	}
	// Fetch and read failures only log: the earlier verdict stays, and the
	// caller learns that nothing was stored.
	suspended := domain.OffPeakState{Suspended: true, Reason: "earlier", CheckedAt: before}
	for name, client := range map[string]*http.Client{
		"network error": pageClient(t, "", errors.New("connection refused")),
		"changed table": pageClient(t, strings.Replace(doc, "## Model Details", "## Models", 1), nil),
		"html page":     pageClient(t, "<html></html>", nil),
	} {
		st := &offPeakStore{models: []domain.Model{flash}, state: suspended}
		if stored, err := RunDeepSeekOffPeakCheck(ctx, st, client); err != nil || stored || len(st.writes) != 0 || st.state != suspended {
			t.Fatalf("%s: wrote %+v (%v %v)", name, st.writes, stored, err)
		}
	}
	// Storage failures are returned, and nothing is half-written or reported
	// as stored.
	st = &offPeakStore{listErr: errors.New("database down")}
	if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, doc, nil)); err == nil || stored || len(st.writes) != 0 {
		t.Fatal("a model read failure was not reported")
	}
	st = &offPeakStore{models: []domain.Model{flash}, setErr: errors.New("database down")}
	if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, doc, nil)); err == nil || stored {
		t.Fatal("a verdict write failure was not reported")
	}
}

// insertDeepSeekRow adds a table row after the first row whose leading cells
// are match.
func insertDeepSeekRow(t *testing.T, doc string, match []string, row ...string) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	for i, l := range lines {
		if c := cells(l); len(c) >= len(match) && slices.Equal(c[:len(match)], match) {
			return strings.Join(slices.Insert(lines, i+1, "| "+strings.Join(row, " | ")+" |"), "\n")
		}
	}
	t.Fatalf("no row %q", match)
	return ""
}

// deepSeekEndedPages are DeepSeek's price page as it could read once DeepSeek
// ends or changes its off-peak discount, built from the fixture, each with
// the substring its verdict's reason must contain. Every page keeps both
// headings, so the off-peak check reads it.
func deepSeekEndedPages(t *testing.T, doc string) map[string][2]string {
	t.Helper()
	note := "(2) " + deepSeekSchedule + "\n"
	if !strings.Contains(doc, note) {
		t.Fatal("fixture footnote not found")
	}
	// mapRows rewrites every table row of the page; change returns nil to
	// delete one.
	mapRows := func(doc string, change func([]string) []string) string {
		out := []string{}
		for _, line := range strings.Split(doc, "\n") {
			if c := cells(line); c != nil {
				if c = change(c); c == nil {
					continue
				}
				line = "| " + strings.Join(c, " | ") + " |"
			}
			out = append(out, line)
		}
		return strings.Join(out, "\n")
	}
	isOff := func(c []string) bool { return len(c) > 2 && strings.HasPrefix(c[0], "PRICING") && c[2] == "OFF-PEAK" }
	rowsGone := mapRows(doc, func(c []string) []string {
		if isOff(c) {
			return nil
		}
		return c
	})
	dashed := mapRows(doc, func(c []string) []string {
		if isOff(c) {
			c[3], c[4] = "-", "-"
		}
		return c
	})
	ended := "(2) Off-peak pricing ended on 1 January 2027."
	start, end := strings.Index(doc, deepSeekSectionStart)+len(deepSeekSectionStart), strings.Index(doc, deepSeekSectionEnd)
	offOutput := []string{"PRICING(2)", "1M OUTPUT TOKENS", "OFF-PEAK"}
	peakOutput := []string{"PRICING(2)", "1M OUTPUT TOKENS", "PEAK"}
	return map[string][2]string{
		// The skeptic's pages of review round 1 (finding R5).
		"OFF-PEAK rows removed, footnote kept":  {rowsGone, "DeepSeek's price table has no OFF-PEAK row for 1M OUTPUT TOKENS."},
		"OFF-PEAK rows and footnote removed":    {strings.ReplaceAll(strings.Replace(rowsGone, note, "", 1), "| PRICING(2) |", "| PRICING |"), "DeepSeek's off-peak schedule note changed."},
		"OFF-PEAK prices dashed, footnote kept": {dashed, "DeepSeek's OFF-PEAK price of deepseek-flash for 1M INPUT TOKENS / (CACHE HIT) cannot be read."},
		"OFF-PEAK prices dashed, footnote reworded": {strings.Replace(dashed, "(2) "+deepSeekSchedule[:len("Off-peak rates are half of the peak rates.")], ended, 1),
			"DeepSeek's OFF-PEAK price of deepseek-v4-pro for 1M OUTPUT TOKENS cannot be read."},
		"one price per kind, period cell repeats the kind": {mapRows(strings.Replace(doc, note, "", 1), func(c []string) []string {
			if isOff(c) {
				return nil
			}
			if strings.HasPrefix(c[0], "PRICING") {
				c[0], c[2] = "PRICING", c[1]
			}
			return c
		}), "DeepSeek's price table has a PRICING row the gateway does not read."},
		"period column dropped from the table": {mapRows(strings.Replace(doc, note, "", 1), func(c []string) []string {
			if len(c) < 4 {
				return c
			}
			if strings.HasPrefix(c[0], "PRICING") {
				c[0] = "PRICING"
			}
			return append(c[:2:2], c[3:]...)
		}), "DeepSeek's price page no longer has the model table the gateway reads."},
		// The peak price an off-peak price is half of.
		"PEAK row removed":      {changeDeepSeekRow(t, doc, peakOutput, func([]string) []string { return nil }), "DeepSeek's price table has no PEAK row for 1M OUTPUT TOKENS."},
		"PEAK price in yuan":    {changeDeepSeekRow(t, doc, peakOutput, setCell(3, "￥8")), "DeepSeek's PEAK price of deepseek-flash for 1M OUTPUT TOKENS cannot be read."},
		"OFF-PEAK price absent": {changeDeepSeekRow(t, doc, offOutput, setCell(4, "")), "DeepSeek's OFF-PEAK price of deepseek-v4-pro for 1M OUTPUT TOKENS cannot be read."},
		"short OFF-PEAK row":    {changeDeepSeekRow(t, doc, offOutput, func(c []string) []string { return c[:4] }), "DeepSeek's price table has a PRICING row the gateway does not read."},
		"repeated OFF-PEAK row": {insertDeepSeekRow(t, doc, offOutput, "PRICING(2)", "1M OUTPUT TOKENS", "OFF-PEAK", "$0.6", "$1.98"), "DeepSeek's price table repeats its OFF-PEAK row for 1M OUTPUT TOKENS."},
		"new PRICING tier": {insertDeepSeekRow(t, doc, offOutput, "PRICING(2)", "1M OUTPUT TOKENS / (>256K)", "OFF-PEAK", "$1.2", "$3.96"),
			"DeepSeek's price table has a PRICING row the gateway does not read."},
		// The headings remain but the table is not between them.
		"model table removed": {doc[:start] + "\n\nPrices are shown in the console.\n\n" + doc[end:], "DeepSeek's price page no longer has the model table the gateway reads."},
		"headings in reverse order": {strings.Replace(strings.Replace(doc, deepSeekSectionEnd, "## Search & Fetch prices", 1), deepSeekSectionStart, deepSeekSectionEnd+"\n\nSee below.\n\n"+deepSeekSectionStart, 1),
			"DeepSeek's price page no longer has the model table the gateway reads."},
	}
}

// A page that still has both of DeepSeek's headings is read, even when it no
// longer matches the table the price preview reads: losing an off-peak or a
// peak price, its row, the schedule or the table suspends off-peak prices,
// and any other change is checked as usual and stored with a fresh time.
func TestDeepSeekOffPeakCheckSuspendsWhenThePageDropsOffPeakPrices(t *testing.T) {
	doc := fixture(t, "deepseek")
	rates := deepSeekRates(t, doc)
	referenced := func(id, upstream string) domain.Model {
		return ApplyRate(domain.Model{ID: id, Name: id, Provider: "deepseek", UpstreamModel: upstream, MaxOutputTokens: 65536, Enabled: true}, rates[upstream])
	}
	flash, pro := referenced("flash", "deepseek-flash"), referenced("pro", "deepseek-v4-pro")
	ctx := context.Background()
	for name, page := range deepSeekEndedPages(t, doc) {
		t.Run(name, func(t *testing.T) {
			if page[0] == doc || !strings.Contains(page[0], deepSeekSectionStart) || !strings.Contains(page[0], deepSeekSectionEnd) {
				t.Fatal("page not changed as intended")
			}
			// The discount was live: the previous check matched.
			st := &offPeakStore{models: []domain.Model{flash, pro}}
			if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, doc, nil)); err != nil || !stored || len(st.writes) != 1 || st.state.Suspended {
				t.Fatalf("baseline %+v %v %v", st.writes, stored, err)
			}
			before := st.state.CheckedAt
			if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, page[0], nil)); err != nil || !stored {
				t.Fatal(stored, err)
			}
			if len(st.writes) != 2 || !st.state.Suspended || !strings.Contains(st.state.Reason, page[1]) || len(st.state.Reason) > maxOffPeakReason || st.state.CheckedAt.Before(before) {
				t.Fatalf("verdict %+v, want suspended with %q", st.writes, page[1])
			}
		})
	}
	// Changes that keep every off-peak fact store a verdict that is not
	// suspended, with a fresh time, although the price preview refuses the
	// page.
	for name, page := range map[string]string{
		"unchanged page":      doc,
		"changed max output":  changeDeepSeekRow(t, doc, []string{"MAX OUTPUT"}, setCell(4, "MAXIMUM: 512K")),
		"unknown model row":   insertDeepSeekRow(t, doc, []string{"MAX OUTPUT"}, "RATE LIMIT", "RATE LIMIT", "RATE LIMIT", "1M tokens per minute", "1M tokens per minute"),
		"changed concurrency": changeDeepSeekRow(t, doc, []string{"Concurrency Limit(3)"}, setCell(4, "800")),
	} {
		st := &offPeakStore{models: []domain.Model{flash, pro}, state: domain.OffPeakState{Suspended: true, Reason: "earlier", CheckedAt: time.Now().UTC().Add(-time.Hour)}}
		before := time.Now().UTC()
		if stored, err := RunDeepSeekOffPeakCheck(ctx, st, pageClient(t, page, nil)); err != nil || !stored {
			t.Fatal(stored, err)
		}
		if len(st.writes) != 1 || st.state.Suspended || st.state.Reason != "" || st.state.CheckedAt.Before(before) {
			t.Fatalf("%s: verdict %+v", name, st.writes)
		}
	}
	// A page without both headings, or that is not a 200 within 1 MiB, is not
	// read: the verdict stays as it was.
	suspended := domain.OffPeakState{Suspended: true, Reason: "earlier", CheckedAt: time.Now().UTC().Add(-time.Hour)}
	for name, client := range map[string]*http.Client{
		"missing boundary heading": pageClient(t, strings.Replace(doc, deepSeekSectionEnd, "## Search Pricing", 1), nil),
		"maintenance page":         pageClient(t, "# Down for maintenance\n\nPrices: $0.3 per 1M tokens.", nil),
		"server error":             statusClient(t, 503, doc),
		"oversized page":           pageClient(t, doc+strings.Repeat(" ", 1<<20), nil),
	} {
		st := &offPeakStore{models: []domain.Model{flash, pro}, state: suspended}
		if stored, err := RunDeepSeekOffPeakCheck(ctx, st, client); err != nil || stored || len(st.writes) != 0 || st.state != suspended {
			t.Fatalf("%s: wrote %+v (%v %v)", name, st.writes, stored, err)
		}
	}
}

// statusClient answers the off-peak check's request with an HTTP status.
func statusClient(t *testing.T, status int, doc string) *http.Client {
	t.Helper()
	client := sourceClient()
	client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(doc)), Header: http.Header{}}, nil
	})
	return client
}

func TestOffPeakReasonFitsTheStore(t *testing.T) {
	reasons := []string{}
	for i := 0; i < 100; i++ {
		reasons = append(reasons, "deepseek-model-with-a-long-name-é is no longer on DeepSeek's price page.")
	}
	reason := offPeakReason(reasons)
	if len(reason) > maxOffPeakReason || !strings.HasPrefix(reason, reasons[0]) || !utf8.ValidString(reason) {
		t.Fatalf("reason of %d bytes", len(reason))
	}
}
