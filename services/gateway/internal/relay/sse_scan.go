package relay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// An SSE frame of a DeepSeek Responses stream can be far larger than the
// gateway buffers: response.completed echoes the request's instructions and
// tools next to the usage the request is billed by. The helpers here read
// such a frame in bounded pieces and keep only the few small values that
// settle it. They are pure and know nothing of the handler.

// sseSplitLines is bufio.ScanLines that never holds more than chunk bytes: a
// longer line is returned in chunk-sized pieces and *partial reports whether
// the returned token ended without a newline ("\r" is trimmed from complete
// lines only).
//
// *partial is true for a piece the next token continues, and false for the
// token that ends a line. That token is empty when the line ended exactly where
// the previous piece did, so a blank line is an empty token with *partial
// false that does not follow a piece. A "\r" ending a line is trimmed as
// bufio.ScanLines trims it: it never ends a piece, so its "\n" stays with it,
// and a piece may be one byte shorter than chunk. At EOF the last line ends
// with *partial false even without a newline, and is trimmed the same way.
// Joining the tokens of every line therefore gives exactly the lines of
// bufio.ScanLines. The scanner's buffer must hold at least chunk bytes, chunk
// must be at least 2, and each scanner needs its own SplitFunc.
func sseSplitLines(chunk int, partial *bool) bufio.SplitFunc {
	if chunk < 2 {
		panic("relay: sseSplitLines needs a chunk of at least 2 bytes")
	}
	open := false // the last token was a piece of an unfinished line
	return func(data []byte, atEOF bool) (int, []byte, error) {
		switch i := bytes.IndexByte(data[:min(len(data), chunk)], '\n'); {
		case i >= 0:
			open, *partial = false, false
			return i + 1, sseDropCR(data[:i]), nil
		case atEOF && len(data) <= chunk && (len(data) > 0 || open):
			open, *partial = false, false
			if len(data) == 0 {
				// The line ended with the input, right after its last piece.
				return 0, []byte{}, nil
			}
			return len(data), sseDropCR(data), nil
		case len(data) >= chunk:
			n := chunk
			if data[n-1] == '\r' {
				n--
			}
			open, *partial = true, true
			return n, data[:n], nil
		}
		return 0, nil, nil
	}
}

func sseDropCR(line []byte) []byte {
	if len(line) > 0 && line[len(line)-1] == '\r' {
		return line[:len(line)-1]
	}
	return line
}

// sseScanMaxDepth bounds the nesting of a scanned value, as encoding/json does.
const sseScanMaxDepth = 10000

var (
	errSSEScanMalformed  = errors.New("SSE frame data is not valid JSON")
	errSSEScanNotObject  = errors.New("SSE frame data is not a JSON object")
	errSSEScanTooDeep    = errors.New("SSE frame data nests too deeply")
	errSSEScanTooLarge   = errors.New("a value kept from SSE frame data exceeds its limit")
	errSSEScanIncomplete = errors.New("SSE frame data ended inside its JSON object")
)

// sseScanState is what the next byte of the scanned JSON may be.
type sseScanState uint8

const (
	sseScanValue          sseScanState = iota // a value, after optional whitespace
	sseScanFirstKey                           // after "{": a key or "}"
	sseScanKey                                // after "," in an object: a key
	sseScanColon                              // after a key: ":"
	sseScanObjectNext                         // after a member: "," or "}"
	sseScanFirstElement                       // after "[": a value or "]"
	sseScanArrayNext                          // after an element: "," or "]"
	sseScanString                             // inside a string
	sseScanEscape                             // after "\" in a string
	sseScanHex                                // inside a \u escape
	sseScanNegative                           // after "-"
	sseScanZero                               // a number's leading "0"
	sseScanDigits                             // a number's integer digits
	sseScanDot                                // after a number's "."
	sseScanFraction                           // a number's fraction digits
	sseScanExponent                           // after "e" or "E"
	sseScanExponentSign                       // after the exponent's sign
	sseScanExponentDigits                     // the exponent's digits
	sseScanLiteral                            // inside true, false or null
	sseScanDone                               // after the root object: whitespace only
)

// ssePathNode is an object key on the way to a kept path.
type ssePathNode struct {
	path     string // dotted, from the root
	keep     bool   // the value at path is kept
	children map[string]*ssePathNode
}

// sseScanFrame is an open object or array.
type sseScanFrame struct {
	array bool
	// node is set on an object on the way to a kept path: only there are keys
	// decoded and matched.
	node *ssePathNode
	// next is the node of the current member's key, nil when it matches none.
	next *ssePathNode
}

