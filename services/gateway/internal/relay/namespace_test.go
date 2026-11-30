package relay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// codexNamespace is a namespace tool Codex 0.170 sent: its sub-agent tools
// under one name, as DeepSeek's model catalog (multi_agent_version v2, the
// "collaboration" tools) or a catalog without it (the "multi_agent_v1" tools)
// makes it send them.
func codexNamespace(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "codex", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// sameJSON fails unless got and want hold the same JSON value.
func sameJSON(t *testing.T, got json.RawMessage, want string) {
	t.Helper()
	var a, b any
	if json.Unmarshal(got, &a) != nil || json.Unmarshal([]byte(want), &b) != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("forwarded %.300s, want %.300s", got, want)
	}
}

// A Responses namespace tool whose tools are all function tools, the way
// Codex sends its sub-agent tools, is served for every vendor's model and
// forwarded unchanged. Its tool definitions are not inspected, though they
// name fields such as image_url.
func TestNamespaceOfFunctionToolsIsServed(t *testing.T) {
	tools := `[{"type":"function","name":"exec_command","parameters":{"type":"object"}},` + codexNamespace(t, "namespace_collaboration.json") + `,` + codexNamespace(t, "namespace_multi_agent_v1.json") + `]`
	up := newRecorder(t, 200, "application/json", `{"id":"resp_1","status":"completed","usage":{"input_tokens":20,"output_tokens":4}}`)
	h, f := fixture("openai", up.server.URL)
	if w := serve(h, "/openai/v1/responses", `{"model":"model","input":"hi","tools":`+tools+`}`); w.Code != 200 {
		t.Fatalf("OpenAI model: HTTP %d %s", w.Code, w.Body)
	}
	sameJSON(t, up.last().body["tools"], tools)
	if s := f.settlements[0]; s.Status != "completed" {
		t.Fatalf("OpenAI model settlement %+v", s)
	}
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekFile(t, "resp.out")))
	dh, df, _ := deepseekFixture(t, d)
	for _, model := range []string{dsFlash, dsPro} {
		if w := serve(dh, "/openai/v1/responses", `{"model":"`+model+`","input":"hi","stream":false,"tools":`+tools+`}`); w.Code != 200 {
			t.Fatalf("%s: HTTP %d %s", model, w.Code, w.Body)
		}
		sameJSON(t, d.last(t).body["tools"], tools)
	}
	if len(df.settlements) != 2 || df.settlements[1].Status != "completed" {
		t.Fatalf("DeepSeek settlements %+v", df.settlements)
	}
}

// A namespace that holds anything but function tools keeps the refusal of
// built-in tools, and the tools in it are checked as a function tool is at
// the top level. Chat Completions and Messages refuse a namespace as before.
func TestNamespaceRefusals(t *testing.T) {
	functions := `{"type":"namespace","name":"collaboration","tools":[{"type":"function","name":"spawn_agent","parameters":{"type":"object"}}]}`
	for _, tc := range []struct{ name, path, tools, want string }{
		{"web search inside", "/v1/responses", `[{"type":"namespace","name":"n","tools":[{"type":"function","name":"f"},{"type":"web_search"}]}]`, "built-in tools are not supported"},
		{"custom tool inside", "/v1/responses", `[{"type":"namespace","name":"n","tools":[{"type":"custom","name":"apply_patch"}]}]`, "built-in tools are not supported"},
		{"namespace inside", "/v1/responses", `[{"type":"namespace","name":"n","tools":[{"type":"namespace","name":"inner","tools":[{"type":"function","name":"f"}]}]}]`, "built-in tools are not supported"},
		{"image generation inside", "/v1/responses", `[{"type":"namespace","name":"n","tools":[{"type":"image_generation"}]}]`, "built-in tools are not supported"},
		{"DeepSeek web tool inside", "/v1/responses", `[{"type":"namespace","name":"n","tools":[{"type":"deepseek_web_search"}]}]`, "built-in tools are not supported"},
		{"tool without a type inside", "/v1/responses", `[{"type":"namespace","name":"n","tools":[{"name":"f"}]}]`, "built-in tools are not supported"},
		{"no tools", "/v1/responses", `[{"type":"namespace","name":"n"}]`, "built-in tools are not supported"},
		{"null tools", "/v1/responses", `[{"type":"namespace","name":"n","tools":null}]`, "built-in tools are not supported"},
		{"tools not a list", "/v1/responses", `[{"type":"namespace","name":"n","tools":{"type":"function","name":"f"}}]`, "built-in tools are not supported"},
		{"tool not an object", "/v1/responses", `[{"type":"namespace","name":"n","tools":["f"]}]`, "built-in tools are not supported"},
		{"remote function inside", "/v1/responses", `[{"type":"namespace","name":"n","tools":[{"type":"function","name":"f","server_label":"x"}]}]`, "remote tools are not supported"},
		{"remote namespace", "/v1/responses", `[{"type":"namespace","name":"n","server_label":"x","tools":[{"type":"function","name":"f"}]}]`, "remote tools are not supported"},
		{"Chat Completions", "/v1/chat/completions", "[" + functions + "]", "built-in tools are not supported"},
		{"Messages", "/v1/messages", "[" + functions + "]", "built-in tools are not supported"},
		{"count_tokens", "/v1/messages/count_tokens", "[" + functions + "]", "built-in tools are not supported"},
	} {
		for _, policy := range []contentPolicy{{}, {deepseek: true}} {
			err := policy.capabilities(map[string]json.RawMessage{"tools": json.RawMessage(tc.tools)}, tc.path)
			if err == nil || err.Error() != tc.want {
				t.Errorf("%s (DeepSeek %v): %v, want %q", tc.name, policy.deepseek, err, tc.want)
			}
		}
	}
	for _, policy := range []contentPolicy{{}, {deepseek: true}} {
		if err := policy.capabilities(map[string]json.RawMessage{"tools": json.RawMessage("[" + functions + `,{"type":"namespace","name":"empty","tools":[]}]`)}, "/v1/responses"); err != nil {
			t.Errorf("namespaces of function tools (DeepSeek %v): %v", policy.deepseek, err)
		}
	}
	// A refused namespace reserves nothing and reaches no upstream.
	up := newRecorder(t, 200, "application/json", `{"id":"resp_1","status":"completed","usage":{"input_tokens":20,"output_tokens":4}}`)
	h, f := fixture("openai", up.server.URL)
	w := serve(h, "/openai/v1/responses", `{"model":"model","input":"hi","tools":[{"type":"namespace","name":"n","tools":[{"type":"file_search","vector_store_ids":["vs_1"]}]}]}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "built-in tools are not supported") || len(f.reservations) != 0 || up.count() != 0 {
		t.Fatalf("HTTP %d %s, %d reservations, %d upstream calls", w.Code, w.Body, len(f.reservations), up.count())
	}
}
