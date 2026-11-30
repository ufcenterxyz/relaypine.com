package pricing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"relaypine.com/gateway/internal/domain"
)

// DeepSeekURL is DeepSeek's official price page. Its Markdown copy, at this
// address plus ".md", is served without a redirect; the HTML address
// redirects, and redirects are refused.
const DeepSeekURL = "https://api-docs.deepseek.com/quick_start/pricing"

// DeepSeek's page lists its models in one transposed table, a column per
// model and a row per fact. Only the table between these headings is read.
const (
	deepSeekSectionStart = "## Model Details"
	deepSeekSectionEnd   = "## Search & Fetch API Pricing"
)

// deepSeekSchedule is the footnote of the PRICING rows whose schedule the
// gateway bills off-peak (domain.OffPeakScheduleDeepSeek). Any other wording
// keeps the peak prices and drops the off-peak ones.
const deepSeekSchedule = "Off-peak rates are half of the peak rates. Peak hours are 01:00 - 04:00 and 06:00 - 10:00 UTC, Monday through Friday, excluding Chinese public holidays. All other hours are off-peak, including weekends and Chinese public holidays in full."

// DeepSeekScheduleChanged is the price preview's reason for a DeepSeek price
// without off-peak rates.
const DeepSeekScheduleChanged = "DeepSeek's off-peak schedule changed; off-peak rates are not applied."

// The cells every model column must carry exactly: DeepSeek's two fixed
// addresses, which its endpoints use, and the context and output limits
// that bound holds.
const (
	deepSeekOpenAIBaseCell    = "<https://api.deepseek.com>"
	deepSeekAnthropicBaseCell = "<https://api.deepseek.com/anthropic>"
	deepSeekContextCell       = "1M"
	deepSeekMaxOutputCell     = "MAXIMUM: 384K"
)

// The price kinds of the PRICING rows, in the order of deepSeekPrices.
const (
	deepSeekHit = iota
	deepSeekMiss
	deepSeekOutput
)

var deepSeekKinds = map[string]int{"1M INPUT TOKENS / (CACHE HIT)": deepSeekHit, "1M INPUT TOKENS / (CACHE MISS)": deepSeekMiss, "1M OUTPUT TOKENS": deepSeekOutput}

var (
	// deepSeekMark is a footnote mark such as "(2)" ending a cell.
	deepSeekMark = regexp.MustCompile(`\(([0-9]+)\)$`)
	deepSeekLink = regexp.MustCompile(`^\[([^\]]*)\]\([^)]*\)$`)
	// deepSeekPriceLike finds a price, a currency or a token count in a row the
	// parser does not know, such as a new price tier.
	deepSeekPriceLike = regexp.MustCompile(`(?i)[$¥￥]|tokens`)
)

// deepSeekPrices are one model's prices in micro-USD per million tokens:
// cache hit, cache miss and output, at peak and off-peak.
type deepSeekPrices struct {
	peak, off [3]int64
	// seen records which price of each period was read.
	seenPeak, seenOff [3]bool
}

// deepSeekPage is DeepSeek's price table as read from its page.
type deepSeekPage struct {
	hash   string
	models []string
	prices map[string]*deepSeekPrices
	vision map[string]bool
	// schedule reports that the PRICING rows' footnote is exactly
	// deepSeekSchedule.
	schedule bool
}

// complete reports that every peak and off-peak price was read.
func (p *deepSeekPrices) complete() bool {
	return p.seenPeak == [3]bool{true, true, true} && p.seenOff == [3]bool{true, true, true}
}

// deepSeekCell strips a trailing footnote mark, returning the cell and the mark.
func deepSeekCell(cell string) (string, string) {
	if m := deepSeekMark.FindStringSubmatchIndex(cell); m != nil {
		return strings.TrimSpace(cell[:m[0]]), cell[m[2]:m[3]]
	}
	return cell, ""
}

// deepSeekHeader reads the model IDs of the table's header row,
// MODEL|MODEL|MODEL|<id>..., each a DeepSeek model ID named once.
func deepSeekHeader(c []string) ([]string, error) {
	label, _ := deepSeekCell(c[0])
	if strings.ToUpper(label) != "MODEL" || len(c) < 4 || c[1] != "MODEL" || c[2] != "MODEL" {
		return nil, errors.New("changed DeepSeek model header")
	}
	models := []string{}
	for _, cell := range c[3:] {
		id, _ := deepSeekCell(cell)
		if !domain.DeepSeekModelID(id) || slices.Contains(models, id) {
			return nil, fmt.Errorf("unrecognized DeepSeek model column %q", cell)
		}
		models = append(models, id)
	}
	return models, nil
}

