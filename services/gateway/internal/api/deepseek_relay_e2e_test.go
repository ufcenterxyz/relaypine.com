package api

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/relay"
	"relaypine.com/gateway/internal/store"
)

// relayDeepSeekUpstream stands in for DeepSeek's API. A marker in the
// request's text picks the reply: MARK:review is a content review refusal,
// MARK:invalid an invalid request, MARK:tool a tool call and MARK:hang a
// stream that never ends.
func relayDeepSeekUpstream(t *testing.T, secret string, traces *atomic.Int64) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]json.RawMessage{}
		_ = json.Unmarshal(raw, &body)
		if r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("Anthropic-Beta") != "" || r.Header.Get("Anthropic-Workspace-Id") != "" {
			t.Errorf("DeepSeek received headers %v", r.Header)
		}
		user := ""
		_ = json.Unmarshal(body["user_id"], &user)
		if strings.HasSuffix(r.URL.Path, "/responses") {
			_ = json.Unmarshal(body["user"], &user)
		}
		if strings.HasSuffix(r.URL.Path, "/v1/messages") {
			var meta struct {
				UserID string `json:"user_id"`
			}
			_ = json.Unmarshal(body["metadata"], &meta)
			user = meta.UserID
		}
		if !strings.HasSuffix(r.URL.Path, "/count_tokens") && !strings.HasPrefix(user, "rp_") {
			t.Errorf("DeepSeek received no end-user ID: %s", raw)
		}
		w.Header().Set("X-Ds-Trace-Id", "e2etrace-"+strconv.FormatInt(traces.Add(1), 10))
		stream := string(body["stream"]) == "true"
		text := string(raw)
		reply := func(status int, contentType, payload string) {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, payload)
		}
		switch {
		case strings.Contains(text, "MARK:review"):
			reply(400, "application/json", `{"error":{"message":"Content Exists Risk (request_id: 1e7ea2b0-9b8d-4f0e-a8a8-4f0e9b8d1e7e)","type":"invalid_request_error","param":null,"code":"invalid_request_error"}}`)
		case strings.Contains(text, "MARK:invalid"):
			reply(400, "application/json", `{"error":{"message":"Invalid max_tokens value (request_id: 1e7ea2b0-9b8d-4f0e-a8a8-4f0e9b8d1e7f)","type":"invalid_request_error","param":null,"code":"invalid_request_error"}}`)
		case strings.Contains(text, "MARK:hang"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"p\"},\"finish_reason\":null}]}\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case r.URL.Path == "/anthropic/v1/messages/count_tokens":
			reply(200, "application/json", `{"input_tokens":38}`)
		case r.URL.Path == "/anthropic/v1/messages" && stream:
			reply(200, "text/event-stream", "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":91,\"cache_creation_input_tokens\":0,\"cache_read_input_tokens\":0,\"output_tokens\":0}}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"pong\"}}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null},\"usage\":{\"input_tokens\":91,\"cache_creation_input_tokens\":0,\"cache_read_input_tokens\":0,\"output_tokens\":11,\"output_tokens_details\":{\"thinking_tokens\":8}}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		case r.URL.Path == "/anthropic/v1/messages":
			reply(200, "application/json", `{"id":"m","type":"message","role":"assistant","model":"deepseek-flash","content":[{"type":"thinking","thinking":"t","signature":"s"},{"type":"text","text":"pong"}],"stop_reason":"end_turn","usage":{"input_tokens":38,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":13,"output_tokens_details":{"thinking_tokens":10}}}`)
		case r.URL.Path == "/v1/responses" && stream:
			reply(200, "text/event-stream", "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"status\":\"in_progress\",\"usage\":null}}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r1\",\"status\":\"completed\",\"usage\":{\"input_tokens\":38,\"input_tokens_details\":{\"cached_tokens\":0},\"output_tokens\":14,\"output_tokens_details\":{\"reasoning_tokens\":11}}}}\n\n")
		case r.URL.Path == "/v1/responses":
			reply(200, "application/json", `{"id":"r2","object":"response","status":"completed","store":false,"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"pong"}]}],"usage":{"input_tokens":38,"input_tokens_details":{"cached_tokens":0},"output_tokens":22,"output_tokens_details":{"reasoning_tokens":19}}}`)
		case stream:
			reply(200, "text/event-stream", "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"pong\"},\"finish_reason\":null}]}\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":38,\"completion_tokens\":15,\"prompt_tokens_details\":{\"cached_tokens\":0},\"completion_tokens_details\":{\"reasoning_tokens\":12}}}\n\ndata: [DONE]\n\n")
		case strings.Contains(text, "MARK:tool") && !strings.Contains(text, `"tool_call_id"`):
			reply(200, "application/json", `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":"Lille is north.","tool_calls":[{"index":0,"id":"call_00_e2e","type":"function","function":{"name":"get_weather","arguments":"{\"city\": \"Lille\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":321,"completion_tokens":106,"prompt_tokens_details":{"cached_tokens":128},"completion_tokens_details":{"reasoning_tokens":66}}}`)
		default:
			reply(200, "application/json", `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3616,"completion_tokens":13,"prompt_tokens_details":{"cached_tokens":3456},"completion_tokens_details":{"reasoning_tokens":10},"prompt_cache_hit_tokens":3456,"prompt_cache_miss_tokens":160}}`)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// relayDeepSeekRow is the durable state of one request.
type relayDeepSeekRow struct {
	status, phase, errorCode   string
	charge, cost, costReserved int64
	costHeld                   bool
	usage                      domain.Usage
}

func relayDeepSeekRequest(t *testing.T, f *apiFixture, id string) relayDeepSeekRow {
	t.Helper()
	var row relayDeepSeekRow
	var usage []byte
	var code *string
	if err := f.db.DB.QueryRowContext(f.ctx, "SELECT status,phase,error_code,charge_micros,cost_micros,cost_reserved_micros,cost_hold_active,usage_json FROM requests WHERE id=?", id).Scan(&row.status, &row.phase, &code, &row.charge, &row.cost, &row.costReserved, &row.costHeld, &usage); err != nil {
		t.Fatal(err)
	}
	if code != nil {
		row.errorCode = *code
	}
	_ = json.Unmarshal(usage, &row.usage)
	return row
}

// TestRelayDeepSeekEndToEnd serves one DeepSeek model ID on both of
// DeepSeek's formats through the production store: a DeepSeek endpoint
// created through the admin API, its key, and a model carrying DeepSeek's
// reference and off-peak prices. Every request is settled durably: rows,
// attempts, ledger reasons by price period, the wallet and the key's spend
// move by exactly the charges and costs, and operators alone see DeepSeek's
// trace ID. It needs the DeepSeek store and admin API, and skips without them.
func TestRelayDeepSeekEndToEnd(t *testing.T) {
	f := newAPIFixture(t)
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		addr = os.Getenv("REDIS_ADDR")
	}
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR/REDIS_ADDR required for complete gateway integration")
	}
	redisClient := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD")})
	t.Cleanup(func() { redisClient.Close() })
	if err := redisClient.Ping(f.ctx).Err(); err != nil {
		t.Fatal(err)
	}
	admin := f.s.AdminAppURL
	endpointID, credentialID, modelID := f.prefix+"e_deepseek", f.prefix+"c_deepseek", f.prefix+"m_deepseek"
	f.endpoints = append(f.endpoints, endpointID)
	created := f.call(t, "POST", "/api/admin/endpoints", f.operatorCookie, admin, map[string]any{"id": endpointID, "name": "DeepSeek official", "provider": "deepseek", "base_url": "https://example.com", "auth_mode": "x-api-key", "enabled": true, "models": []string{}})
	if created.Code != http.StatusOK {
		t.Skipf("the admin API does not save DeepSeek endpoints yet: HTTP %d %s", created.Code, created.Body)
	}
	if e := decodeResponse[domain.Endpoint](t, created); e.Provider != domain.VendorDeepSeek || e.BaseURL != domain.DeepSeekOpenAIBase || e.AuthMode != "bearer" {
		t.Fatalf("saved endpoint %+v", e)
	}
	secret := "mock-deepseek-" + testID()
	var traces atomic.Int64
	upstream := relayDeepSeekUpstream(t, secret, &traces)
	var clock atomic.Value
	clock.Store(time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC))
	gateway := relay.New(isolatedE2ERepository{Store: f.db, prefix: f.prefix}, redisClient, true, true)
	gateway.UseTargets(func(e domain.Endpoint, protocol string) (string, string) {
		base, mode := e.Target(protocol)
		if e.IsDeepSeekRoute() {
			u, _ := url.Parse(base)
			base = upstream.URL + u.Path
		}
		return base, mode
	})
	gateway.SetIdentityKey([]byte("relay-deepseek-e2e-identity"))
	gateway.SetOffPeakState(f.db.DeepSeekOffPeakState)
	gateway.UseClock(func() time.Time { return clock.Load().(time.Time) })
	f.s.Redis, f.s.AllowPrivate, f.s.Relay = redisClient, true, gateway
	f.h = f.s.Handler()

	customer, customerCookie := f.verifiedCustomer(t, "deepseek")
	tenants := []string{f.operator.TenantID, customer.TenantID}
	t.Cleanup(func() {
		ctx := context.Background()
		for _, tenant := range tenants {
			_, _ = f.db.DB.ExecContext(ctx, "DELETE FROM request_payloads WHERE request_id IN (SELECT id FROM requests WHERE tenant_id=?)", tenant)
			_, _ = f.db.DB.ExecContext(ctx, "DELETE a FROM attempts a JOIN requests r ON r.id=a.request_id WHERE r.tenant_id=?", tenant)
			_, _ = f.db.DB.ExecContext(ctx, "DELETE FROM requests WHERE tenant_id=?", tenant)
			redisClient.Del(ctx, "rp:ds-review:"+tenant)
		}
	})
	f.credentials = append(f.credentials, credentialID)
	expectStatus(t, f.call(t, "POST", "/api/admin/credentials", f.operatorCookie, admin, map[string]any{"id": credentialID, "name": "DeepSeek mock", "endpoint_id": endpointID, "secret": secret, "quota_group": f.prefix + "deepseek", "enabled": true, "rpm": 1000, "tpm": 100000000, "max_concurrency": 10, "budget_micros": 100_000_000}), 200)

	f.models = append(f.models, modelID)
	model, err := f.db.CreateModel(f.ctx, domain.Model{ID: modelID, Name: "DeepSeek Flash", Provider: domain.VendorDeepSeek, UpstreamModel: "deepseek-flash", Enabled: true, BillingMode: domain.BillingMetered,
		InputRate: 300_000, OutputRate: 1_200_000, CachedRate: 6_000, CacheWriteRate: 300_000, CostInputRate: 300_000, CostOutputRate: 1_200_000, CostCachedRate: 6_000, CostCacheWriteRate: 300_000, MaxOutputTokens: domain.DeepSeekOutputLimit})
	if err != nil {
		t.Fatal(err)
	}
	priced := model
	priced.PricingReference = &domain.PriceReference{Provider: domain.VendorDeepSeek, Model: "deepseek-flash", SourceURL: "https://api-docs.deepseek.com/quick_start/pricing", SourceName: "DeepSeek official reference", CheckedAt: time.Now().UTC(), Hash: "e2e", Scope: "standard_text", MaxInputTokens: domain.DeepSeekContextWindow, AllPromptLengths: true}
	priced.OffPeak = &domain.OffPeakPrice{Schedule: domain.OffPeakScheduleDeepSeek, InputRate: 150_000, OutputRate: 600_000, CachedRate: 3_000, CacheWriteRate: 150_000, CostInputRate: 150_000, CostOutputRate: 600_000, CostCachedRate: 3_000, CostCacheWriteRate: 150_000}
	priced.ContextWindow, priced.OutputLimit, priced.InputModalities = domain.DeepSeekContextWindow, domain.DeepSeekOutputLimit, []string{"text", "image"}
	if _, err = f.db.UpdateModelPrices(f.ctx, []store.ModelPriceUpdate{{Model: priced, ExpectedVersion: model.Version}}); err != nil {
		t.Fatal(err)
	}

	issue := func(cookie *http.Cookie, origin string) string {
		t.Helper()
		w := f.call(t, "POST", "/api/keys", cookie, origin, map[string]any{"name": "DeepSeek", "rpm": 100, "models": []string{modelID}})
		expectStatus(t, w, 201)
		return decodeResponse[struct {
			Secret string `json:"secret"`
		}](t, w).Secret
	}
	operatorKey, customerKey := issue(f.operatorCookie, admin), issue(customerCookie, f.s.AppURL)
	expectStatus(t, f.call(t, "POST", "/api/admin/credits", f.operatorCookie, admin, map[string]any{"tenant_id": f.operator.TenantID, "amount_micros": 50_000_000, "reason": "DeepSeek E2E credit", "idempotency_key": f.prefix + "deepseek-funds"}), 200)
	if err = f.db.Credit(f.ctx, customer.TenantID, 50_000_000, "deepseek-e2e:"+f.prefix, "DeepSeek E2E credit"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		for _, scope := range []string{"tenant:" + f.operator.TenantID, "tenant:" + customer.TenantID, "credential:" + credentialID, "group:" + f.prefix + "deepseek"} {
			sum := sha256.Sum256([]byte(scope))
			if keys, _ := redisClient.Keys(ctx, "relay:"+hex.EncodeToString(sum[:16])+":*").Result(); len(keys) > 0 {
				redisClient.Del(ctx, keys...)
			}
		}
	})
	gatewayServer := httptest.NewServer(f.h)
	t.Cleanup(gatewayServer.Close)
	client := gatewayServer.Client()
	client.Timeout = 20 * time.Second
	send := func(key, path, body string) (int, string, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", gatewayServer.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		reply, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(reply), response.Header.Get("X-Request-Id")
	}
	balance := func(tenant string) (int64, int64) {
		t.Helper()
		var b, held int64
		if err := f.db.DB.QueryRowContext(f.ctx, "SELECT balance_micros,held_micros FROM wallets WHERE tenant_id=?", tenant).Scan(&b, &held); err != nil {
			t.Fatal(err)
		}
		return b, held
	}
	spend := func() (int64, int64) {
		t.Helper()
		var spent, held int64
		if err := f.db.DB.QueryRowContext(f.ctx, "SELECT spent_micros,held_micros FROM credentials WHERE id=?", credentialID).Scan(&spent, &held); err != nil {
			t.Fatal(err)
		}
		return spent, held
	}
	startBalance, _ := balance(f.operator.TenantID)
	model = priced

	// One model ID on every format, at a peak hour.
	chat := func(text string) string {
		return `{"model":"` + modelID + `","messages":[{"role":"user","content":"` + text + `"}]}`
	}
	var ids []string
	for _, tc := range []struct {
		name, path, body string
		usage            domain.Usage
		charge           int64
	}{
		{"Chat", "/openai/v1/chat/completions", chat("hi"), domain.Usage{InputTokens: 160, CachedTokens: 3456, OutputTokens: 13, ReasoningTokens: 10}, 85},
		{"Chat stream", "/openai/v1/chat/completions", `{"model":"` + modelID + `","stream":true,"messages":[{"role":"user","content":"hi"}]}`, domain.Usage{InputTokens: 38, OutputTokens: 15, ReasoningTokens: 12}, 30},
		{"Responses", "/openai/v1/responses", `{"model":"` + modelID + `","input":"hi"}`, domain.Usage{InputTokens: 38, OutputTokens: 22, ReasoningTokens: 19}, 38},
		{"Responses stream", "/openai/v1/responses", `{"model":"` + modelID + `","input":"hi","stream":true}`, domain.Usage{InputTokens: 38, OutputTokens: 14, ReasoningTokens: 11}, 29},
		{"Messages", "/anthropic/v1/messages?beta=true", `{"model":"` + modelID + `","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`, domain.Usage{InputTokens: 38, OutputTokens: 13, ReasoningTokens: 10}, 27},
		{"Messages stream", "/anthropic/messages", `{"model":"` + modelID + `","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, domain.Usage{InputTokens: 91, OutputTokens: 11, ReasoningTokens: 8}, 41},
	} {
		status, reply, id := send(operatorKey, tc.path, tc.body)
		if status != 200 {
			t.Fatalf("%s: HTTP %d %s", tc.name, status, reply)
		}
		row := relayDeepSeekRequest(t, f, id)
		u := row.usage
		if row.status != "completed" || row.phase != "settled" || row.costHeld || row.charge != tc.charge || row.cost != tc.charge || u.InputTokens != tc.usage.InputTokens || u.CachedTokens != tc.usage.CachedTokens || u.OutputTokens != tc.usage.OutputTokens || u.ReasoningTokens != tc.usage.ReasoningTokens || u.PricePeriod != domain.PricePeriodPeak {
			t.Fatalf("%s: row %+v", tc.name, row)
		}
		ids = append(ids, id)
	}
	// DeepSeek keeps no responses, so none is bound.
	var bound int
	if err = f.db.DB.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM resources WHERE tenant_id=?", f.operator.TenantID).Scan(&bound); err != nil || bound != 0 {
		t.Fatalf("%d responses bound: %v", bound, err)
	}

	// A Chat tool loop: the assistant's tool call comes back as content.
	status, reply, _ := send(operatorKey, "/openai/v1/chat/completions", chat("MARK:tool Lyon or Lille?"))
	if status != 200 || !strings.Contains(reply, "call_00_e2e") {
		t.Fatalf("tool call: HTTP %d %s", status, reply)
	}
	status, reply, _ = send(operatorKey, "/openai/v1/chat/completions", `{"model":"`+modelID+`","messages":[{"role":"user","content":"MARK:tool Lyon or Lille?"},{"role":"assistant","content":"","reasoning_content":"Lille is north.","tool_calls":[{"id":"call_00_e2e","type":"function","function":{"name":"get_weather","arguments":"{\"city\": \"Lille\"}"}}]},{"role":"tool","tool_call_id":"call_00_e2e","content":"{\"temp_c\":9}"}],"tools":[{"type":"function","function":{"name":"get_weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]}`)
	if status != 200 {
		t.Fatalf("tool result: HTTP %d %s", status, reply)
	}

	// count_tokens is never charged; its cost is recorded only when billed.
	for _, billed := range []bool{false, true} {
		gateway.UseCountTokensBilling(billed)
		status, reply, id := send(operatorKey, "/anthropic/v1/messages/count_tokens", `{"model":"`+modelID+`","messages":[{"role":"user","content":"hi"}]}`)
		if status != 200 || reply != `{"input_tokens":38}` {
			t.Fatalf("count_tokens: HTTP %d %s", status, reply)
		}
		row := relayDeepSeekRequest(t, f, id)
		cost := int64(0)
		if billed {
			// 38 tokens at $0.30 per million.
			cost = 12
		}
		if row.status != "completed" || row.phase != "settled" || row.charge != 0 || row.cost != cost || row.usage.InputTokens != 38 {
			t.Fatalf("count_tokens billed=%v: row %+v", billed, row)
		}
	}
	gateway.UseCountTokensBilling(false)

	// An invalid request costs nothing and holds nothing.
	status, _, invalid := send(operatorKey, "/openai/v1/chat/completions", chat("MARK:invalid"))
	if row := relayDeepSeekRequest(t, f, invalid); status != 400 || row.status != "failed" || row.errorCode != "upstream_400" || row.cost != 0 || row.charge != 0 || row.costHeld || row.phase != "settled" {
		t.Fatalf("invalid request: HTTP %d row %+v", status, row)
	}
	if _, held := spend(); held != 0 {
		t.Fatalf("the key still holds %d after an invalid request", held)
	}

	// Content review: the refused input is booked at the cache-hit price, for
	// the upstream cost and the customer charge alike.
	status, _, reviewed := send(operatorKey, "/openai/v1/chat/completions", chat("MARK:review"))
	review := relayDeepSeekRequest(t, f, reviewed)
	if status != 400 || review.status != "failed" || review.errorCode != "upstream_400" || review.usage.CostBasis != domain.CostBasisContentReview || review.cost <= 0 || review.charge != review.cost || review.costHeld {
		t.Fatalf("content review: HTTP %d row %+v", status, review)
	}

	// Off-peak, on a Saturday: half the price.
	clock.Store(time.Date(2026, 12, 12, 7, 0, 0, 0, time.UTC))
	status, _, offPeak := send(operatorKey, "/openai/v1/chat/completions", chat("hi"))
	if row := relayDeepSeekRequest(t, f, offPeak); status != 200 || row.charge != 43 || row.cost != 43 || row.usage.PricePeriod != domain.PricePeriodOffPeak {
		t.Fatalf("off-peak: HTTP %d row %+v", status, row)
	}
	var reason string
	if err = f.db.DB.QueryRowContext(f.ctx, "SELECT reason FROM ledger_entries WHERE reference=?", "request:"+offPeak).Scan(&reason); err != nil || !strings.Contains(reason, "DeepSeek off-peak") {
		t.Fatalf("ledger reason %q: %v", reason, err)
	}
	if err = f.db.DB.QueryRowContext(f.ctx, "SELECT reason FROM ledger_entries WHERE reference=?", "request:"+ids[0]).Scan(&reason); err != nil || !strings.Contains(reason, "DeepSeek peak") {
		t.Fatalf("ledger reason %q: %v", reason, err)
	}

	// Durable money: the wallet moved by exactly the charges, and the key spent
	// exactly the costs and holds nothing.
	var charged, costs, requests int64
	if err = f.db.DB.QueryRowContext(f.ctx, "SELECT COALESCE(SUM(charge_micros),0),COALESCE(SUM(cost_micros),0),COUNT(*) FROM requests WHERE tenant_id=?", f.operator.TenantID).Scan(&charged, &costs, &requests); err != nil {
		t.Fatal(err)
	}
	endBalance, held := balance(f.operator.TenantID)
	spent, keyHeld := spend()
	if startBalance-endBalance != charged || held != 0 || spent != costs || keyHeld != 0 || requests != 13 {
		t.Fatalf("wallet moved %d for %d charged (held %d); key spent %d for %d costs (held %d); %d requests", startBalance-endBalance, charged, held, spent, costs, keyHeld, requests)
	}
	var unsettled int
	if err = f.db.DB.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM attempts a JOIN requests r ON r.id=a.request_id WHERE r.tenant_id=? AND a.status<>'settled'", f.operator.TenantID).Scan(&unsettled); err != nil || unsettled != 0 {
		t.Fatalf("%d attempts unsettled: %v", unsettled, err)
	}
	// Settling again changes nothing.
	if err = f.db.Settle(f.ctx, ids[0], domain.Settlement{Status: "completed", Usage: domain.Usage{InputTokens: 1_000_000, Known: true}, ChargeMicros: 9_999, CostMicros: 9_999}); err != nil {
		t.Fatal(err)
	}
	if b, _ := balance(f.operator.TenantID); b != endBalance {
		t.Fatal("a repeated settlement moved the wallet")
	}
	if again, _ := spend(); again != spent {
		t.Fatal("a repeated settlement moved the key's spend")
	}

	// A stream the client cancels returns the customer's hold at once; the
	// upstream cost stays held until the bounded sweep.
	ctx, cancel := context.WithCancel(f.ctx)
	req, _ := http.NewRequestWithContext(ctx, "POST", gatewayServer.URL+"/openai/v1/chat/completions", strings.NewReader(`{"model":"`+modelID+`","stream":true,"messages":[{"role":"user","content":"MARK:hang"}]}`))
	req.Header.Set("Authorization", "Bearer "+operatorKey)
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	cancelled := response.Header.Get("X-Request-Id")
	if _, err = bufio.NewReader(response.Body).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	cancel()
	response.Body.Close()
	var row relayDeepSeekRow
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if row = relayDeepSeekRequest(t, f, cancelled); row.status != "in_progress" {
			break
		}
	}
	if row.status != "canceled" || row.errorCode != "client_disconnected" || row.charge != 0 || !row.costHeld || row.phase != "cost_bounding" {
		t.Fatalf("cancelled stream: row %+v", row)
	}
	if _, held := balance(f.operator.TenantID); held != 0 {
		t.Fatalf("the cancelled stream still holds %d of the wallet", held)
	}
	if _, keyHeld = spend(); keyHeld != row.costReserved {
		t.Fatalf("the key holds %d, want the cancelled stream's %d", keyHeld, row.costReserved)
	}

	// DeepSeek's trace ID is shown to operators only.
	status, reply, customerRequest := send(customerKey, "/openai/v1/chat/completions", chat("hi"))
	if status != 200 {
		t.Fatalf("customer request: HTTP %d %s", status, reply)
	}
	var operatorView, customerView domain.RequestDetail
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		operatorView = decodeResponse[domain.RequestDetail](t, f.call(t, "GET", "/api/requests/"+customerRequest, f.operatorCookie, admin, nil))
		if operatorView.PayloadStatus == domain.PayloadStored {
			break
		}
	}
	customerView = decodeResponse[domain.RequestDetail](t, f.call(t, "GET", "/api/requests/"+customerRequest, customerCookie, f.s.AppURL, nil))
	if operatorView.Payload == nil || !strings.HasPrefix(operatorView.Payload.UpstreamTraceID, "e2etrace") || customerView.Payload == nil || customerView.Payload.UpstreamTraceID != "" || customerView.Payload.Upstream != nil {
		t.Fatalf("operator payload %+v, customer payload %+v", operatorView.Payload, customerView.Payload)
	}
}
