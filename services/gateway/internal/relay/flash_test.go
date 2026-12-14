package relay

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/domain"
)

const beijingURL = "https://ws-example123.cn-beijing.maas.aliyuncs.com/apps/anthropic"

func beijingEndpoint() domain.Endpoint {
	return domain.Endpoint{ID: "bj", Provider: domain.VendorBailian, BaseURL: beijingURL, AuthMode: "bearer", Models: []string{dsFlash}, Enabled: true}
}

func TestBailianIsolationAndVerification(t *testing.T) {
	e := beijingEndpoint()
	c := domain.Credential{EndpointID: e.ID, Secret: discoverySecret}
	m := deepseekModel(dsFlash)
	called := 0
	client := &http.Client{Transport: discoveryRoundTrip(func(r *http.Request) (*http.Response, error) {
		called++
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.String() != beijingURL+countPath || str(object(b)["model"]) != domain.BailianFlashID || r.Header.Get("Authorization") != "Bearer "+discoverySecret || r.Header.Get("Anthropic-Version") != "2023-06-01" || r.Header.Get("X-Api-Key") != "" {
			t.Error("wrong verification target or authentication")
		}
		return discoveryResponse(200, `{"input_tokens":3}`, nil), nil
	})}
	got, err := discoverCredential(context.Background(), e, c, false, client)
	if err != nil || len(got.Models) != 1 || got.Models[0].ID != domain.BailianFlashID || got.Status != "verified" {
		t.Fatalf("discovery failed %v", err)
	}
	if !domain.Routable(m, e, "anthropic") || domain.Routable(m, e, "openai") || domain.Routable(deepseekModel(dsPro), e, "anthropic") {
		t.Fatal("bad Flash matrix")
	}
	alias := m
	alias.ID = "alias"
	wrong := m
	wrong.UpstreamModel = dsPro
	if domain.Routable(alias, e, "anthropic") || domain.Routable(wrong, e, "anthropic") {
		t.Fatal("model substitution")
	}
	bad := []domain.Endpoint{}
	for _, s := range []string{beijingURL + "/", beijingURL + "?x=1", beijingURL + "#frag", strings.Replace(beijingURL, "beijing", "shanghai", 1), strings.Replace(beijingURL, ".com/", ".com.evil.com/", 1), strings.Replace(beijingURL, ".com/", ".com:443/", 1), strings.Replace(beijingURL, "ws-", "user@ws-", 1), strings.Replace(beijingURL, "https", "http", 1), domain.DeepSeekAnthropicBase} {
		x := e
		x.BaseURL = s
		bad = append(bad, x)
	}
	x := e
	x.AuthMode = "x-api-key"
	bad = append(bad, x)
	x = e
	x.Models = []string{"*"}
	bad = append(bad, x)
	x = e
	x.Models = []string{dsFlash, dsPro}
	bad = append(bad, x)
	for _, b := range bad {
		if domain.Routable(m, b, "anthropic") {
			t.Error("unsafe route accepted")
		}
		if _, err := discoverCredential(context.Background(), b, c, false, client); err == nil {
			t.Error("unsafe verification")
		}
	}
	c.EndpointID = "another"
	if _, err := discoverCredential(context.Background(), e, c, false, client); err == nil || called != 1 {
		t.Fatal("misdirected discovery")
	}
}

func flashFixture(t *testing.T, respond http.HandlerFunc) (*Handler, *fakeRepo, *fakeLimiter) {
	h, f, l := deepseekFixture(t, nil)
	f.endpoints = append(f.endpoints, beijingEndpoint())
	cred := f.credentials[0]
	cred.ID = "bj-key"
	cred.Secret = "bj-secret"
	cred.QuotaGroup = "bj-account"
	cred.EndpointID = "bj"
	f.credentials = append(f.credentials, cred)
	srv := httptest.NewServer(respond)
	t.Cleanup(srv.Close)
	h.target = func(e domain.Endpoint, proto string) (string, string) {
		base, auth := e.Target(proto)
		u, _ := url.Parse(base)
		return srv.URL + u.Path, auth
	}
	return h, f, l
}