// deepSeekScheduleNoted reports that the PRICING rows, all marked with the
// same footnote mark (marks holds every row's mark), have DeepSeek's
// schedule as that footnote, stated once in the section.
func deepSeekScheduleNoted(section string, marks map[string]bool) bool {
	if len(marks) != 1 || marks[""] {
		return false
	}
	var mark string
	for mark = range marks {
	}
	var notes []string
	for _, line := range strings.Split(section, "\n") {
		if note, ok := strings.CutPrefix(strings.TrimSpace(line), "("+mark+")"); ok {
			notes = append(notes, strings.TrimSpace(note))
		}
	}
	return len(notes) == 1 && notes[0] == deepSeekSchedule
}

// readDeepSeekPage reads the model table of DeepSeek's price page. It fails on
// any shape it does not know: a missing heading, model column or required
// row; a cell that differs from DeepSeek's fixed addresses or limits; a price
// that is not in US dollars; a PRICING row other than the six it reads; and an
// unknown row carrying a price, a currency or a token count. It does not judge
// the prices against each other.
func readDeepSeekPage(document string) (deepSeekPage, error) {
	page := deepSeekPage{prices: map[string]*deepSeekPrices{}, vision: map[string]bool{}}
	a := strings.Index(document, deepSeekSectionStart)
	if a < 0 {
		return page, errors.New("missing DeepSeek model details section")
	}
	section := document[a+len(deepSeekSectionStart):]
	b := strings.Index(section, deepSeekSectionEnd)
	if b < 0 {
		return page, errors.New("missing DeepSeek model details boundary")
	}
	section = section[:b]
	sum := sha256.Sum256([]byte(section))
	page.hash = hex.EncodeToString(sum[:])
	required := map[string]string{
		"BASE URL (OPENAI FORMAT)":    deepSeekOpenAIBaseCell,
		"BASE URL (ANTHROPIC FORMAT)": deepSeekAnthropicBaseCell,
		"CONTEXT LENGTH":              deepSeekContextCell,
		"MAX OUTPUT":                  deepSeekMaxOutputCell,
	}
	found := map[string]bool{}
	marks := map[string]bool{}
	visionRows := 0
	var vision []string
	for _, line := range strings.Split(section, "\n") {
		c := cells(line)
		if len(c) == 0 || strings.HasPrefix(c[0], "-") || strings.HasPrefix(c[0], ":") {
			continue
		}
		label, mark := deepSeekCell(c[0])
		label = strings.ToUpper(label)
		if page.models == nil {
			models, err := deepSeekHeader(c)
			if err != nil {
				return page, err
			}
			page.models = models
			for _, id := range models {
				page.prices[id] = &deepSeekPrices{}
			}
			continue
		}
		if len(c) != 3+len(page.models) {
			return page, errors.New("changed DeepSeek price table")
		}
		values := c[3:]
		if want, ok := required[label]; ok {
			if found[label] {
				return page, fmt.Errorf("repeated DeepSeek %s row", label)
			}
			found[label] = true
			for i, v := range values {
				if v != want {
					return page, fmt.Errorf("changed DeepSeek %s of %s", label, page.models[i])
				}
			}
			continue
		}
		switch label {
		case "MODEL":
			return page, errors.New("repeated DeepSeek model header")
		case "PRICING":
			kind, ok := deepSeekKinds[c[1]]
			if !ok || c[2] != "PEAK" && c[2] != "OFF-PEAK" {
				return page, fmt.Errorf("unrecognized DeepSeek price row %q %q", c[1], c[2])
			}
			marks[mark] = true
			for i, v := range values {
				price, err := price(v, false)
				if err != nil {
					return page, fmt.Errorf("invalid DeepSeek price of %s: %w", page.models[i], err)
				}
				p := page.prices[page.models[i]]
				seen, prices := &p.seenPeak, &p.peak
				if c[2] == "OFF-PEAK" {
					seen, prices = &p.seenOff, &p.off
				}
				if seen[kind] {
					return page, errors.New("ambiguous DeepSeek price")
				}
				seen[kind], prices[kind] = true, price
			}
		case "FEATURES":
			feature := c[1]
			if link := deepSeekLink.FindStringSubmatch(feature); link != nil {
				feature = link[1]
			}
			if feature == "Vision" {
				visionRows++
				vision = values
			}
		case "CONCURRENCY LIMIT":
			// DeepSeek's per-account concurrency, which the parser ignores.
		default:
			// Any other row, such as MODEL VERSION or THINKING MODE, is
			// ignored unless it carries a price, a currency or a token count.
			for _, cell := range c {
				if deepSeekPriceLike.MatchString(cell) {
					return page, fmt.Errorf("unrecognized DeepSeek price row %q", c[0])
				}
			}
		}
	}
	if len(page.models) == 0 {
		return page, errors.New("missing DeepSeek model table")
	}
	for label := range required {
		if !found[label] {
			return page, fmt.Errorf("missing DeepSeek %s row", label)
		}
	}
	for _, id := range page.models {
		if !page.prices[id].complete() {
			return page, fmt.Errorf("incomplete DeepSeek price of %s", id)
		}
	}
	// A Vision feature row decides image input. Without exactly one, every
	// model is read as text only.
	for i, id := range page.models {
		page.vision[id] = visionRows == 1 && vision[i] == "✓"
	}
	// The schedule is DeepSeek's footnote to the PRICING rows, all marked
	// with the same footnote, and stated once.
	page.schedule = deepSeekScheduleNoted(section, marks)
	return page, nil
}

