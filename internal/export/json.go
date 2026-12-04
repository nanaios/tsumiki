package export

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// kv is one member of an obj.
type kv struct {
	key string
	val any
}

// obj is a JSON object that keeps its keys in order.
//
// The writer accepts these values: obj, []any, []float64, string, bool,
// nil, int, float64 and json.Number.
type obj []kv

// encode writes v as pretty JSON: two-space indentation, arrays of numbers
// on one line ("[0, 8, 16]"), numbers in their shortest decimal form
// (strconv 'f', -1) and a final newline. Non-finite numbers are an error.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := write(&b, v, 0); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

func write(b *bytes.Buffer, v any, depth int) error {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case string:
		writeString(b, x)
	case int:
		b.WriteString(strconv.Itoa(x))
	case float64, json.Number:
		s, err := number(x)
		if err != nil {
			return err
		}
		b.WriteString(s)
	case []float64:
		items := make([]any, len(x))
		for i, f := range x {
			items[i] = f
		}
		return writeArray(b, items, depth)
	case []any:
		return writeArray(b, x, depth)
	case obj:
		if len(x) == 0 {
			b.WriteString("{}")
			return nil
		}
		b.WriteString("{\n")
		for i, m := range x {
			indent(b, depth+1)
			writeString(b, m.key)
			b.WriteString(": ")
			if err := write(b, m.val, depth+1); err != nil {
				return err
			}
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		indent(b, depth)
		b.WriteByte('}')
	default:
		return fmt.Errorf("cannot encode a %T as JSON", v)
	}
	return nil
}

// writeArray writes an array: on one line when it holds only numbers,
// otherwise one element per line.
func writeArray(b *bytes.Buffer, items []any, depth int) error {
	if len(items) == 0 {
		b.WriteString("[]")
		return nil
	}
	inline := true
	for _, it := range items {
		switch it.(type) {
		case int, float64, json.Number:
		default:
			inline = false
		}
	}
	if inline {
		b.WriteByte('[')
		for i, it := range items {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := write(b, it, depth); err != nil {
				return err
			}
		}
		b.WriteByte(']')
		return nil
	}
	b.WriteString("[\n")
	for i, it := range items {
		indent(b, depth+1)
		if err := write(b, it, depth+1); err != nil {
			return err
		}
		if i < len(items)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	indent(b, depth)
	b.WriteByte(']')
	return nil
}

// number formats a float64 or json.Number compactly: "16", "1.5", "0.0625"
// (never an exponent, never "-0").
func number(v any) (string, error) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case json.Number:
		p, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			return string(x), nil // out of float64 range: keep the literal
		}
		f = p
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", fmt.Errorf("%v is not a finite number", f)
	}
	if f == 0 {
		return "0", nil
	}
	return strconv.FormatFloat(f, 'f', -1, 64), nil
}

// writeString writes a JSON string without HTML escaping.
func writeString(b *bytes.Buffer, s string) {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	b.Truncate(b.Len() - 1)
}

func indent(b *bytes.Buffer, depth int) { b.WriteString(strings.Repeat("  ", depth)) }

// parseJSON decodes raw JSON into the writer's values, keeping the order
// of object keys and numbers as json.Number.
func parseJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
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
	d, ok := tok.(json.Delim)
	if !ok {
		return tok, nil // string, json.Number, bool or nil
	}
	switch d {
	case '{':
		o := obj{}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := kt.(string)
			if !ok {
				return nil, fmt.Errorf("unexpected %v in an object", kt)
			}
			v, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			o = append(o, kv{key, v})
		}
		_, err = dec.Token() // '}'
		return o, err
	case '[':
		a := []any{}
		for dec.More() {
			v, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		_, err = dec.Token() // ']'
		return a, err
	}
	return nil, fmt.Errorf("unexpected %v", d)
}