const flashUsage = `{"input_tokens":17,"cache_read_input_tokens":1024,"cache_creation_input_tokens":8,"output_tokens":4,"prompt_tokens_details":{"cached_tokens":1024}}`

func TestFlashStickySessionsAndFailover(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("needs test Redis")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	var refuse atomic.Int32
	calls := make(chan string, 20)
	const system = `[{"type":"text","text":"stable prefix","cache_control":{"type":"ephemeral"}}]`
	h, f, l := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		obj := object(body)
		route, secret, model, prefix := "ds", "upstream-secret", dsFlash, "/anthropic"
		if strings.HasPrefix(r.URL.Path, "/apps/") {
			route, secret, model, prefix = "bj", "bj-secret", domain.BailianFlashID, "/apps/anthropic"
		}
		calls <- route
		if r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Anthropic-Version") != "2023-06-01" || r.Header.Get("Anthropic-Beta") != "" || r.Header.Get("X-Claude-Code-Session-Id") != "" || str(obj["model"]) != model || string(obj["system"]) != system || bytes.Contains(body, []byte("session_id")) {
			t.Error("wrong secret, protocol, alias or prefix")
		}
		if status := refuse.Swap(0); route == "ds" && status > 0 {
			http.Error(w, "private failure", int(status))
			return
		}
		if r.URL.Path == prefix+countPath {
			fmt.Fprint(w, `{"input_tokens":123}`)
			return
		}
		if r.URL.Path != prefix+"/v1/messages" {
			t.Errorf("unexpected target %s", r.URL.Path)
		}
		if string(obj["stream"]) == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg\",\"model\":%q,\"usage\":%s}}\n\n", model, flashUsage)
			fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"cache_read_input_tokens\":0,\"output_tokens\":7}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
			return
		}
		fmt.Fprintf(w, `{"id":"msg","type":"message","model":%q,"content":[],"usage":%s}`, model, flashUsage)
	})
	h.affinity = client
	f.key.ID = fmt.Sprintf("flash-test-%d", time.Now().UnixNano())
	l.loads = map[string]float64{"credential:bj-key": .8}
	for _, id := range []string{"A", "B", ""} {
		key := flashSession(h.identityKey, f.key, http.Header{"X-Claude-Code-Session-Id": {id}}, "")
		defer client.Del(context.Background(), key)
	}
	run := func(id, kind, want string) {
		t.Helper()
		meta, _ := json.Marshal(`{"device_id":"device","session_id":"` + id + `"}`)
		fields := `,"max_tokens":20`
		path := "/anthropic/v1/messages"
		if kind == "stream" {
			fields += `,"stream":true`
		}
		if kind == "count" {
			fields = ""
			path += "/count_tokens"
		}
		w := serveSticky(h, path+"?beta=true", `{"model":"deepseek-flash","metadata":{"user_id":`+string(meta)+`},"system":`+system+`,"messages":[{"role":"user","content":"hello"}]`+fields+`}`)
		var got string
		for len(calls) > 0 {
			got += <-calls
		}
		if kind == "retry" {
			if w.Code != 429 || got != want || w.Header().Get("Retry-After") == "" {
				t.Fatalf("retry expected %q got %q HTTP %d", want, got, w.Code)
			}
			return
		}
		if w.Code != 200 || got != want || strings.Contains(w.Body.String(), domain.BailianFlashID) || strings.Contains(w.Body.String(), "private failure") {
			t.Fatalf("session %q %s wanted %s got %s HTTP %d %.310s", id, kind, want, got, w.Code, w.Body.String())
		}
		u := f.settlements[len(f.settlements)-1].Usage
		if (u.UpstreamVendor == domain.VendorBailian) != strings.HasSuffix(want, "bj") {
			t.Fatal("incorrect final provider in request audit")
		}
		if kind == "count" {
			if u.InputTokens != 123 {
				t.Error("count lost")
			}
			return
		}
		if !u.Known || u.InputTokens != 17 || u.CachedTokens != 1024 || u.CacheWriteTokens != 8 || (kind == "stream" && u.OutputTokens != 7) || !strings.Contains(w.Body.String(), dsFlash) {
			t.Fatalf("lost usage or alias %+v %.300s", u, w.Body.String())
		}
	}
	run("A", "message", "ds")
	l.loads = map[string]float64{"credential:ds-key": .7}
	run("A", "stream", "ds")
	run("B", "message", "bj")
	l.loads = map[string]float64{"credential:bj-key": .9}
	run("B", "count", "bj")
	run("B", "stream", "bj")
	refuse.Store(429)
	run("A", "retry", "ds")
	run("A", "message", "ds")
	refuse.Store(402)
	run("A", "message", "dsbj")
	run("A", "message", "bj")
	run("", "message", "ds")
	l.loads = map[string]float64{"credential:ds-key": .9}
	run("", "message", "ds")
	l.denied = map[string]bool{"credential:bj-key": true}
	run("B", "retry", "")
	l.denied = nil
	run("B", "message", "bj")
	key := flashSession(h.identityKey, f.key, nil, "user_x_session_B")
	if ttl := client.TTL(context.Background(), key).Val(); ttl < flashAffinityTTL-time.Minute || ttl > flashAffinityTTL {
		t.Errorf("bad ttl: %v", ttl)
	}
	other := f.key
	other.ID += "2"
	if key == flashSession(h.identityKey, other, nil, "user_x_session_B") {
		t.Error("device key collision")
	}
}