// deepSeekNoTable is the off-peak check's reason for a page without the
// model table it reads.
const deepSeekNoTable = "DeepSeek's price page no longer has the model table the gateway reads."

// deepSeekOffPeakSection returns the model table section of a page for the
// off-peak check, and whether the check reads the page at all: only a page
// with both of DeepSeek's headings is DeepSeek's price page. When the
// boundary heading does not follow the section heading, the page has no
// table where the gateway reads it, and the section is empty.
func deepSeekOffPeakSection(document string) (string, bool) {
	a := strings.Index(document, deepSeekSectionStart)
	if a < 0 || !strings.Contains(document, deepSeekSectionEnd) {
		return "", false
	}
	section, _, found := strings.Cut(document[a+len(deepSeekSectionStart):], deepSeekSectionEnd)
	if !found {
		return "", true
	}
	return section, true
}

// readDeepSeekOffPeak reads what the off-peak check verifies on DeepSeek's
// model table: the model columns, the six PRICING rows and their schedule
// footnote. Unlike readDeepSeekPage it reads past every other row, changed or
// unknown. Instead of failing, it returns each way the PRICING rows differ
// from the six it reads: a row missing, repeated or not one of the six, or a
// price it cannot read. A section whose first row is not the model header has
// no models.
func readDeepSeekOffPeak(section string) (deepSeekPage, []string) {
	page := deepSeekPage{prices: map[string]*deepSeekPrices{}}
	problems := []string{}
	add := func(problem string) {
		if !slices.Contains(problems, problem) {
			problems = append(problems, problem)
		}
	}
	marks := map[string]bool{}
	rows := map[[2]string]bool{}
	for _, line := range strings.Split(section, "\n") {
		c := cells(line)
		if len(c) == 0 || strings.HasPrefix(c[0], "-") || strings.HasPrefix(c[0], ":") {
			continue
		}
		if page.models == nil {
			models, err := deepSeekHeader(c)
			if err != nil {
				return deepSeekPage{prices: map[string]*deepSeekPrices{}}, []string{deepSeekNoTable}
			}
			page.models = models
			for _, id := range models {
				page.prices[id] = &deepSeekPrices{}
			}
			continue
		}
		label, mark := deepSeekCell(c[0])
		if strings.ToUpper(label) != "PRICING" {
			continue
		}
		marks[mark] = true
		if len(c) != 3+len(page.models) {
			add("DeepSeek's price table has a PRICING row the gateway does not read.")
			continue
		}
		kind, known := deepSeekKinds[c[1]]
		period := c[2]
		if !known || period != "PEAK" && period != "OFF-PEAK" {
			add("DeepSeek's price table has a PRICING row the gateway does not read.")
			continue
		}
		if rows[[2]string{c[1], period}] {
			add(fmt.Sprintf("DeepSeek's price table repeats its %s row for %s.", period, c[1]))
			continue
		}
		rows[[2]string{c[1], period}] = true
		for i, v := range c[3:] {
			price, err := price(v, false)
			if err != nil {
				add(fmt.Sprintf("DeepSeek's %s price of %s for %s cannot be read.", period, page.models[i], c[1]))
				continue
			}
			p := page.prices[page.models[i]]
			if period == "OFF-PEAK" {
				p.seenOff[kind], p.off[kind] = true, price
			} else {
				p.seenPeak[kind], p.peak[kind] = true, price
			}
		}
	}
	if page.models == nil {
		return page, []string{deepSeekNoTable}
	}
	for _, kind := range slices.Sorted(maps.Keys(deepSeekKinds)) {
		for _, period := range []string{"OFF-PEAK", "PEAK"} {
			if !rows[[2]string{kind, period}] {
				add(fmt.Sprintf("DeepSeek's price table has no %s row for %s.", period, kind))
			}
		}
	}
	page.schedule = deepSeekScheduleNoted(section, marks)
	return page, problems
}