// sseCapture collects the raw bytes of a kept value.
type sseCapture struct {
	path  string
	depth int // open containers when the value began
	buf   []byte
}

// sseUsageScanner tokenizes one JSON object written in pieces and keeps the raw
// JSON of selected object paths ("type", "response.usage", …) without buffering
// anything else. Arrays are skipped, never descended. A path matches only
// through object keys from the root.
//
// The whole input is validated as one JSON object, in the grammar
// encoding/json accepts. Keys are compared after decoding their escapes, and
// one containing a dot never matches two path keys. When a key repeats, its
// last value is kept. Memory is bounded by the kept values (each at most
// maxValueBytes), one key no longer than the paths need, and the nesting
// depth, whatever the size of the input.
type sseUsageScanner struct {
	root     *ssePathNode
	maxValue int
	maxKey   int
	state    sseScanState
	stack    []sseScanFrame
	captures []*sseCapture
	kept     map[string]json.RawMessage
	err      error
	// inKey marks a string that is a member key; keyOn one inside an object on
	// the way to a kept path, whose raw bytes key collects unless keyLong.
	inKey, keyOn, keyLong bool
	key                   []byte
	literal               string // the bytes a literal still needs
	hex                   int    // the digits a \u escape still needs
}

// newSSEUsageScanner keeps the values at paths, dotted object keys from the
// root such as "response.usage". It panics on an empty path key or a
// non-positive limit.
func newSSEUsageScanner(paths []string, maxValueBytes int) *sseUsageScanner {
	if maxValueBytes < 1 {
		panic("relay: newSSEUsageScanner needs a positive value limit")
	}
	s := &sseUsageScanner{root: &ssePathNode{children: map[string]*ssePathNode{}}, maxValue: maxValueBytes, kept: map[string]json.RawMessage{}}
	longest := 0
	for _, path := range paths {
		node := s.root
		for _, key := range strings.Split(path, ".") {
			if key == "" {
				panic("relay: invalid SSE scan path " + strconv.Quote(path))
			}
			longest = max(longest, len(key))
			child := node.children[key]
			if child == nil {
				child = &ssePathNode{path: key, children: map[string]*ssePathNode{}}
				if node.path != "" {
					child.path = node.path + "." + key
				}
				node.children[key] = child
			}
			node = child
		}
		node.keep = true
	}
	// An escape spends at most six bytes on one byte of a decoded key, so a
	// quoted key longer than this cannot decode to any path's key.
	s.maxKey = 6*longest + 2
	return s
}

// Write scans the next piece of the object. It fails on malformed JSON, a root
// that is not an object, nesting deeper than sseScanMaxDepth and a kept value
// larger than the limit; after a failure every call returns the same error.
func (s *sseUsageScanner) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	for i := 0; i < len(p); {
		if s.state == sseScanString {
			// Plain string bytes, the bulk of an echoed request, go in runs.
			j := i
			for j < len(p) && p[j] != '"' && p[j] != '\\' && p[j] >= 0x20 {
				j++
			}
			if j > i {
				if err := s.text(p[i:j]); err != nil {
					return i, s.fail(err)
				}
				i = j
				continue
			}
		}
		if err := s.step(p[i]); err != nil {
			return i, s.fail(err)
		}
		i++
	}
	return len(p), nil
}

// Finish returns the kept values by path once the object is complete, and an
// error when the input ended inside it or Write failed.
func (s *sseUsageScanner) Finish() (map[string]json.RawMessage, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.state != sseScanDone {
		return nil, s.fail(errSSEScanIncomplete)
	}
	return s.kept, nil
}

func (s *sseUsageScanner) fail(err error) error {
	s.err = err
	s.stack, s.captures, s.key, s.kept = nil, nil, nil, nil
	return err
}