func TestFlashLargeToolImages(t *testing.T) {
	var hits atomic.Int32
	h, f, _ := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		n := bytes.Count(b, []byte("image/png"))
		if n == 21 && !strings.HasPrefix(r.URL.Path, "/anthropic/") {
			t.Error("extended image count sent to a non-official route")
		}
		if (n != 20 && n != 21) || len(b) < 5800000 || !bytes.Contains(b, []byte(strings.Repeat("x", 300000))) {
			t.Error("lost images or context")
		}
		if strings.HasSuffix(r.URL.Path, "count_tokens") {
			fmt.Fprint(w, `{"input_tokens":103000}`)
			return
		}
		fmt.Fprintf(w, `{"model":%q,"type":"message","usage":%s}`, str(object(b)["model"]), flashUsage)
	})
	im := image.NewRGBA(image.Rect(0, 0, 280, 280))
	_, _ = rand.New(rand.NewSource(42)).Read(im.Pix)
	for i := 3; i < len(im.Pix); i += 4 {
		im.Pix[i] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	img := `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + base64.StdEncoding.EncodeToString(buf.Bytes()) + `"}}`
	body := func(n, length int, model string) string {
		return `{"model":"` + model + `","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[` + strings.Repeat(img+",", n) + `{"type":"text","text":"` + strings.Repeat("x", length) + `"}]}]}]}`
	}
	big := body(20, 300000, dsFlash)
	t.Logf("body %d, validated base64 %d, 20 images", len(big), 20*base64.StdEncoding.EncodedLen(buf.Len()))
	check := func(path, b string, status int) {
		t.Helper()
		w := serve(h, path, b)
		if w.Code != status || h.largeRequests.Load() != 0 {
			t.Fatalf("wanted %d, got %d %.250s", status, w.Code, w.Body.String())
		}
	}
	path := "/anthropic" + countPath
	check(path, big, 200)
	extended := body(21, 300000, dsFlash)
	check(path, extended, 200)
	check("/anthropic/v1/messages", strings.Replace(extended, `{"model"`, `{"max_tokens":16,"model"`, 1), 200)
	h.largeRequests.Store(maxLargeRequests)
	if w := serve(h, path, big); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || h.largeRequests.Load() != maxLargeRequests {
		t.Fatal("large request capacity guard")
	}
	h.largeRequests.Store(0)
	f.credentials[0].Enabled = false
	check("/anthropic/v1/messages", strings.Replace(big, `{"model"`, `{"max_tokens":16,"model"`, 1), 200)
	check(path, extended, 503) // Only Bailian remains.
	check(path, body(1, maxRequestBytes, dsFlash), 400)
	check(path, body(0, flashBodyLimit, dsFlash), 400)
	check(path, body(10, 100, dsPro), 400)
	check("/openai/v1/chat/completions", big, 400)
	f.key.Models = []string{dsPro}
	check(path, big, 400)
	if hits.Load() != 4 {
		t.Fatal("unexpected forwarding")
	}
}

