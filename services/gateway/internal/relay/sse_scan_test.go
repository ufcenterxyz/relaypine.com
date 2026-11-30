package relay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
)

// r1Completed is the response.completed event of DeepSeek's live Responses
// stream R1 (deepseek-flash, round 2 probe): its usage is not the last member.
const r1Completed = `{"type":"response.completed","response":{"id":"66ee9976-716a-4731-8f0f-a57f5608132a","object":"response","created_at":1796037634,"status":"completed","background":false,"completed_at":1796037635,"content_filters":null,"error":null,"frequency_penalty":0.0,"incomplete_details":null,"instructions":null,"max_output_tokens":64,"max_tool_calls":null,"model":"deepseek-flash","moderation":null,"output":[{"type":"reasoning","id":"1649d177-41f0-4a7c-99b1-26d993685b8d","status":"completed","content":[{"type":"reasoning_text","text":"We need answer single word pong. Need comply."}],"summary":[],"encrypted_content":"66ee9976-716a-4731-8f0f-a57f5608132a-0"},{"type":"message","id":"a90fd914-c6d3-49ca-b8b3-70c526c0af44","status":"completed","content":[{"type":"output_text","annotations":[],"logprobs":[],"text":"pong"}],"phase":"final_answer","role":"assistant"}],"parallel_tool_calls":true,"presence_penalty":0.0,"previous_response_id":null,"prompt_cache_key":null,"prompt_cache_retention":null,"reasoning":{"effort":null,"summary":null},"safety_identifier":null,"service_tier":"default","store":false,"temperature":1.0,"text":{"format":{"type":"text"},"verbosity":null},"tool_choice":"auto","tools":[],"top_logprobs":0,"top_p":1.0,"truncation":"disabled","usage":{"input_tokens":38,"input_tokens_details":{"cached_tokens":0},"output_tokens":14,"output_tokens_details":{"reasoning_tokens":11},"total_tokens":52},"user":null,"metadata":{}},"sequence_number":25}`

// responsesPaths are the values that settle a Responses stream event.
var responsesPaths = []string{"type", "error", "usage", "response.id", "response.status", "response.usage", "response.error"}

func scanAll(t *testing.T, paths []string, limit int, pieces ...string) (map[string]json.RawMessage, error) {
	t.Helper()
	s := newSSEUsageScanner(paths, limit)
	for _, piece := range pieces {
		n, err := s.Write([]byte(piece))
		if err != nil {
			if n >= len(piece) {
				t.Fatalf("Write reported %d of %d bytes with %v", n, len(piece), err)
			}
			if _, again := s.Write([]byte("}")); again != err {
				t.Fatalf("Write after %v returned %v", err, again)
			}
			if _, again := s.Finish(); again != err {
				t.Fatalf("Finish after %v returned %v", err, again)
			}
			return nil, err
		}
		if n != len(piece) {
			t.Fatalf("Write reported %d of %d bytes", n, len(piece))
		}
	}
	return s.Finish()
}

func wantKept(t *testing.T, got map[string]json.RawMessage, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("kept %d values %s, want %d", len(got), sseCompact(got), len(want))
	}
	for path, value := range want {
		if string(got[path]) != value {
			t.Errorf("%s = %s, want %s", path, got[path], value)
		}
	}
}

func TestSSEUsageScannerKeepsTheLiveTerminalEvent(t *testing.T) {
	// The kept bytes are exactly the ones encoding/json sees for each value.
	var event struct {
		Type     json.RawMessage
		Response map[string]json.RawMessage
	}
	if err := json.Unmarshal([]byte(r1Completed), &event); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"type": string(event.Type), "response.id": string(event.Response["id"]), "response.status": string(event.Response["status"]),
		"response.usage": string(event.Response["usage"]), "response.error": string(event.Response["error"])}
	if want["response.usage"] != `{"input_tokens":38,"input_tokens_details":{"cached_tokens":0},"output_tokens":14,"output_tokens_details":{"reasoning_tokens":11},"total_tokens":52}` || want["response.error"] != "null" {
		t.Fatalf("fixture changed: %v", want)
	}
	whole, err := scanAll(t, responsesPaths, 64<<10, r1Completed)
	if err != nil {
		t.Fatal(err)
	}
	wantKept(t, whole, want)
	// Split at every byte boundary, and one byte at a time.
	for i := 0; i <= len(r1Completed); i++ {
		got, err := scanAll(t, responsesPaths, 64<<10, r1Completed[:i], r1Completed[i:])
		if err != nil {
			t.Fatalf("split at %d: %v", i, err)
		}
		wantKept(t, got, want)
	}
	s := newSSEUsageScanner(responsesPaths, 64<<10)
	if _, err := io.Copy(s, iotest.OneByteReader(strings.NewReader(r1Completed))); err != nil {
		t.Fatal(err)
	}
	got, err := s.Finish()
	if err != nil {
		t.Fatal(err)
	}
	wantKept(t, got, want)
	// What the stream tracker then reads.
	var compact struct {
		Type     string `json:"type"`
		Response struct {
			ID     string          `json:"id"`
			Status string          `json:"status"`
			Error  json.RawMessage `json:"error"`
			Usage  struct {
				InputTokens  int64 `json:"input_tokens"`
				OutputTokens int64 `json:"output_tokens"`
			} `json:"usage"`
		} `json:"response"`
	}
	out := sseCompact(got)
	if err := json.Unmarshal(out, &compact); err != nil || compact.Type != "response.completed" || compact.Response.ID != "66ee9976-716a-4731-8f0f-a57f5608132a" ||
		compact.Response.Status != "completed" || string(compact.Response.Error) != "null" || compact.Response.Usage.InputTokens != 38 || compact.Response.Usage.OutputTokens != 14 {
		t.Fatalf("compact event %s: %v", out, err)
	}
}

