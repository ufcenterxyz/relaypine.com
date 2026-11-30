package relay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
)

const deepSeekBalanceSecret = "sk-deepseek-balance-test-private-secret"

func deepSeekBalanceFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/deepseek_admin/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// deepSeekBalanceClient answers DeepSeek's balance address and fails the
// test on any other request.
func deepSeekBalanceClient(t *testing.T, status int, contentType, body string) (*http.Client, *int) {
	t.Helper()
	calls := 0
	return &http.Client{Transport: discoveryRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.URL.String() != "https://api.deepseek.com/user/balance" || r.Header.Get("Authorization") != "Bearer "+deepSeekBalanceSecret || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Anthropic-Version") != "" {
			t.Errorf("unexpected balance request %s %s", r.Method, r.URL)
		}
		headers := http.Header{}
		if contentType != "" {
			headers.Set("Content-Type", contentType)
		}
		if status == 302 {
			headers.Set("Location", "https://example.test/elsewhere")
		}
		return discoveryResponse(status, body, headers), nil
	}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, &calls
}

// DeepSeek's balance is kept as its exact decimal strings, one entry per
// currency, sorted whatever order DeepSeek lists them in.
func TestFetchDeepSeekBalanceKeepsExactAmounts(t *testing.T) {
	for _, name := range []string{"balance_usd_first.json", "balance_cny_first.json"} {
		client, calls := deepSeekBalanceClient(t, 200, "application/json", deepSeekBalanceFixture(t, name))
		b, err := deepSeekBalanceFetch(context.Background(), deepSeekBalanceSecret, client)
		if err != nil || *calls != 1 || b.Vendor != "deepseek" || b.Available == nil || !*b.Available || b.Error != "" || b.CheckedAt == "" {
			t.Fatalf("%s: %+v %v", name, b, err)
		}
		want := []UpstreamBalanceCurrency{{"CNY", "123.45", "0.00", "123.45"}, {"USD", "0.00", "0.00", "0.00"}}
		if len(b.Currencies) != 2 || b.Currencies[0] != want[0] || b.Currencies[1] != want[1] {
			t.Fatalf("%s: currencies %+v", name, b.Currencies)
		}
	}
	client, _ := deepSeekBalanceClient(t, 200, "application/json; charset=utf-8", deepSeekBalanceFixture(t, "balance_exhausted.json"))
	if b, err := deepSeekBalanceFetch(context.Background(), deepSeekBalanceSecret, client); err != nil || b.Available == nil || *b.Available {
		t.Fatalf("exhausted balance %+v %v", b, err)
	}
	client, _ = deepSeekBalanceClient(t, 200, "application/json", `{"balance_infos":[]}`)
	if b, err := deepSeekBalanceFetch(context.Background(), deepSeekBalanceSecret, client); err != nil || b.Available != nil || len(b.Currencies) != 0 {
		t.Fatalf("balance without availability %+v %v", b, err)
	}
}

// Anything but a well-formed balance is refused with an application-written
// reason, never DeepSeek's text, and never read as money.
func TestFetchDeepSeekBalanceFailsClosed(t *testing.T) {
	balance := func(infos string) string { return `{"is_available":true,"balance_infos":[` + infos + `]}` }
	entry := func(currency, total string) string {
		return `{"currency":"` + currency + `","total_balance":"` + total + `","granted_balance":"0.00","topped_up_balance":"0.00"}`
	}
	for _, tc := range []struct {
		name, contentType, body, want string
		status                        int
	}{
		{"rejected key", "application/json", deepSeekBalanceFixture(t, "badkey.json"), UpstreamBalanceKeyRejected, 401},
		{"forbidden key", "application/json", deepSeekBalanceFixture(t, "badkey.json"), UpstreamBalanceKeyRejected, 403},
		{"server error", "application/json", `{"error":{"message":"busy"}}`, UpstreamBalanceUnreadable, 503},
		{"redirect", "text/html", "", UpstreamBalanceUnreadable, 302},
		{"html", "text/html", "<html>balance</html>", UpstreamBalanceUnexpected, 200},
		{"no content type", "", deepSeekBalanceFixture(t, "balance_cny_first.json"), UpstreamBalanceUnexpected, 200},
		{"no balances", "application/json", `{"is_available":true}`, UpstreamBalanceUnexpected, 200},
		{"number amount", "application/json", `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":1.5,"granted_balance":"0","topped_up_balance":"0"}]}`, UpstreamBalanceUnexpected, 200},
		{"negative amount", "application/json", balance(entry("USD", "-1.00")), UpstreamBalanceUnexpected, 200},
		{"exponent amount", "application/json", balance(entry("USD", "1e3")), UpstreamBalanceUnexpected, 200},
		{"too precise amount", "application/json", balance(entry("USD", "1.0000001")), UpstreamBalanceUnexpected, 200},
		{"lower-case currency", "application/json", balance(entry("usd", "1.00")), UpstreamBalanceUnexpected, 200},
		{"long currency", "application/json", balance(entry("USDT", "1.00")), UpstreamBalanceUnexpected, 200},
		{"duplicate currency", "application/json", balance(entry("USD", "1.00") + "," + entry("USD", "2.00")), UpstreamBalanceUnexpected, 200},
		{"oversized", "application/json", `{"is_available":true,"balance_infos":[],"padding":"` + strings.Repeat("x", 70<<10) + `"}`, UpstreamBalanceUnexpected, 200},
		{"malformed", "application/json", `{"is_available":true,"balance_infos":[`, UpstreamBalanceUnexpected, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, calls := deepSeekBalanceClient(t, tc.status, tc.contentType, tc.body)
			b, err := deepSeekBalanceFetch(context.Background(), deepSeekBalanceSecret, client)
			var problem *DiscoveryError
			if err == nil || !errors.As(err, &problem) || problem.Message != tc.want || b.Error != tc.want || b.Available != nil || len(b.Currencies) != 0 || *calls != 1 {
				t.Fatalf("balance %+v err %v calls %d", b, err, *calls)
			}
			raw, _ := json.Marshal(b)
			if strings.Contains(string(raw), "****") || strings.Contains(string(raw), "request_id") || strings.Contains(string(raw), deepSeekBalanceSecret) {
				t.Fatalf("balance exposed DeepSeek's text or the key: %s", raw)
			}
		})
	}
	client := &http.Client{Transport: discoveryRoundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("dial failed") })}
	if b, err := deepSeekBalanceFetch(context.Background(), deepSeekBalanceSecret, client); err == nil || b.Error != UpstreamBalanceUnreadable {
		t.Fatalf("network failure %+v %v", b, err)
	}
}

// The exported reader refuses an unusable proxy before any request.
func TestFetchDeepSeekBalanceRefusesAnUnusableProxy(t *testing.T) {
	b, err := FetchDeepSeekBalance(context.Background(), deepSeekBalanceSecret, "http://proxy.example.test:8080", false)
	if err == nil || b.Error != UpstreamBalanceUnreadable || b.Vendor != domain.VendorDeepSeek {
		t.Fatalf("unusable proxy %+v %v", b, err)
	}
}