// parseDeepSeek reads DeepSeek's official prices. Standard rates are the peak
// prices: input at the cache-miss price, cached input at the cache-hit price,
// cache writes at the cache-miss price, and output. With DeepSeek's schedule
// footnote, every off-peak price must be exactly half of its peak price and
// becomes the off-peak rate; under any other footnote the peak prices still
// apply, without off-peak rates and with a note saying why. A cache-hit price
// above the cache-miss price, or an off-peak price above its peak price,
// fails the source.
func parseDeepSeek(document string, checked time.Time) (map[string]Rate, error) {
	page, err := readDeepSeekPage(document)
	if err != nil {
		return nil, err
	}
	reference := domain.PriceReference{Provider: domain.VendorDeepSeek, SourceURL: DeepSeekURL, SourceName: "DeepSeek official reference", CheckedAt: checked, Hash: page.hash,
		Scope: "standard_text", MaxInputTokens: domain.DeepSeekContextWindow, AllPromptLengths: true}
	out := map[string]Rate{}
	for _, id := range page.models {
		p := page.prices[id]
		for _, period := range [][3]int64{p.peak, p.off} {
			if period[deepSeekHit] > period[deepSeekMiss] {
				return nil, fmt.Errorf("DeepSeek cache-hit price of %s above its cache-miss price", id)
			}
		}
		for kind := range p.peak {
			if p.off[kind] > p.peak[kind] {
				return nil, fmt.Errorf("DeepSeek off-peak price of %s above its peak price", id)
			}
			if page.schedule && 2*p.off[kind] != p.peak[kind] {
				return nil, fmt.Errorf("DeepSeek off-peak price of %s is not half its peak price", id)
			}
		}
		modalities := []string{"text"}
		if page.vision[id] {
			modalities = []string{"text", "image"}
		}
		rate := Rate{Input: p.peak[deepSeekMiss], Output: p.peak[deepSeekOutput], Cached: p.peak[deepSeekHit], CacheWrite: p.peak[deepSeekMiss],
			ContextWindow: domain.DeepSeekContextWindow, OutputLimit: domain.DeepSeekOutputLimit, InputModalities: modalities}
		if page.schedule {
			rate.OffPeak = &OffPeakRate{Input: p.off[deepSeekMiss], Output: p.off[deepSeekOutput], Cached: p.off[deepSeekHit], CacheWrite: p.off[deepSeekMiss]}
		} else {
			rate.Note = DeepSeekScheduleChanged
		}
		rate.Reference = reference
		rate.Reference.Model = id
		out[id] = rate
	}
	return out, nil
}

// DeepSeekOffPeakStore holds the models the off-peak check compares with
// DeepSeek's page, and the check's verdict. *store.Store implements it.
type DeepSeekOffPeakStore interface {
	ListModels(ctx context.Context) ([]domain.Model, error)
	DeepSeekOffPeakState(ctx context.Context) (domain.OffPeakState, error)
	SetDeepSeekOffPeakState(ctx context.Context, state domain.OffPeakState) error
}

// maxOffPeakReason is the most the store keeps of a verdict's reason.
const maxOffPeakReason = 1024