func TestSSEUsageScannerPaths(t *testing.T) {
	for _, c := range []struct {
		name, input string
		want        map[string]string
	}{
		{"usage first", `{"response":{"usage":{"input_tokens":1},"status":"completed","id":"r"},"type":"response.completed"}`,
			map[string]string{"type": `"response.completed"`, "response.usage": `{"input_tokens":1}`, "response.status": `"completed"`, "response.id": `"r"`}},
		{"whitespace and newlines", "{ \"type\" :\n \"t\" ,\n \"response\" : { \"usage\" : { \"a\" : [ 1 , 2 ] } \n } }",
			map[string]string{"type": `"t"`, "response.usage": `{ "a" : [ 1 , 2 ] }`}},
		{"escapes in values", `{"type":"a\"b\\cé\n","response":{"id":"x\"}y","usage":{"note":"}]\"[{"}}}`,
			map[string]string{"type": `"a\"b\\cé\n"`, "response.id": `"x\"}y"`, "response.usage": `{"note":"}]\"[{"}`}},
		{"escaped keys", `{"type":"t","response":{"usage":{"n":1}}}`,
			map[string]string{"type": `"t"`, "response.usage": `{"n":1}`}},
		{"a key with a dot is one key", `{"response.usage":{"n":1},"response":{"usage.x":1}}`, map[string]string{}},
		{"nested usage objects", `{"usage":{"prompt_tokens":3,"prompt_tokens_details":{"cached_tokens":2,"more":{"deep":[{"x":null}]}}}}`,
			map[string]string{"usage": `{"prompt_tokens":3,"prompt_tokens_details":{"cached_tokens":2,"more":{"deep":[{"x":null}]}}}`}},
		{"arrays are never descended", `{"response":{"output":[{"usage":{"x":1}},{"response":{"usage":2}}],"usage":{"y":2}},"list":[{"type":"no"}],"type":"yes"}`,
			map[string]string{"type": `"yes"`, "response.usage": `{"y":2}`}},
		{"a kept array", `{"usage":[1,{"a":"b"},[]],"type":[]}`, map[string]string{"usage": `[1,{"a":"b"},[]]`, "type": `[]`}},
		{"scalars", `{"type":-12.5e+3,"error":true,"usage":false,"response":{"id":0,"status":null,"error":1E-2}}`,
			map[string]string{"type": `-12.5e+3`, "error": `true`, "usage": `false`, "response.id": `0`, "response.status": `null`, "response.error": `1E-2`}},
		{"the last repeated key wins", `{"type":"a","type":"b","response":{"usage":{"n":1},"usage":{"n":2}}}`,
			map[string]string{"type": `"b"`, "response.usage": `{"n":2}`}},
		{"response is not an object", `{"response":"text","type":"x"}`, map[string]string{"type": `"x"`}},
		{"other members of any shape", `{"a":{"b":{"c":[[[{"d":"e"}]]]}},"f":"😀","g":-0,"h":0.5,"i":[],"j":{}}`, map[string]string{}},
		{"error event", `{"type":"error","error":{"type":"server_error","message":"x"},"sequence_number":3}`,
			map[string]string{"type": `"error"`, "error": `{"type":"server_error","message":"x"}`}},
		{"trailing whitespace", "{\"type\":\"t\"} \r\n\t", map[string]string{"type": `"t"`}},
		{"empty object", `{}`, map[string]string{}},
	} {
		got, err := scanAll(t, responsesPaths, 1<<10, c.input)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		wantKept(t, got, c.want)
		var std map[string]any
		if json.Unmarshal([]byte(c.input), &std) != nil {
			t.Errorf("%s: encoding/json refuses the input", c.name)
		}
	}
}

