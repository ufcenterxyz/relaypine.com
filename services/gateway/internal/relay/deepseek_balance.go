package relay

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

// UpstreamBalanceCurrency is one currency of an upstream account's balance,
// in the exact decimal strings the upstream reports. Amounts are never
// converted or used as money.
type UpstreamBalanceCurrency struct {
	Currency        string `json:"currency"`
	TotalBalance    string `json:"total_balance"`
	GrantedBalance  string `json:"granted_balance"`
	ToppedUpBalance string `json:"topped_up_balance"`
}

// UpstreamBalance is a DeepSeek account's balance as DeepSeek reports it to
// one of its keys. It is shown to operators only, and never feeds budgets,
// routing, cooldowns or disabling.
type UpstreamBalance struct {
	CredentialID string `json:"credential_id,omitempty"`
	Vendor       string `json:"vendor"`
	// Available is DeepSeek's is_available: whether the balance can pay for
	// requests.
	Available *bool `json:"available,omitempty"`
	// Currencies are sorted by currency code.
	Currencies []UpstreamBalanceCurrency `json:"currencies"`
	CheckedAt  string                    `json:"checked_at"`
	// Error is an application-written reason the balance is unavailable. It
	// never contains a DeepSeek response, URL or key.
	Error string `json:"error,omitempty"`
}

// The application-written reasons a DeepSeek balance is unavailable.
const (
	UpstreamBalanceKeyRejected = "The DeepSeek key was rejected."
	UpstreamBalanceUnreadable  = "DeepSeek's balance could not be read. Try again later."
	UpstreamBalanceUnexpected  = "DeepSeek returned an unexpected balance."
)

const (
	// deepSeekBalanceURL is DeepSeek's balance endpoint, at its fixed address.
	deepSeekBalanceURL     = domain.DeepSeekOpenAIBase + "/user/balance"
	deepSeekBalanceTimeout = 15 * time.Second
	deepSeekBalanceMaxBody = 64 << 10
)

var (
	deepSeekBalanceCurrency = regexp.MustCompile(`^[A-Z]{3}$`)
	deepSeekBalanceAmount   = regexp.MustCompile(`^[0-9]{1,12}(?:\.[0-9]{1,6})?$`)
)

// FetchDeepSeekBalance reads a DeepSeek key's account balance with one
// read-only GET of DeepSeek's fixed balance address, through the key's proxy,
// without redirects. On failure the balance carries an application-written
// Error and the returned error is a *DiscoveryError with the same message.
func FetchDeepSeekBalance(ctx context.Context, secret, proxyURL string, allowPrivate bool) (UpstreamBalance, error) {
	tr, err := transport(proxyURL, allowPrivate)
	if err != nil {
		b := deepSeekBalanceEmpty()
		b.Error = UpstreamBalanceUnreadable
		return b, discoveryError(400, "invalid_proxy", UpstreamBalanceUnreadable)
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return deepSeekBalanceFetch(ctx, secret, client)
}

func deepSeekBalanceEmpty() UpstreamBalance {
	return UpstreamBalance{Vendor: domain.VendorDeepSeek, Currencies: []UpstreamBalanceCurrency{}, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
}

func deepSeekBalanceFetch(ctx context.Context, secret string, client *http.Client) (UpstreamBalance, error) {
	b := deepSeekBalanceEmpty()
	fail := func(status int, code, message string) (UpstreamBalance, error) {
		b.Error, b.Available, b.Currencies = message, nil, []UpstreamBalanceCurrency{}
		return b, discoveryError(status, code, message)
	}
	ctx, cancel := context.WithTimeout(ctx, deepSeekBalanceTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, deepSeekBalanceURL, nil)
	if err != nil {
		return fail(502, "balance_unreadable", UpstreamBalanceUnreadable)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+secret)
	response, err := client.Do(request)
	if err != nil {
		return fail(502, "balance_unreadable", UpstreamBalanceUnreadable)
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == 401 || response.StatusCode == 403:
		return fail(400, "upstream_key_rejected", UpstreamBalanceKeyRejected)
	case response.StatusCode < 200 || response.StatusCode >= 300:
		return fail(502, "balance_unreadable", UpstreamBalanceUnreadable)
	}
	if mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return fail(502, "invalid_balance", UpstreamBalanceUnexpected)
	}
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		return fail(502, "invalid_balance", UpstreamBalanceUnexpected)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, deepSeekBalanceMaxBody+1))
	if err != nil {
		return fail(502, "balance_unreadable", UpstreamBalanceUnreadable)
	}
	if len(body) > deepSeekBalanceMaxBody {
		return fail(502, "invalid_balance", UpstreamBalanceUnexpected)
	}
	// Amounts are decimal strings; a number in their place is refused, so a
	// float never carries money.
	var reply struct {
		IsAvailable  *bool `json:"is_available"`
		BalanceInfos []struct {
			Currency        string `json:"currency"`
			TotalBalance    string `json:"total_balance"`
			GrantedBalance  string `json:"granted_balance"`
			ToppedUpBalance string `json:"topped_up_balance"`
		} `json:"balance_infos"`
	}
	if json.Unmarshal(body, &reply) != nil || reply.BalanceInfos == nil || len(reply.BalanceInfos) > 16 {
		return fail(502, "invalid_balance", UpstreamBalanceUnexpected)
	}
	currencies := []UpstreamBalanceCurrency{}
	for _, info := range reply.BalanceInfos {
		c := UpstreamBalanceCurrency(info)
		if !deepSeekBalanceCurrency.MatchString(c.Currency) || slices.ContainsFunc(currencies, func(seen UpstreamBalanceCurrency) bool { return seen.Currency == c.Currency }) {
			return fail(502, "invalid_balance", UpstreamBalanceUnexpected)
		}
		for _, amount := range []string{c.TotalBalance, c.GrantedBalance, c.ToppedUpBalance} {
			if !deepSeekBalanceAmount.MatchString(amount) {
				return fail(502, "invalid_balance", UpstreamBalanceUnexpected)
			}
		}
		currencies = append(currencies, c)
	}
	// DeepSeek lists currencies in no stable order.
	slices.SortFunc(currencies, func(a, b UpstreamBalanceCurrency) int { return strings.Compare(a.Currency, b.Currency) })
	b.Available, b.Currencies = reply.IsAvailable, currencies
	return b, nil
}