// RunDeepSeekOffPeakCheck checks that DeepSeek's price page still states the
// off-peak prices the models bill. It fetches the page as the price preview
// does (no credentials, 1 MiB, no redirects; client nil uses the preview's
// client) and reads it when it has both of the headings around DeepSeek's
// model table, even if the price preview would refuse it. Every page it
// reads stores a verdict with the time of the check. The verdict suspends
// off-peak prices, with its reason, when the page has no model table, any of
// the six PRICING rows (peak and off-peak, of cache-hit input, cache-miss
// input and output) is missing, repeated or has a price that cannot be read,
// a PRICING row is not one of the six, the schedule footnote is missing or
// changed, an off-peak price is not half its peak price, an off-peak price
// differs from the off-peak price of an enabled model priced by DeepSeek's
// reference, or such a model's reference is no longer listed. A verdict that
// is not suspended lifts an earlier suspension. Any other change of the page
// is not checked, and peak prices that differ from a model's, which its
// standard rates bill, are only logged. A page that cannot be fetched, or
// lacks a heading, only logs a warning and leaves the verdict as it is.
// It reports whether it read the page and stored its verdict, so its caller
// can check again sooner when it did not. It returns an error only when the
// models cannot be read or the verdict cannot be stored; it logs nothing for
// those, so its caller logs them.
func RunDeepSeekOffPeakCheck(ctx context.Context, st DeepSeekOffPeakStore, client *http.Client) (bool, error) {
	if client == nil {
		client = sourceClient()
	}
	checked := time.Now().UTC()
	document, err := fetchDocument(ctx, client, DeepSeekURL)
	if err != nil {
		slog.Warn("DeepSeek's price page could not be fetched; off-peak prices are unchanged", "error", err)
		return false, nil
	}
	section, ok := deepSeekOffPeakSection(document)
	if !ok {
		slog.Warn("DeepSeek's price page lacks its Model Details or Search & Fetch API Pricing heading; off-peak prices are unchanged")
		return false, nil
	}
	models, err := st.ListModels(ctx)
	if err != nil {
		return false, fmt.Errorf("read models for the DeepSeek off-peak check: %w", err)
	}
	page, problems := readDeepSeekOffPeak(section)
	reasons := deepSeekOffPeakMismatches(page, problems, models)
	state := domain.OffPeakState{Suspended: len(reasons) > 0, Reason: offPeakReason(reasons), CheckedAt: checked}
	previous, readErr := st.DeepSeekOffPeakState(ctx)
	if err = st.SetDeepSeekOffPeakState(ctx, state); err != nil {
		return false, fmt.Errorf("record the DeepSeek off-peak verdict: %w", err)
	}
	switch {
	case state.Suspended && (readErr != nil || !previous.Suspended || previous.Reason != state.Reason):
		slog.Warn("DeepSeek off-peak prices suspended; DeepSeek models settle at peak rates", "reason", state.Reason)
	case !state.Suspended && readErr == nil && previous.Suspended:
		slog.Info("DeepSeek's price page matches the models' off-peak prices again; off-peak prices restored")
	}
	return true, nil
}

// deepSeekOffPeakMismatches lists the reasons to suspend off-peak prices: the
// problems readDeepSeekOffPeak found, then the verified differences between
// DeepSeek's page and the off-peak prices of the enabled DeepSeek-referenced
// models. A page without its model table has only that reason. It logs peak
// price differences, which do not suspend off-peak prices.
func deepSeekOffPeakMismatches(page deepSeekPage, problems []string, models []domain.Model) []string {
	reasons := slices.Clone(problems)
	if page.models == nil {
		return reasons
	}
	add := func(reason string) {
		if !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	if !page.schedule {
		add("DeepSeek's off-peak schedule note changed.")
	}
	// A price that is missing or cannot be read is already a reason.
	for _, id := range page.models {
		p := page.prices[id]
		if !p.complete() {
			continue
		}
		for kind := range p.peak {
			if 2*p.off[kind] != p.peak[kind] {
				add(fmt.Sprintf("DeepSeek's off-peak price of %s is no longer half its peak price.", id))
				break
			}
		}
	}
	for _, m := range models {
		if !m.Enabled || !m.IsDeepSeek() || m.OffPeak == nil || domain.RefVendor(m) != domain.VendorDeepSeek {
			continue
		}
		id := m.PricingReference.Model
		p, listed := page.prices[id]
		if !listed {
			add(fmt.Sprintf("%s is no longer on DeepSeek's price page.", id))
			continue
		}
		if !p.complete() {
			continue
		}
		o := m.OffPeak
		off := []int64{p.off[deepSeekMiss], p.off[deepSeekOutput], p.off[deepSeekHit], p.off[deepSeekMiss]}
		if o.Schedule != domain.OffPeakScheduleDeepSeek || !slices.Equal(m.OffPeakRates(), append(off, off...)) {
			add(fmt.Sprintf("DeepSeek's off-peak price of %s changed.", id))
		}
		peak := []int64{p.peak[deepSeekMiss], p.peak[deepSeekOutput], p.peak[deepSeekHit], p.peak[deepSeekMiss]}
		if !slices.Equal([]int64{m.CostInputRate, m.CostOutputRate, m.CostCachedRate, m.CostCacheWriteRate}, peak) {
			slog.Warn("DeepSeek's peak price differs from a model's reference price; update reference prices", "model", m.ID, "reference", id)
		}
	}
	return reasons
}

// offPeakReason joins a verdict's reasons within the stored limit.
func offPeakReason(reasons []string) string {
	reason := strings.Join(reasons, " ")
	for len(reason) > maxOffPeakReason {
		_, size := utf8.DecodeLastRuneInString(reason)
		reason = reason[:len(reason)-size]
	}
	return reason
}
