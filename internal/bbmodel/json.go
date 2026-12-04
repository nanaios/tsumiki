package bbmodel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"unicode/utf8"
)

// The .bbmodel and side files are written with a small JSON writer of our
// own, so that the output is stable and diff-friendly:
//
//   - objects are written one key per line, indented with tabs, in a fixed
//     key order (the order the object was built in);
//   - short arrays of numbers, booleans, null and short strings stay on one
//     line ([0, 24, 0]); every other array has one element per line;
//   - numbers are formatted compactly (strconv 'f', -1; -0 becomes 0);
//   - preserved values (unknown keys) keep their key order and their number
//     literals exactly as they were read.
//
// Values are represented by: nil (null), bool, jNumber, string, *jObject,
// []any, plus the conveniences int, float64 and json.RawMessage, which the
// writer converts (an empty json.RawMessage is written as null).

// jNumber is a JSON number literal, written as is.
type jNumber string

// jObject is a JSON object that keeps its key order.
type jObject struct {
	keys []string
	vals map[string]any
}

func newObject() *jObject { return &jObject{vals: map[string]any{}} }

// set adds a key at the end, or replaces the value of an existing key in
// place.
func (o *jObject) set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

// has reports whether the object has the key.
func (o *jObject) has(k string) bool {
	_, ok := o.vals[k]
	return ok
}

// Inline array limits: arrays with at most maxInlineItems elements, all of
// them scalars and strings no longer than maxInlineString bytes, are written
// on one line.
const (
	maxInlineItems  = 16
	maxInlineString = 16
)

// parseOrdered parses one JSON value, keeping object key order and number
// literals. Duplicate keys keep their first position and their last value.
func parseOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the JSON value")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := newObject()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("invalid object key %v", kt)
				}
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				o.set(k, v)
			}
			if _, err := dec.Token(); err != nil { // '}'
				return nil, err
			}
			return o, nil
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil { // ']'
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("unexpected %v", t)
	case json.Number:
		return jNumber(t), nil
	case string, bool, nil:
		return t, nil
	}
	return nil, fmt.Errorf("unexpected token %v", tok)
}

// formatFloat formats a finite number compactly ("0.25", "-3", "24").
func formatFloat(f float64) (jNumber, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", fmt.Errorf("%v is not a finite number", f)
	}
	if f == 0 {
		return "0", nil // also turns -0 into 0
	}
	return jNumber(strconv.FormatFloat(f, 'f', -1, 64)), nil
}

// marshalPretty writes v in the stable layout described above, followed by
// a newline.
func marshalPretty(v any) ([]byte, error) {
	w := &jsonWriter{}
	w.value(v, 0)
	if w.err != nil {
		return nil, w.err
	}
	w.buf.WriteByte('\n')
	return w.buf.Bytes(), nil
}

type jsonWriter struct {
	buf bytes.Buffer
	err error
}

func (w *jsonWriter) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

func (w *jsonWriter) indent(depth int) {
	for i := 0; i < depth; i++ {
		w.buf.WriteByte('\t')
	}
}

func (w *jsonWriter) value(v any, depth int) {
	switch t := v.(type) {
	case nil:
		w.buf.WriteString("null")
	case bool:
		if t {
			w.buf.WriteString("true")
		} else {
			w.buf.WriteString("false")
		}
	case jNumber:
		if t == "" {
			w.fail(errors.New("empty number literal"))
			return
		}
		w.buf.WriteString(string(t))
	case int:
		w.buf.WriteString(strconv.Itoa(t))
	case float64:
		n, err := formatFloat(t)
		if err != nil {
			w.fail(err)
			return
		}
		w.buf.WriteString(string(n))
	case string:
		writeString(&w.buf, t)
	case json.RawMessage:
		if len(bytes.TrimSpace(t)) == 0 {
			w.buf.WriteString("null")
			return
		}
		p, err := parseOrdered(t)
		if err != nil {
			w.fail(fmt.Errorf("invalid JSON value: %w", err))
			return
		}
		w.value(p, depth)
	case *jObject:
		if t == nil || len(t.keys) == 0 {
			w.buf.WriteString("{}")
			return
		}
		w.buf.WriteString("{\n")
		for i, k := range t.keys {
			w.indent(depth + 1)
			writeString(&w.buf, k)
			w.buf.WriteString(": ")
			w.value(t.vals[k], depth+1)
			if i < len(t.keys)-1 {
				w.buf.WriteByte(',')
			}
			w.buf.WriteByte('\n')
		}
		w.indent(depth)
		w.buf.WriteByte('}')
	case []any:
		if len(t) == 0 {
			w.buf.WriteString("[]")
			return
		}
		if inlineArray(t) {
			w.buf.WriteByte('[')
			for i, e := range t {
				if i > 0 {
					w.buf.WriteString(", ")
				}
				w.value(e, depth)
			}
			w.buf.WriteByte(']')
			return
		}
		w.buf.WriteString("[\n")
		for i, e := range t {
			w.indent(depth + 1)
			w.value(e, depth+1)
			if i < len(t)-1 {
				w.buf.WriteByte(',')
			}
			w.buf.WriteByte('\n')
		}
		w.indent(depth)
		w.buf.WriteByte(']')
	default:
		w.fail(fmt.Errorf("cannot write a %T as JSON", v))
	}
}

// inlineArray reports whether an array is written on one line.
func inlineArray(a []any) bool {
	if len(a) > maxInlineItems {
		return false
	}
	for _, e := range a {
		switch t := e.(type) {
		case nil, bool, jNumber, int, float64:
		case string:
			if len(t) > maxInlineString {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// writeString writes a JSON string. Non-ASCII text is kept as UTF-8; control
// characters, U+2028 and U+2029 are escaped and invalid UTF-8 becomes U+FFFD.
func writeString(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			default:
				if c < 0x20 {
					b.WriteString(`\u00`)
					b.WriteByte(hex[c>>4])
					b.WriteByte(hex[c&0xf])
				} else {
					b.WriteByte(c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteRune(utf8.RuneError)
		case r == 0x2028 || r == 0x2029:
			// Valid in JSON strings, but not in JavaScript before ES2019.
			b.WriteByte(0x5c) // backslash
			b.WriteByte('u')
			b.WriteString(strconv.FormatInt(int64(r), 16))
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
}

// sortedKeys returns the keys of a raw map in byte order.
func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