func TestSSEUsageScannerRefusesMalformedInput(t *testing.T) {
	for _, input := range []string{
		`{"a":}`, `{"a" 1}`, `{"a":1,}`, `{,}`, `{"a":1 "b":2}`, `{"a":01}`, `{"a":1.}`, `{"a":.5}`, `{"a":-}`, `{"a":-a}`, `{"a":1e}`, `{"a":1e+}`,
		`{"a":1.2.3}`, `{"a":+1}`, `{"a":trux}`, `{"a":nul}`, `{"a":True}`, `{"a":"\x"}`, `{"a":"\u12g4"}`, "{\"a\":\"line\nbreak\"}", "{\"a\":\"tab\tx\"}",
		`{"a":[1,]}`, `{"a":[1 2]}`, `{"a":[,1]}`, `{"a":1]`, `{"a":[1}`, `{"a":1}}`, `{"a":1} x`, `{"a":1}{}`, `{a:1}`, `{'a':1}`, `{"a":'b'}`,
		"\ufeff{}", `{"type":"x"` + "\x00" + `}`, `{"a":NaN}`, `{"a":Infinity}`, `{"a":0x10}`,
	} {
		if _, err := scanAll(t, responsesPaths, 1<<10, input); err == nil {
			t.Errorf("accepted %q", input)
		} else if json.Valid([]byte(input)) {
			t.Errorf("refused %q, which encoding/json accepts", input)
		}
	}
	for _, input := range []string{"", "  ", `{`, `{"type":"response.completed","response":{"usage":{"input_tokens":1`, `{"a":tru`, `{"a":1`, `{"a":"x`, `{"a":"\u12`, `{"a":12`} {
		_, err := scanAll(t, responsesPaths, 1<<10, input)
		if !errors.Is(err, errSSEScanIncomplete) {
			t.Errorf("%q: %v, want incomplete", input, err)
		}
	}
	// Valid JSON, but not an object.
	for _, input := range []string{`[{"type":"x"}]`, `[1]`, `"str"`, `1`, `null`, ` true`} {
		if _, err := scanAll(t, responsesPaths, 1<<10, input); !errors.Is(err, errSSEScanNotObject) {
			t.Errorf("%q: %v", input, err)
		}
	}
	deep := `{"a":` + strings.Repeat("[", sseScanMaxDepth) + strings.Repeat("]", sseScanMaxDepth) + `}`
	if _, err := scanAll(t, responsesPaths, 1<<10, deep); !errors.Is(err, errSSEScanTooDeep) {
		t.Errorf("nesting beyond the limit: %v", err)
	}
	fits := `{"a":` + strings.Repeat("[", sseScanMaxDepth-1) + strings.Repeat("]", sseScanMaxDepth-1) + `}`
	if _, err := scanAll(t, responsesPaths, 1<<10, fits); err != nil {
		t.Errorf("nesting at the limit: %v", err)
	}
}

func TestSSEUsageScannerBoundsKeptValues(t *testing.T) {
	value := `{"input_tokens":12345}` // 22 bytes
	if got, err := scanAll(t, responsesPaths, len(value), `{"usage":`+value+`}`); err != nil || string(got["usage"]) != value {
		t.Fatalf("a value at the limit: %v", err)
	}
	if _, err := scanAll(t, responsesPaths, len(value)-1, `{"usage":`+value+`}`); !errors.Is(err, errSSEScanTooLarge) {
		t.Fatalf("a value above the limit: %v", err)
	}
	long := `"` + strings.Repeat("x", 100) + `"`
	if _, err := scanAll(t, responsesPaths, 50, `{"type":`+long+`}`, ``); !errors.Is(err, errSSEScanTooLarge) {
		t.Fatalf("a long kept string: %v", err)
	}
	// Values that are not kept have no limit, and neither have keys, which
	// never match once longer than any path's key could be.
	key := strings.Repeat("k", 10000)
	got, err := scanAll(t, responsesPaths, 50, `{"instructions":`+long+`,"`+key+`":1,"response":{"`+key+`":{"usage":1},"usage":2}}`)
	if err != nil || string(got["response.usage"]) != "2" || len(got) != 1 {
		t.Fatalf("long keys and values: %v %v", got, err)
	}
	if _, err := scanAll(t, responsesPaths, 50, `{"instructions":`+long+`"`+`}`); !errors.Is(err, errSSEScanMalformed) {
		t.Fatalf("a long string followed by a quote: %v", err)
	}
	// An escaped key is decoded before it is matched, even near the limit:
	// "usage" escaped in full is 32 bytes.
	if got, err := scanAll(t, []string{"usage"}, 50, `{"usage":7}`); err != nil || string(got["usage"]) != "7" {
		t.Fatalf("escaped key: %v %v", got, err)
	}
}

