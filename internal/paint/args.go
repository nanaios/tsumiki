package paint

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/nanaios/tsumiki/internal/model"
)

// maxCoord bounds pixel coordinates and drawing sizes. Drawing is clipped
// to the image, so larger values could never draw anything; the bound keeps
// loops short and integer arithmetic far from overflow.
const maxCoord = 1 << 16

// maxTexSize is the largest width or height of a created or resized texture
// (the same bound as the model's texture space).
const maxTexSize = 4096

// maxReadPixels is the largest area read_region returns.
const maxReadPixels = 4096

// args gives typed, strict access to the fields of one operation.
type args struct {
	i   int                        // index of the operation in the batch
	op  string                     // operation name
	raw map[string]json.RawMessage // every field, including "op"
}

// parseArgs decodes one operation object and its "op" name.
func parseArgs(i int, raw json.RawMessage) (*args, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		return nil, model.OpErrf(i, model.CodeInvalidOp, `each operation must be a JSON object like {"op":"rect",...}`)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(t, &fields); err != nil {
		return nil, model.OpErrf(i, model.CodeInvalidOp, "invalid JSON: %v", err)
	}
	opRaw, ok := fields["op"]
	if !ok || isNull(opRaw) {
		return nil, model.OpErrf(i, model.CodeInvalidOp, `missing "op" (texture ops: %s)`, strings.Join(opNames, ", "))
	}
	var name string
	if err := json.Unmarshal(opRaw, &name); err != nil {
		return nil, model.OpErrf(i, model.CodeInvalidOp, `"op" must be a string (texture ops: %s)`, strings.Join(opNames, ", "))
	}
	return &args{i: i, op: name, raw: fields}, nil
}

// errf returns an INVALID_OP error for this operation.
func (a *args) errf(format string, v ...any) error {
	return model.OpErrf(a.i, model.CodeInvalidOp, a.op+": "+format, v...)
}

// notFoundf returns a NOT_FOUND error for this operation.
func (a *args) notFoundf(format string, v ...any) error {
	return model.OpErrf(a.i, model.CodeNotFound, a.op+": "+format, v...)
}

// wrap turns a *model.Error without an op index (or any other error) into
// an error of this operation, keeping its code.
func (a *args) wrap(err error) error {
	var e *model.Error
	if errors.As(err, &e) {
		return model.OpErrf(a.i, e.Code, "%s: %s", a.op, e.Message)
	}
	return model.OpErrf(a.i, model.CodeInvalidOp, "%s: %v", a.op, err)
}

// errMessage returns the message of a *model.Error without its code, or
// the error text.
func errMessage(err error) string {
	var e *model.Error
	if errors.As(err, &e) {
		return e.Message
	}
	return err.Error()
}

