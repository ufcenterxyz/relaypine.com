package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/pricing"
	"relaypine.com/gateway/internal/relay"
	"relaypine.com/gateway/internal/store"
)

type Server struct {
	usageCache     credentialUsageCache
	EmailAuth      *EmailAuth
	PricingFetcher func(context.Context, []string) pricing.Catalog
	// BackupBalanceFetcher replaces vendor balance reads in tests.
	BackupBalanceFetcher func(ctx context.Context, vendor, secret, managementKey, proxyURL string) relay.BackupBalance
	// BackupChecker replaces vendor key checks in tests.
	BackupChecker func(ctx context.Context, vendor, secret, managementKey, proxyURL string, models []domain.Model) (relay.BackupCheck, error)
	// discoverFunc and deepSeekBalanceFunc replace upstream key discovery and
	// DeepSeek balance reads in this package's tests; nil uses the relay's.
	discoverFunc         func(ctx context.Context, endpoint domain.Endpoint, credential domain.Credential, proxyURL string, allowPrivate bool) (relay.DiscoveryResult, error)
	deepSeekBalanceFunc  func(ctx context.Context, secret, proxyURL string, allowPrivate bool) (relay.UpstreamBalance, error)
	Store                *store.Store
	Redis                *redis.Client
	Relay                http.Handler
	AppURL               string
	AdminAppURL          string
	AllowPrivate         bool
	TrustedProxyCIDRs    []netip.Prefix
	CloudflareProxyCIDRs []netip.Prefix
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/openai/", s.Relay)
	mux.Handle("/anthropic/", s.Relay)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		write(w, 200, map[string]any{"status": "ok", "service": "relaypine"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second*2)
		defer cancel()
		if s.Store.DB.PingContext(ctx) != nil || s.Redis.Ping(ctx).Err() != nil {
			fail(w, 503, "unavailable", "Service dependencies are unavailable.")
			return
		}
		write(w, 200, map[string]any{"status": "ready"})
	})
	mux.HandleFunc("/api/", s.console)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}