func TestFlashNoCrossProtocolOrErrorLeak(t *testing.T) {
	var hits atomic.Int32
	h, f, _ := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/apps/anthropic/v1/messages" || r.Header.Get("Authorization") != "Bearer bj-secret" {
			t.Error("unexpected target")
		}
		http.Error(w, "bj-secret workspace failure", 400)
	})
	f.credentials[0].Enabled = false
	w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"ok"}],"max_tokens":10}`)
	if w.Code == 200 || hits.Load() != 0 {
		t.Fatal("OpenAI sent to Bailian")
	}
	w = serve(h, "/anthropic/v1/messages", `{"model":"deepseek-flash","messages":[{"role":"user","content":"ok"}],"max_tokens":10}`)
	saved, _ := json.Marshal(f.payloads)
	if hits.Load() != 1 || w.Code != 400 || strings.Contains(w.Body.String(), "bj-secret") || bytes.Contains(saved, []byte("bj-secret")) {
		t.Fatalf("error leakage or invalid routing HTTP %d", w.Code)
	}
}

func TestFlashStreamNeverReplaysPartialOutput(t *testing.T) {
	var hits atomic.Int32
	h, f, l := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":%q,\"usage\":%s}}\n\n", domain.BailianFlashID, flashUsage)
		fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"message\":\"bj-secret unexpected fault\"}}\n\n")
	})
	l.loads = map[string]float64{"credential:ds-key": .8}
	w := serve(h, "/anthropic/v1/messages", `{"model":"deepseek-flash","messages":[{"role":"user","content":"ok"}],"max_tokens":10,"stream":true}`)
	if hits.Load() != 1 || len(f.settlements) != 1 || f.settlements[0].Status != "failed" || !strings.Contains(w.Body.String(), "event: error") || strings.Contains(w.Body.String(), "bj-secret") {
		t.Fatalf("stream failure: %d calls, HTTP %d", hits.Load(), w.Code)
	}
}

func TestFlashImageCounts(t *testing.T) {
	h, f, _ := deepseekFixture(t, nil)
	pngBlock := imageBlock("png", fixtureImage(t, "png", 16, 16))
	for _, tc := range []struct {
		provider, path, field string
		block                 any
	}{
		{"anthropic", "/v1/messages", "messages", pngBlock},
		{"anthropic", countPath, "messages", pngBlock},
		{"openai", "/v1/chat/completions", "messages", map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://example.com/a.png"}}},
		{"openai", "/v1/responses", "input", map[string]any{"type": "input_image", "image_url": "https://example.com/a.png"}},
	} {
		for _, n := range []int{20, 21, 600, 601} {
			t.Run(fmt.Sprintf("%s/%d", tc.path, n), func(t *testing.T) {
				blocks := make([]any, n)
				for i := range blocks {
					blocks[i] = tc.block
				}
				body, err := json.Marshal(map[string]any{"model": dsFlash, tc.field: imageMessages(blocks...)})
				if err != nil {
					t.Fatal(err)
				}
				p := plan{key: f.key, provider: tc.provider, path: tc.path, count: tc.path == countPath}
				err = h.prepare(httptest.NewRequest("POST", tc.path, bytes.NewReader(body)), &p, f.models)
				if n > 600 {
					if err == nil || !strings.Contains(err.Error(), "600 image limit") {
						t.Fatalf("over limit: %v", err)
					}
					return
				}
				if err != nil || p.inputImages != n || p.input < int64(n)*domain.DeepSeekImageTokens {
					t.Fatalf("got images=%d input=%d err=%v", p.inputImages, p.input, err)
				}
			})
		}
	}
}