// checkFields rejects fields the operation does not take.
func (a *args) checkFields(allowed []string) error {
	var unknown []string
	for k := range a.raw {
		if k != "op" && !slices.Contains(allowed, k) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return a.errf("unknown field %q (fields: %s)", unknown[0], strings.Join(allowed, ", "))
}

func isNull(r json.RawMessage) bool { return string(bytes.TrimSpace(r)) == "null" }

// has reports whether a field is present and not null.
func (a *args) has(name string) bool {
	r, ok := a.raw[name]
	return ok && !isNull(r)
}

func (a *args) trimmed(name string) []byte { return bytes.TrimSpace(a.raw[name]) }

// str decodes a string field that is present.
func (a *args) str(name string) (string, error) {
	r := a.trimmed(name)
	var s string
	if len(r) == 0 || r[0] != '"' || json.Unmarshal(r, &s) != nil {
		return "", a.errf("%q must be a string", name)
	}
	return s, nil
}

// reqStr decodes a required string field.
func (a *args) reqStr(name string) (string, error) {
	if !a.has(name) {
		return "", a.errf("missing %q", name)
	}
	return a.str(name)
}

// optStr decodes an optional string field.
func (a *args) optStr(name, def string) (string, error) {
	if !a.has(name) {
		return def, nil
	}
	return a.str(name)
}

// number decodes a numeric field that is present.
func (a *args) number(name string) (float64, error) {
	r := a.trimmed(name)
	if len(r) == 0 || !(r[0] == '-' || r[0] >= '0' && r[0] <= '9') {
		return 0, a.errf("%q must be a number", name)
	}
	f, err := strconv.ParseFloat(string(r), 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, a.errf("%q must be a finite number", name)
	}
	return f, nil
}

// intIn decodes an integer field that is present and checks its range.
func (a *args) intIn(name string, lo, hi int) (int, error) {
	f, err := a.number(name)
	if err != nil {
		return 0, err
	}
	if f != math.Trunc(f) {
		return 0, a.errf("%q must be a whole number of pixels, got %s", name, a.trimmed(name))
	}
	if f < float64(lo) || f > float64(hi) {
		return 0, a.errf("%q must be between %d and %d, got %s", name, lo, hi, a.trimmed(name))
	}
	return int(f), nil
}

// reqInt decodes a required integer field.
func (a *args) reqInt(name string, lo, hi int) (int, error) {
	if !a.has(name) {
		return 0, a.errf("missing %q", name)
	}
	return a.intIn(name, lo, hi)
}

// optInt decodes an optional integer field.
func (a *args) optInt(name string, def, lo, hi int) (int, error) {
	if !a.has(name) {
		return def, nil
	}
	return a.intIn(name, lo, hi)
}

// optFloat decodes an optional number field and checks its range.
func (a *args) optFloat(name string, def, lo, hi float64) (float64, error) {
	if !a.has(name) {
		return def, nil
	}
	f, err := a.number(name)
	if err != nil {
		return 0, err
	}
	if f < lo || f > hi {
		return 0, a.errf("%q must be between %g and %g, got %s", name, lo, hi, a.trimmed(name))
	}
	return f, nil
}

// int64Field decodes a whole number that may need all 64 bits (a seed).
func (a *args) int64Field(name string) (int64, error) {
	r := a.trimmed(name)
	if n, err := strconv.ParseInt(string(r), 10, 64); err == nil {
		return n, nil
	}
	f, err := a.number(name)
	if err != nil {
		return 0, err
	}
	if f != math.Trunc(f) || math.Abs(f) > 1<<62 {
		return 0, a.errf("%q must be a whole number, got %s", name, r)
	}
	return int64(f), nil
}

// optBool decodes an optional boolean field.
func (a *args) optBool(name string, def bool) (bool, error) {
	if !a.has(name) {
		return def, nil
	}
	switch string(a.trimmed(name)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, a.errf("%q must be true or false", name)
}

// list decodes an array field that is present.
func (a *args) list(name string) ([]json.RawMessage, error) {
	r := a.trimmed(name)
	var out []json.RawMessage
	if len(r) == 0 || r[0] != '[' || json.Unmarshal(r, &out) != nil {
		return nil, a.errf("%q must be an array", name)
	}
	return out, nil
}

// strList decodes an array of strings that is present.
func (a *args) strList(name string) ([]string, error) {
	items, err := a.list(name)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(items))
	for k, it := range items {
		s, ok := stringValue(it)
		if !ok {
			return nil, a.errf("%s[%d] must be a string", name, k)
		}
		out[k] = s
	}
	return out, nil
}

// keyValue is one member of a JSON object, in document order.
type keyValue struct {
	key   string
	value json.RawMessage
}

// object decodes an object field that is present, keeping the member order.
// Duplicate keys are rejected.
func (a *args) object(name string) ([]keyValue, error) {
	r := a.trimmed(name)
	bad := a.errf("%q must be an object", name)
	if len(r) == 0 || r[0] != '{' {
		return nil, bad
	}
	dec := json.NewDecoder(bytes.NewReader(r))
	if _, err := dec.Token(); err != nil {
		return nil, bad
	}
	var out []keyValue
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, bad
		}
		key, ok := tok.(string)
		if !ok {
			return nil, bad
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, bad
		}
		if seen[key] {
			return nil, a.errf("%q has the key %q twice", name, key)
		}
		seen[key] = true
		out = append(out, keyValue{key, v})
	}
	return out, nil
}

// stringValue decodes a JSON string value.
func stringValue(r json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(r)
	var s string
	if len(t) == 0 || t[0] != '"' || json.Unmarshal(t, &s) != nil {
		return "", false
	}
	return s, true
}

// intValue decodes a JSON number that is a whole number within ±maxCoord.
func intValue(r json.RawMessage) (int, bool) {
	t := bytes.TrimSpace(r)
	if len(t) == 0 || !(t[0] == '-' || t[0] >= '0' && t[0] <= '9') {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(t), 64)
	if err != nil || f != math.Trunc(f) || f < -maxCoord || f > maxCoord {
		return 0, false
	}
	return int(f), true
}