// TestSSEUsageScannerMemoryIsBounded scans a response.completed event whose
// echoed instructions are 20 MiB: the scanner keeps the usage and allocates
// far less than the event's size.
func TestSSEUsageScannerMemoryIsBounded(t *testing.T) {
	const size = 20 << 20
	prefix := `{"type":"response.completed","response":{"id":"r1","status":"completed","instructions":"`
	suffix := `","tools":[{"type":"function","name":"f","parameters":{"type":"object"}}],"usage":{"input_tokens":5000000,"output_tokens":7},"metadata":{"usage":"echo"}},"sequence_number":9}`
	chunk := bytes.Repeat([]byte(`padding \"quoted\" \\ text é `), 1024)
	s := newSSEUsageScanner(responsesPaths, 64<<10)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if _, err := s.Write([]byte(prefix)); err != nil {
		t.Fatal(err)
	}
	for written := 0; written < size; written += len(chunk) {
		if _, err := s.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Write([]byte(suffix)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Finish()
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	wantKept(t, got, map[string]string{"type": `"response.completed"`, "response.id": `"r1"`, "response.status": `"completed"`, "response.usage": `{"input_tokens":5000000,"output_tokens":7}`})
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 2<<20 {
		t.Fatalf("scanning %d bytes allocated %d bytes", size, allocated)
	}
}

func TestSSECompact(t *testing.T) {
	for _, c := range []struct {
		kept map[string]json.RawMessage
		want string
	}{
		{nil, `{}`},
		{map[string]json.RawMessage{"type": json.RawMessage(`"response.completed"`), "response.id": json.RawMessage(`"r"`), "response.status": json.RawMessage(`"completed"`),
			"response.usage": json.RawMessage(`{"input_tokens":38}`)},
			`{"response":{"id":"r","status":"completed","usage":{"input_tokens":38}},"type":"response.completed"}`},
		{map[string]json.RawMessage{"a": json.RawMessage(`{"b":1}`), "a.b": json.RawMessage(`2`), "a.c.d": json.RawMessage(`3`)}, `{"a":{"b":1}}`},
		{map[string]json.RawMessage{"x.y.z": json.RawMessage(`null`), "x.w": json.RawMessage(`[1]`), `q"`: json.RawMessage(`1`)}, `{"q\"":1,"x":{"w":[1],"y":{"z":null}}}`},
	} {
		got := sseCompact(c.kept)
		if string(got) != c.want || !json.Valid(got) {
			t.Errorf("sseCompact(%v) = %s, want %s", c.kept, got, c.want)
		}
	}
}

// splitTokens runs sseSplitLines over input and returns its tokens, each with
// "+" appended when *partial was true.
func splitTokens(t *testing.T, r io.Reader, chunk int) []string {
	t.Helper()
	var partial bool
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, chunk), chunk)
	sc.Split(sseSplitLines(chunk, &partial))
	out := []string{}
	for sc.Scan() {
		if len(sc.Bytes()) > chunk {
			t.Fatalf("token of %d bytes with chunk %d", len(sc.Bytes()), chunk)
		}
		token := sc.Text()
		if partial {
			token += "+"
		}
		out = append(out, token)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("chunk %d: %v", chunk, err)
	}
	return out
}