func write(w http.ResponseWriter, status int, v any) {
	if status == http.StatusBadGateway || status == http.StatusGatewayTimeout {
		// Cloudflare replaces an origin's 502 and 504 with its own text page,
		// so the console would never see this error. It passes 503 unchanged.
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code, message string) {
	write(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func read(r *http.Request, v any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return errors.New("JSON required")
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil || len(payload) > 1<<20 {
		return errors.New("request body too large")
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return errors.New("one JSON object required")
	}
	return nil
}
func (s *Server) report(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrUnauthorized):
		fail(w, 401, "unauthorized", "Your session has expired. Sign in again.")
	case errors.Is(err, store.ErrNotFound):
		fail(w, 404, "not_found", "This item was not found.")
	case errors.Is(err, store.ErrInsufficientFunds), errors.Is(err, store.ErrBudgetExceeded):
		fail(w, 409, "insufficient_balance", "There is not enough available balance for this operation.")
	case errors.Is(err, store.ErrConflict):
		fail(w, 409, "conflict", "This operation conflicts with the current state.")
	case errors.Is(err, store.ErrInvalidWorkspaceID):
		fail(w, 400, "invalid_workspace_id", "Use a workspace ID beginning with wrkspc_ followed by letters or digits, up to 128 characters total. Leave it empty for a workspace-scoped API key.")
	case errors.Is(err, store.ErrBackupManaged):
		fail(w, 400, "backup_managed", "OpenRouter and ZenMux backups are managed in the Backup routes section of Upstreams.")
	case errors.Is(err, store.ErrWorkspaceProviderMismatch):
		fail(w, 400, "workspace_provider_mismatch", "Workspace IDs are supported only for Anthropic endpoints. Clear the workspace ID or choose an Anthropic endpoint.")
	case errors.Is(err, store.ErrDeepSeekPreset):
		fail(w, 400, "deepseek_host_requires_preset", "DeepSeek's official API is configured through the DeepSeek official host. Keep this host disabled and add your key to DeepSeek official instead.")
	case errors.Is(err, store.ErrEndpointProviderLocked):
		fail(w, 409, "endpoint_provider_locked", "A saved host's provider cannot change. Add a new host and enter its keys there.")
	case errors.Is(err, store.ErrEndpointOriginLocked):
		fail(w, 409, "endpoint_origin_locked", "This API host has saved keys. To change the scheme, hostname or port, add a new host and enter its keys there.")
	case errors.Is(err, store.ErrInvalidUpstreamPlan):
		fail(w, 400, "invalid_upstream_plan", "Check the plan name, kind, date, unit and amounts.")
	case errors.Is(err, store.ErrAccountProof):
		fail(w, 400, "invalid_account_proof", "Verify this key again to confirm the upstream account.")
	case errors.Is(err, store.ErrInvalidUpstreamAccount):
		fail(w, 400, "invalid_upstream_account", "Check the account name, vendor, kind and funding details.")
	case errors.Is(err, store.ErrInvalidAccountPlan):
		fail(w, 400, "invalid_account_plan", "Choose existing plans and include each plan only once.")
	case errors.Is(err, store.ErrAccountVendorMismatch):
		fail(w, 409, "account_vendor_mismatch", "Choose an account for the same provider or custom host.")
	case errors.Is(err, store.ErrAccountOrganizationConflict):
		fail(w, 409, "account_organization_conflict", "The key belongs to another verified organization.")
	case errors.Is(err, store.ErrAccountPlanConflict):
		fail(w, 409, "account_plan_conflict", "This plan belongs to another account.")
	case errors.Is(err, store.ErrInvalidPlanID):
		fail(w, 400, "invalid_plan_id", "Choose an existing plan for a plan_credits API key or clear the plan.")
	case errors.Is(err, store.ErrBillingSource):
		fail(w, 400, "invalid_billing_source", "Choose metered, plan_credits or unclassified for an upstream API key.")
	case errors.Is(err, store.ErrStoredKeyEndpointMismatch):
		fail(w, 400, "stored_key_endpoint_mismatch", "To move this key to another host, enter its API key again. A saved key is used only with the host it was saved for.")
	case errors.Is(err, store.ErrModelVendorName):
		fail(w, 400, "model_vendor_name_mismatch", "A model ID must not name another vendor's model.")
	case store.Unavailable(err):
		// The database is down or did not answer in time: an outage the client
		// can retry, not a request to correct.
		fail(w, 503, "service_unavailable", "The service is temporarily unavailable. Retry later.")
	default:
		fail(w, 400, "invalid_request", "The request could not be completed. Check the values and try again.")
	}
}
func (s *Server) cookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	_, origin := s.surface(r)
	http.SetCookie(w, &http.Cookie{Name: "rp_session", Value: token, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(origin, "https://"), SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}
func (s *Server) authLimit(ctx context.Context, r *http.Request, email string) bool {
	return s.publicLimit(ctx, r, email, "auth")
}
func (s *Server) publicLimit(ctx context.Context, r *http.Request, email, scope string) bool {
	if s.Redis == nil {
		return false
	}
	host := s.clientIP(r)
	hash := func(v string) string { sum := sha256.Sum256([]byte(v)); return hex.EncodeToString(sum[:]) }
	email = store.NormalizeEmail(email)
	prefix := "rp:" + scope + ":"
	keys := []string{prefix + "pair:" + hash(host+"|"+email), prefix + "ip:" + hash(host), prefix + "email:" + hash(email)}
	v, e := s.Redis.Eval(ctx, `local allowed=1; local limits={30,100,40}; for i,k in ipairs(KEYS) do local n=redis.call('INCR',k); if n==1 then redis.call('EXPIRE',k,600) end; if n>limits[i] then allowed=0 end end; return allowed`, keys).Int()
	return e == nil && v == 1
}
func (s *Server) console(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	surface, origin := s.surface(r)
	if surface == "" {
		fail(w, 404, "not_found", "API route not found.")
		return
	}
	if path == "/api/billing/checkout" || path == "/api/admin/refunds" || strings.HasPrefix(path, "/api/payments/") {
		fail(w, 404, "not_found", "API route not found.")
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("Origin") != origin {
		fail(w, 403, "origin_rejected", "This request must come from the RelayPine console.")
		return
	}
	if path == "/api/auth/config" && r.Method == "GET" {
		write(w, 200, s.surfaceInfo(surface))
		return
	}
	if strings.HasPrefix(path, "/api/admin/") && surface != "admin" {
		fail(w, 404, "not_found", "API route not found.")
		return
	}
	if path == "/api/auth/code" || path == "/api/auth/verify" {
		if r.Method != "POST" {
			fail(w, 405, "method_not_allowed", "Use POST.")
			return
		}
		if path == "/api/auth/code" {
			s.requestCode(w, r)
		} else {
			s.verifyCode(w, r)
		}
		return
	}
	if path == "/api/waitlist" || path == "/api/auth/register" || path == "/api/auth/login" {
		fail(w, 410, "verification_required", "Use email verification to sign in.")
		return
	}
	ck, e := r.Cookie("rp_session")
	if e != nil {
		fail(w, 401, "unauthorized", "Sign in to continue.")
		return
	}
	user, e := s.Store.SurfaceSessionUser(r.Context(), ck.Value, surface)
	if e != nil {
		s.report(w, e)
		return
	}
	switch {
	case path == "/api/auth/logout" && r.Method == "POST":
		if e = s.Store.DeleteSession(r.Context(), ck.Value); e != nil {
			s.report(w, e)
			return
		}
		s.cookie(w, r, "", -1)
		write(w, 200, map[string]bool{"ok": true})
	case path == "/api/auth/me" && r.Method == "GET":
		response := s.surfaceInfo(surface)
		response["user"] = user
		write(w, 200, response)
	case path == "/api/state" && r.Method == "GET":
		snap, e := s.Store.Snapshot(r.Context(), user)
		if e != nil {
			s.report(w, e)
			return
		}
		if user.Operator && len(snap.Credentials) > 0 {
			snap.ReportedLimits = s.reportedLimits(r.Context(), snap.Credentials)
		}
		write(w, 200, struct {
			domain.Snapshot
			Surface     string `json:"surface"`
			AppURL      string `json:"app_url"`
			AdminAppURL string `json:"admin_app_url"`
		}{snap, surface, s.AppURL, s.AdminAppURL})
	case strings.HasPrefix(path, "/api/requests/") && r.Method == "GET":
		// Customers read their own workspace; the administrator reads any request.
		detail, e := s.Store.RequestDetail(r.Context(), user, strings.TrimPrefix(path, "/api/requests/"))
		if e != nil {
			s.report(w, e)
			return
		}
		write(w, 200, detail)
	case path == "/api/keys" && r.Method == "POST":
		var v struct {
			Name   string   `json:"name"`
			Models []string `json:"models"`
			RPM    int      `json:"rpm"`
		}
		if read(r, &v) != nil || strings.TrimSpace(v.Name) == "" || len(v.Name) > 100 || v.RPM < 1 || v.RPM > 10000 || len(v.Models) > 100 {
			fail(w, 400, "invalid_key", "Enter a name and a request limit between 1 and 10,000.")
			return
		}
		key, secret, e := s.Store.CreateKey(r.Context(), user, v.Name, v.Models, v.RPM)
		if e != nil {
			s.report(w, e)
			return
		}
		write(w, 201, map[string]any{"key": key, "secret": secret})
	case strings.HasPrefix(path, "/api/keys/") && r.Method == "DELETE":
		e = s.Store.RevokeKey(r.Context(), user.TenantID, strings.TrimPrefix(path, "/api/keys/"))
		if e != nil {
			s.report(w, e)
			return
		}
		write(w, 200, map[string]bool{"ok": true})
	case strings.HasPrefix(path, "/api/admin/"):
		if !s.Store.IsSuperAdmin(user) {
			fail(w, 403, "forbidden", "Operator access is required.")
			return
		}
		if r.Method != "POST" {
			fail(w, 405, "method_not_allowed", "Use POST.")
			return
		}
		s.admin(w, r, user, path)
	default:
		fail(w, 404, "not_found", "API route not found.")
	}
}
func validProvider(p string) bool {
	return p == "openai" || p == "anthropic" || p == domain.VendorDeepSeek
}
func nameOK(s string) bool { return strings.TrimSpace(s) != "" && len(s) <= 120 }
func (s *Server) admin(w http.ResponseWriter, r *http.Request, user domain.User, path string) {
	ctx := r.Context()
	switch path {
	case "/api/admin/endpoints":
		var v domain.Endpoint
		if read(r, &v) != nil || !nameOK(v.Name) || (!validProvider(v.Provider) && v.Provider != domain.VendorBailian) || len(v.Models) > 200 {
			fail(w, 400, "invalid_endpoint", "Enter a name, provider and supported models.")
			return
		}
		if v.Provider == domain.VendorBailian && !v.IsBailianFlash() {
			fail(w, 400, "invalid_bailian_endpoint", "Use a Beijing workspace HTTPS URL ending in /apps/anthropic, Bearer authentication and only deepseek-flash.")
			return
		}
		// The official vendor is computed, never accepted. A DeepSeek
		// endpoint is a vendor preset at DeepSeek's fixed address.
		v.Official = ""
		if v.Provider == domain.VendorDeepSeek {
			v.BaseURL, v.AuthMode = domain.DeepSeekOpenAIBase, "bearer"
		}
		if v.BaseURL == "" {
			if v.Provider == "openai" {
				v.BaseURL = "https://api.openai.com/v1"
			} else {
				v.BaseURL = "https://api.anthropic.com/v1"
			}
		}
		u, e := url.Parse(v.BaseURL)
		if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(s.AllowPrivate && u.Scheme == "http")) {
			fail(w, 400, "invalid_url", "Use an HTTPS API base URL without credentials or query parameters.")
			return
		}
		if v.AuthMode == "" {
			v.AuthMode = "bearer"
			if v.Provider == "anthropic" {
				v.AuthMode = "x-api-key"
			}
		}
		if v.AuthMode != "bearer" && v.AuthMode != "x-api-key" {
			fail(w, 400, "invalid_auth", "Choose Bearer or x-api-key authentication.")
			return
		}
		value, e := s.Store.SaveEndpoint(ctx, v)
		if e != nil {
			s.report(w, e)
			return
		}
		value.Official = value.OfficialVendor()
		write(w, 200, value)
	case "/api/admin/upstream-accounts":
		var input struct {
			ID      string   `json:"id"`
			Name    string   `json:"name"`
			Vendor  string   `json:"vendor"`
			Kind    string   `json:"kind"`
			Metered *bool    `json:"metered"`
			PlanIDs []string `json:"plan_ids"`
		}
		if read(r, &input) != nil || input.Metered == nil || input.PlanIDs == nil {
			s.report(w, store.ErrInvalidUpstreamAccount)
			return
		}
		value, err := s.Store.SaveUpstreamAccount(ctx, domain.UpstreamAccount{
			ID: input.ID, Name: input.Name, Vendor: input.Vendor, Kind: input.Kind,
			Metered: *input.Metered, PlanIDs: input.PlanIDs,
		})
		if err != nil {
			s.report(w, err)
			return
		}
		write(w, 200, value)
	case "/api/admin/upstream-accounts/link":
		var input struct {
			CredentialID string  `json:"credential_id"`
			AccountID    *string `json:"account_id"`
		}
		if read(r, &input) != nil || input.AccountID == nil {
			s.report(w, store.ErrInvalidUpstreamAccount)
			return
		}
		if err := s.Store.LinkUpstreamAccount(ctx, input.CredentialID, *input.AccountID); err != nil {
			s.report(w, err)
			return
		}
		write(w, 200, map[string]bool{"ok": true})
	case "/api/admin/upstream-plans":
		plan, err := readUpstreamPlan(r)
		if err != nil {
			s.report(w, store.ErrInvalidUpstreamPlan)
			return
		}
		value, err := s.Store.SaveUpstreamPlan(ctx, plan)
		if err != nil {
			s.report(w, err)
			return
		}
		write(w, 200, value)
	case "/api/admin/credentials/discover":
		s.discoverCredential(w, r, user)
	case "/api/admin/credentials/usage":
		s.credentialUsage(w, r)
	case "/api/admin/credentials/balances":
		s.credentialBalances(w, r, user)
	case "/api/admin/backups":
		s.saveBackup(w, r)
	case "/api/admin/backups/check":
		s.checkBackup(w, r, user)
	case "/api/admin/backups/balances":
		s.backupBalances(w, r, user)
	case "/api/admin/credentials":
		var input credentialInput
		if read(r, &input) != nil || input.EndpointID == "" || len(input.SecretValue) > 4096 || strings.ContainsAny(input.SecretValue, "\r\n\x00") {
			fail(w, 400, "invalid_credential", "Choose an endpoint and enter a valid API key.")
			return
		}
		if rejectSessionInput(w, input.SecretValue) {
			return
		}
		v, endpoint, err := s.credentialValues(ctx, input)
		if err != nil {
			s.report(w, err)
			return
		}
		// Only the operator knows which DeepSeek keys share an account, so
		// a DeepSeek key may have no quota group, and then no group bucket.
		groupOK := nameOK(v.QuotaGroup) || v.QuotaGroup == "" && endpoint.Provider == domain.VendorDeepSeek
		if !nameOK(v.Name) || v.RPM < 1 || v.RPM > 100000 || v.TPM < 1 || v.TPM > 100000000 || v.MaxConcurrency < 1 || v.MaxConcurrency > 1000 || v.BudgetMicros < 0 || v.BudgetMicros > 1000000000000 || v.Priority < 0 || v.Priority > 1000 || !groupOK {
			fail(w, 400, "invalid_credential", "Enter a name, endpoint, quota group and valid capacity limits.")
			return
		}
		if !domain.ValidAnthropicWorkspaceID(v.WorkspaceID) {
			s.report(w, store.ErrInvalidWorkspaceID)
			return
		}
		value, e := s.Store.SaveVerifiedCredential(ctx, v, input.AccountProof)
		if s.Redis != nil && value.ID != "" {
			// A new key, proxy or endpoint changes what its balance shows.
			_ = s.Redis.Del(context.Background(), deepSeekBalanceKey(value.ID)).Err()
		}
		if e != nil {
			s.report(w, e)
			return
		}
		write(w, 200, value)
	case "/api/admin/proxies":
		var v struct {
			domain.Proxy
			URLValue string `json:"url"`
		}
		if read(r, &v) != nil || !nameOK(v.Name) {
			fail(w, 400, "invalid_proxy", "Enter a proxy name and SOCKS5 URL.")
			return
		}
		if v.URLValue != "" {
			u, e := url.Parse(v.URLValue)
			if e != nil || (u.Scheme != "socks5" && u.Scheme != "socks5h") || u.Hostname() == "" || u.Port() == "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
				fail(w, 400, "invalid_proxy", "Use socks5://user:password@host:port.")
				return
			}
			port, err := strconv.Atoi(u.Port())
			if err != nil || port < 1 || port > 65535 {
				fail(w, 400, "invalid_proxy", "Proxy port must be between 1 and 65,535.")
				return
			}
		} else if v.ID == "" {
			fail(w, 400, "invalid_proxy", "Enter a SOCKS5 URL.")
			return
		}
		v.URL = v.URLValue
		value, e := s.Store.SaveProxy(ctx, v.Proxy)
		if e != nil {
			s.report(w, e)
			return
		}
		write(w, 200, value)
	case "/api/admin/models/prices/preview":
		s.previewModelPrices(w, r)
	case "/api/admin/models/prices/apply":
		s.applyModelPrices(w, r)
	case "/api/admin/models/import":
		s.importModels(w, r)
	case "/api/admin/models":
		var input struct {
			domain.Model
			CreateOnly    bool `json:"create_only"`
			ManualPricing bool `json:"manual_pricing"`
		}
		if read(r, &input) != nil {
			fail(w, 400, "invalid_model", "Enter a model ID, provider and a valid output cap.")
			return
		}
		v := input.Model
		// An off-peak price comes only with DeepSeek's reference, and the
		// protocols are computed: neither is taken from a client.
		v.OffPeak, v.Protocols = nil, nil
		if problem := validateModelInput(&v); problem != nil {
			fail(w, 400, problem.Code, problem.Message)
			return
		}
		var value domain.Model
		var e error
		if input.CreateOnly {
			value, e = s.Store.CreateModel(ctx, v)
		} else if input.ManualPricing {
			value, e = s.Store.SaveManualModel(ctx, v)
		} else {
			value, e = s.Store.SaveModel(ctx, v)
		}
		if e != nil {
			s.report(w, e)
			return
		}
		value.Protocols = value.ProtocolsServed()
		write(w, 200, value)
	case "/api/admin/routing":
		var v domain.RouteConfig
		if read(r, &v) != nil || (v.Strategy != "least_load" && v.Strategy != "highest_balance" && v.Strategy != "balanced") || v.TenantRPM < 1 || v.TenantRPM > 100000 || v.TenantConcurrency < 1 || v.TenantConcurrency > 1000 {
			fail(w, 400, "invalid_routing", "Choose a strategy and positive tenant capacity limits.")
			return
		}
		if e := s.Store.SaveRouting(ctx, v); e != nil {
			s.report(w, e)
			return
		}
		write(w, 200, v)
	case "/api/admin/credits":
		var v struct {
			TenantID  string `json:"tenant_id"`
			Amount    int64  `json:"amount_micros"`
			Reason    string `json:"reason"`
			Reference string `json:"idempotency_key"`
		}
		if read(r, &v) != nil || v.TenantID == "" || v.Amount <= 0 || v.Amount > 1000000000 || len(strings.TrimSpace(v.Reason)) < 5 || len(v.Reason) > 300 || len(v.Reference) < 16 || len(v.Reference) > 80 {
			fail(w, 400, "invalid_credit", "Enter a positive credit up to $1,000, a reason, and an idempotency key.")
			return
		}
		if e := s.Store.Credit(ctx, v.TenantID, v.Amount, "adjustment:"+v.Reference, "Operator "+user.ID+": "+v.Reason); e != nil {
			s.report(w, e)
			return
		}
		write(w, 200, map[string]bool{"ok": true})
	default:
		fail(w, 404, "not_found", "Operator API route not found.")
	}
}

// reportedLimits reads the rate limits official upstreams last reported for
// each credential. A Redis failure leaves them out instead of failing the page.
func (s *Server) reportedLimits(ctx context.Context, credentials []domain.Credential) map[string][]domain.ReportedLimit {
	if s.Redis == nil {
		return nil
	}
	out := map[string][]domain.ReportedLimit{}
	for _, c := range credentials {
		limits, err := relay.ReportedLimits(ctx, s.Redis, c.ID)
		if err != nil {
			return nil
		}
		if len(limits) > 0 {
			out[c.ID] = limits
		}
	}
	return out
}