func (s *sseUsageScanner) step(c byte) error {
	switch s.state {
	case sseScanValue:
		if sseSpace(c) {
			return s.emit(c)
		}
		return s.beginValue(c)
	case sseScanFirstKey, sseScanKey:
		switch {
		case sseSpace(c):
			return s.emit(c)
		case c == '"':
			return s.beginKey()
		case c == '}' && s.state == sseScanFirstKey:
			return s.closeContainer(c)
		}
	case sseScanColon:
		switch {
		case sseSpace(c):
			return s.emit(c)
		case c == ':':
			s.state = sseScanValue
			return s.emit(c)
		}
	case sseScanObjectNext:
		switch {
		case sseSpace(c):
			return s.emit(c)
		case c == ',':
			s.state = sseScanKey
			return s.emit(c)
		case c == '}':
			return s.closeContainer(c)
		}
	case sseScanFirstElement:
		switch {
		case sseSpace(c):
			return s.emit(c)
		case c == ']':
			return s.closeContainer(c)
		}
		return s.beginValue(c)
	case sseScanArrayNext:
		switch {
		case sseSpace(c):
			return s.emit(c)
		case c == ',':
			s.state = sseScanValue
			return s.emit(c)
		case c == ']':
			return s.closeContainer(c)
		}
	case sseScanString:
		switch {
		case c == '"':
			return s.endString()
		case c == '\\':
			s.state = sseScanEscape
			return s.char(c)
		case c >= 0x20:
			return s.char(c)
		}
	case sseScanEscape:
		switch c {
		case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			s.state = sseScanString
			return s.char(c)
		case 'u':
			s.state, s.hex = sseScanHex, 4
			return s.char(c)
		}
	case sseScanHex:
		if '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F' {
			if s.hex--; s.hex == 0 {
				s.state = sseScanString
			}
			return s.char(c)
		}
	case sseScanNegative:
		switch {
		case c == '0':
			s.state = sseScanZero
			return s.emit(c)
		case '1' <= c && c <= '9':
			s.state = sseScanDigits
			return s.emit(c)
		}
	case sseScanZero, sseScanDigits, sseScanFraction:
		switch {
		case '0' <= c && c <= '9' && s.state != sseScanZero:
			return s.emit(c)
		case c == '.' && s.state != sseScanFraction:
			s.state = sseScanDot
			return s.emit(c)
		case c == 'e' || c == 'E':
			s.state = sseScanExponent
			return s.emit(c)
		}
		return s.endNumber(c)
	case sseScanDot:
		if '0' <= c && c <= '9' {
			s.state = sseScanFraction
			return s.emit(c)
		}
	case sseScanExponent:
		switch {
		case c == '+' || c == '-':
			s.state = sseScanExponentSign
			return s.emit(c)
		case '0' <= c && c <= '9':
			s.state = sseScanExponentDigits
			return s.emit(c)
		}
	case sseScanExponentSign:
		if '0' <= c && c <= '9' {
			s.state = sseScanExponentDigits
			return s.emit(c)
		}
	case sseScanExponentDigits:
		if '0' <= c && c <= '9' {
			return s.emit(c)
		}
		return s.endNumber(c)
	case sseScanLiteral:
		if c == s.literal[0] {
			s.literal = s.literal[1:]
			if err := s.emit(c); err != nil || s.literal != "" {
				return err
			}
			return s.endValue()
		}
	case sseScanDone:
		if sseSpace(c) {
			return nil
		}
	}
	return errSSEScanMalformed
}

// beginValue starts a value at its first byte. The root must be an object.
func (s *sseUsageScanner) beginValue(c byte) error {
	var node *ssePathNode
	if n := len(s.stack); n == 0 {
		if c != '{' {
			return errSSEScanNotObject
		}
		node = s.root
	} else if top := &s.stack[n-1]; !top.array {
		node, top.next = top.next, nil
	}
	if node != nil && node.keep {
		s.captures = append(s.captures, &sseCapture{path: node.path, depth: len(s.stack)})
	}
	switch {
	case c == '{' || c == '[':
		if len(s.stack) >= sseScanMaxDepth {
			return errSSEScanTooDeep
		}
		frame := sseScanFrame{array: c == '['}
		s.state = sseScanFirstElement
		if !frame.array {
			s.state = sseScanFirstKey
			if node != nil && len(node.children) > 0 {
				frame.node = node
			}
		}
		s.stack = append(s.stack, frame)
	case c == '"':
		s.state, s.inKey = sseScanString, false
	case c == '-':
		s.state = sseScanNegative
	case c == '0':
		s.state = sseScanZero
	case '1' <= c && c <= '9':
		s.state = sseScanDigits
	case c == 't':
		s.state, s.literal = sseScanLiteral, "rue"
	case c == 'f':
		s.state, s.literal = sseScanLiteral, "alse"
	case c == 'n':
		s.state, s.literal = sseScanLiteral, "ull"
	default:
		return errSSEScanMalformed
	}
	return s.emit(c)
}