func TestSSESplitLines(t *testing.T) {
	for _, c := range []struct {
		input string
		chunk int
		want  []string
	}{
		{"data: {}\n\nevent: x\n", 64, []string{"data: {}", "", "event: x"}},
		{"abcdefgh\n\n", 3, []string{"abc+", "def+", "gh", ""}},
		{"abcdef\n\n", 3, []string{"abc+", "def+", "", ""}},
		{"ab\r\n", 4, []string{"ab"}},
		{"ab\r\n", 3, []string{"ab+", ""}},
		{"abc\r\n", 3, []string{"abc+", ""}},
		{"ab\r\ncd\r\n\r\n", 4, []string{"ab", "cd", ""}},
		{"a\rb\n", 2, []string{"a+", "\rb+", ""}},
		{"\r\r\n", 2, []string{"\r+", ""}},
		{"tail", 3, []string{"tai+", "l"}},
		{"abc", 3, []string{"abc+", ""}},
		{"abcdef", 3, []string{"abc+", "def+", ""}},
		{"tail\r", 8, []string{"tail"}},
		{"\n\n", 2, []string{"", ""}},
		{"", 2, []string{}},
	} {
		got := splitTokens(t, strings.NewReader(c.input), c.chunk)
		if strings.Join(got, "|") != strings.Join(c.want, "|") || len(got) != len(c.want) {
			t.Errorf("%q in %d-byte chunks: %q, want %q", c.input, c.chunk, got, c.want)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a 1-byte chunk was accepted")
		}
	}()
	var partial bool
	sseSplitLines(1, &partial)
}

// TestSSESplitLinesJoinsToScanLines checks that joining the pieces of every
// line gives exactly bufio.ScanLines's lines, whatever the chunk size and
// however the reader delivers the bytes.
func TestSSESplitLinesJoinsToScanLines(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	alphabet := []byte("ab\r\n\n:")
	for round := 0; round < 400; round++ {
		input := make([]byte, random.Intn(80))
		for i := range input {
			input[i] = alphabet[random.Intn(len(alphabet))]
		}
		want := []string{}
		sc := bufio.NewScanner(bytes.NewReader(input))
		for sc.Scan() {
			want = append(want, sc.Text())
		}
		for chunk := 2; chunk <= 9; chunk++ {
			for name, r := range map[string]io.Reader{"whole": bytes.NewReader(input), "bytewise": iotest.OneByteReader(bytes.NewReader(input)), "halves": iotest.HalfReader(bytes.NewReader(input))} {
				lines, line := []string{}, ""
				for _, token := range splitTokens(t, r, chunk) {
					if piece, more := strings.CutSuffix(token, "+"); more {
						line += piece
						continue
					}
					lines = append(lines, line+token)
					line = ""
				}
				if line != "" || strings.Join(lines, "|") != strings.Join(want, "|") || len(lines) != len(want) {
					t.Fatalf("%q, chunk %d, %s reader: lines %q, want %q", input, chunk, name, lines, want)
				}
			}
		}
	}
}

// TestSSEOversizedFrameInPieces reads a frame whose data line is far longer
// than the line chunk, as a stream reader does when a frame outgrows its
// buffer: each data line's pieces, without the "data:" field name, feed the
// scanner, and data lines are joined by "\n".
func TestSSEOversizedFrameInPieces(t *testing.T) {
	data := strings.Replace(r1Completed, `"instructions":null`, `"instructions":"`+strings.Repeat("echo ", 50000)+`"`, 1)
	// Two data lines, split between members: the "\n" joining them is
	// whitespace.
	cut := strings.Index(data, `"response":`)
	frame := "event: response.completed\r\ndata: " + data[:cut] + "\ndata: " + data[cut:] + "\r\n\r\n"
	var partial bool
	sc := bufio.NewScanner(iotest.HalfReader(strings.NewReader(frame)))
	sc.Buffer(make([]byte, 0, 1024), 1024)
	sc.Split(sseSplitLines(1024, &partial))
	s := newSSEUsageScanner(responsesPaths, 64<<10)
	lineStart, dataLine, dataLines, blank := true, false, 0, false
	for sc.Scan() {
		token := sc.Bytes()
		if lineStart {
			if len(token) == 0 && !partial {
				blank = true
				break
			}
			if rest, ok := bytes.CutPrefix(token, []byte("data:")); ok {
				dataLine = true
				if dataLines++; dataLines > 1 {
					s.Write([]byte("\n"))
				}
				token = bytes.TrimPrefix(rest, []byte(" "))
			} else {
				dataLine = false
			}
		}
		if dataLine {
			if _, err := s.Write(token); err != nil {
				t.Fatal(err)
			}
		}
		lineStart = !partial
	}
	got, err := s.Finish()
	if err != nil || !blank || dataLines != 2 {
		t.Fatalf("frame end %v after %d data lines: %v", blank, dataLines, err)
	}
	if string(got["response.usage"]) != `{"input_tokens":38,"input_tokens_details":{"cached_tokens":0},"output_tokens":14,"output_tokens_details":{"reasoning_tokens":11},"total_tokens":52}` ||
		string(got["type"]) != `"response.completed"` || string(got["response.status"]) != `"completed"` {
		t.Fatalf("kept %s", sseCompact(got))
	}
}