func (s *sseUsageScanner) beginKey() error {
	s.inKey, s.keyOn, s.keyLong = true, s.stack[len(s.stack)-1].node != nil, false
	s.key = s.key[:0]
	s.state = sseScanString
	return s.char('"')
}

func (s *sseUsageScanner) endString() error {
	if err := s.char('"'); err != nil {
		return err
	}
	if !s.inKey {
		return s.endValue()
	}
	s.inKey = false
	top := &s.stack[len(s.stack)-1]
	top.next = nil
	if s.keyOn && !s.keyLong {
		var key string
		if json.Unmarshal(s.key, &key) == nil {
			top.next = top.node.children[key]
		}
	}
	s.state = sseScanColon
	return nil
}

// endNumber ends a number at the first byte after it, which belongs to what
// follows the number.
func (s *sseUsageScanner) endNumber(c byte) error {
	if err := s.endValue(); err != nil {
		return err
	}
	return s.step(c)
}

func (s *sseUsageScanner) closeContainer(c byte) error {
	if err := s.emit(c); err != nil {
		return err
	}
	s.stack = s.stack[:len(s.stack)-1]
	return s.endValue()
}

// endValue runs after a value's last byte: it keeps the captures that the
// value completes and expects what may follow it.
func (s *sseUsageScanner) endValue() error {
	depth := len(s.stack)
	for n := len(s.captures); n > 0 && s.captures[n-1].depth == depth; n-- {
		s.kept[s.captures[n-1].path] = json.RawMessage(s.captures[n-1].buf)
		s.captures = s.captures[:n-1]
	}
	switch {
	case depth == 0:
		s.state = sseScanDone
	case s.stack[depth-1].array:
		s.state = sseScanArrayNext
	default:
		s.state = sseScanObjectNext
	}
	return nil
}

// char consumes one byte of a string, keeping it as part of a matched key.
func (s *sseUsageScanner) char(c byte) error {
	if s.inKey && s.keyOn && !s.keyLong {
		if len(s.key) >= s.maxKey {
			s.keyLong = true
		} else {
			s.key = append(s.key, c)
		}
	}
	return s.emit(c)
}

// text consumes a run of plain string bytes.
func (s *sseUsageScanner) text(b []byte) error {
	if s.inKey && s.keyOn && !s.keyLong {
		if len(s.key)+len(b) > s.maxKey {
			s.keyLong = true
		} else {
			s.key = append(s.key, b...)
		}
	}
	for _, k := range s.captures {
		if len(k.buf)+len(b) > s.maxValue {
			return errSSEScanTooLarge
		}
		k.buf = append(k.buf, b...)
	}
	return nil
}

// emit adds a consumed byte to every value being kept.
func (s *sseUsageScanner) emit(c byte) error {
	for _, k := range s.captures {
		if len(k.buf) >= s.maxValue {
			return errSSEScanTooLarge
		}
		k.buf = append(k.buf, c)
	}
	return nil
}

func sseSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// sseCompact rebuilds a small JSON object from kept dotted paths, e.g.
// {"type":"response.completed","response":{"id":"…","status":"completed","usage":{…}}}.
// Keys are written in sorted order and values as they were kept. A path below
// another kept path is left out, since the ancestor's value already holds it.
func sseCompact(kept map[string]json.RawMessage) []byte {
	type node struct {
		value    json.RawMessage
		children map[string]*node
	}
	root := &node{children: map[string]*node{}}
	paths := make([]string, 0, len(kept))
	for path := range kept {
		paths = append(paths, path)
	}
	// An ancestor sorts before its descendants.
	slices.Sort(paths)
	for _, path := range paths {
		n := root
		keys := strings.Split(path, ".")
		for i, key := range keys {
			if n.value != nil {
				break
			}
			child := n.children[key]
			if child == nil {
				child = &node{children: map[string]*node{}}
				n.children[key] = child
			}
			n = child
			if i == len(keys)-1 && len(n.children) == 0 {
				n.value = kept[path]
			}
		}
	}
	var out bytes.Buffer
	var write func(*node)
	write = func(n *node) {
		if n.value != nil {
			out.Write(n.value)
			return
		}
		keys := make([]string, 0, len(n.children))
		for key := range n.children {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		out.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				out.WriteByte(',')
			}
			name, _ := json.Marshal(key)
			out.Write(name)
			out.WriteByte(':')
			write(n.children[key])
		}
		out.WriteByte('}')
	}
	write(root)
	return out.Bytes()
}
