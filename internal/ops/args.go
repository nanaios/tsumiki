package ops

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nanaios/tsumiki/internal/model"
)

// maxNameLen is the longest part or model name, in characters.
const maxNameLen = 64

// args gives strict, typed access to the fields of one operation object (or
// of an object nested in it, such as one face of a "faces" patch).
type args struct {
	i      int                        // index of the operation in the batch
	op     string                     // operation name, used as message prefix
	path   string                     // prefix of field names in messages ("faces.north.")
	fields map[string]json.RawMessage // every field of the object
}

// parseOp decodes one operation object and reads its "op" name.
func parseOp(i int, raw json.RawMessage) (*args, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		return nil, model.OpErrf(i, model.CodeInvalidOp, `each operation must be a JSON object like {"op":"add_cube",...}`)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(t, &fields); err != nil {
		return nil, model.OpErrf(i, model.CodeInvalidOp, "invalid JSON: %v", err)
	}
	opRaw, ok := fields["op"]
	if !ok || isNull(opRaw) {
		return nil, model.OpErrf(i, model.CodeInvalidOp, `missing "op" (ops: %s)`, strings.Join(opNames, ", "))
	}
	var name string
	if r := bytes.TrimSpace(opRaw); len(r) == 0 || r[0] != '"' || json.Unmarshal(r, &name) != nil {
		return nil, model.OpErrf(i, model.CodeInvalidOp, `"op" must be a string (ops: %s)`, strings.Join(opNames, ", "))
	}
	delete(fields, "op")
	return &args{i: i, op: name, fields: fields}, nil
}

// sub returns the args of a nested object field (already decoded).
func (a *args) sub(path string, fields map[string]json.RawMessage) *args {
	return &args{i: a.i, op: a.op, path: path, fields: fields}
}

// errf returns an INVALID_OP error for this operation.
func (a *args) errf(format string, v ...any) *model.Error {
	return model.OpErrf(a.i, model.CodeInvalidOp, a.op+": "+format, v...)
}

// notFoundf returns a NOT_FOUND error for this operation.
func (a *args) notFoundf(format string, v ...any) *model.Error {
	return model.OpErrf(a.i, model.CodeNotFound, a.op+": "+format, v...)
}

// name returns the full name of a field for messages ("faces.north.uv").
func (a *args) name(field string) string { return a.path + field }

// allow rejects fields the operation does not take, naming the first one
// (in sorted order) and listing the fields that are accepted.
func (a *args) allow(allowed ...string) error {
	var unknown []string
	for k := range a.fields {
		if !slices.Contains(allowed, k) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	return a.errf("unknown field %q (fields: %s)", a.name(unknown[0]), strings.Join(allowed, ", "))
}

func isNull(r json.RawMessage) bool { return string(bytes.TrimSpace(r)) == "null" }

// has reports whether a field is present and not null. A null field counts
// as absent (its default applies).
func (a *args) has(field string) bool {
	r, ok := a.fields[field]
	return ok && !isNull(r)
}

// raw returns the trimmed JSON of a field.
func (a *args) raw(field string) []byte { return bytes.TrimSpace(a.fields[field]) }

// decodeString decodes a JSON string.
func decodeString(r []byte) (string, bool) {
	var s string
	if len(r) == 0 || r[0] != '"' || json.Unmarshal(r, &s) != nil {
		return "", false
	}
	return s, true
}

// decodeNumber decodes a finite JSON number.
func decodeNumber(r []byte) (float64, bool) {
	if len(r) == 0 || !(r[0] == '-' || r[0] >= '0' && r[0] <= '9') {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(r), 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// str decodes a string field. ok is false when the field is absent or null.
func (a *args) str(field string) (s string, ok bool, err error) {
	if !a.has(field) {
		return "", false, nil
	}
	s, good := decodeString(a.raw(field))
	if !good {
		return "", false, a.errf("%q must be a string", a.name(field))
	}
	return s, true, nil
}

// boolean decodes a true/false field.
func (a *args) boolean(field string) (v, ok bool, err error) {
	if !a.has(field) {
		return false, false, nil
	}
	switch string(a.raw(field)) {
	case "true":
		return true, true, nil
	case "false":
		return false, true, nil
	}
	return false, false, a.errf("%q must be true or false", a.name(field))
}

// number decodes a finite number field.
func (a *args) number(field string) (v float64, ok bool, err error) {
	if !a.has(field) {
		return 0, false, nil
	}
	f, good := decodeNumber(a.raw(field))
	if !good {
		return 0, false, a.errf("%q must be a finite number, got %s", a.name(field), clip(a.raw(field)))
	}
	return f, true, nil
}

// integer decodes a whole-number field within lo..hi.
func (a *args) integer(field string, lo, hi int) (v int, ok bool, err error) {
	f, ok, err := a.number(field)
	if err != nil || !ok {
		return 0, ok, err
	}
	if f != math.Trunc(f) || f < float64(lo) || f > float64(hi) {
		return 0, false, a.errf("%q must be a whole number from %d to %d, got %s", a.name(field), lo, hi, clip(a.raw(field)))
	}
	return int(f), true, nil
}

// array decodes an array field into its raw elements.
func (a *args) array(field string) ([]json.RawMessage, error) {
	r := a.raw(field)
	var elems []json.RawMessage
	if len(r) == 0 || r[0] != '[' || json.Unmarshal(r, &elems) != nil {
		return nil, a.errf("%q must be an array", a.name(field))
	}
	return elems, nil
}

// numbers decodes an array of exactly n numbers. With allowNull, null
// elements are allowed and reported as nil ("keep this component").
func (a *args) numbers(field string, n int, allowNull bool) ([]*float64, error) {
	shape := "[x,y,z]"
	switch n {
	case 2:
		shape = "[a,b]"
	case 4:
		shape = "[x1,y1,x2,y2]"
	}
	bad := func() error {
		if allowNull {
			return a.errf("%q must be an array of %d numbers (or null to keep a component) like %s, got %s", a.name(field), n, shape, clip(a.raw(field)))
		}
		return a.errf("%q must be an array of %d numbers like %s, got %s", a.name(field), n, shape, clip(a.raw(field)))
	}
	r := a.raw(field)
	var elems []json.RawMessage
	if len(r) == 0 || r[0] != '[' || json.Unmarshal(r, &elems) != nil || len(elems) != n {
		return nil, bad()
	}
	out := make([]*float64, n)
	for k, e := range elems {
		if isNull(e) {
			if !allowNull {
				return nil, bad()
			}
			continue
		}
		f, ok := decodeNumber(bytes.TrimSpace(e))
		if !ok {
			return nil, bad()
		}
		out[k] = &f
	}
	return out, nil
}

// vec decodes a full [x,y,z] vector (no nulls).
func (a *args) vec(field string) (v model.Vec3, ok bool, err error) {
	if !a.has(field) {
		return v, false, nil
	}
	p, err := a.numbers(field, 3, false)
	if err != nil {
		return v, false, err
	}
	for k := range v {
		v[k] = *p[k]
	}
	return v, true, nil
}

// vecPatch is a vector whose nil components keep the current value.
type vecPatch [3]*float64

// apply returns v with the patch's components replaced.
func (p vecPatch) apply(v model.Vec3) model.Vec3 {
	for k := range v {
		if p[k] != nil {
			v[k] = *p[k]
		}
	}
	return v
}

// delta returns the patch as a displacement (nil components are 0).
func (p vecPatch) delta() model.Vec3 { return p.apply(model.Vec3{}) }

// patch decodes a vector whose components may be null.
func (a *args) patch(field string) (p vecPatch, ok bool, err error) {
	if !a.has(field) {
		return p, false, nil
	}
	n, err := a.numbers(field, 3, true)
	if err != nil {
		return p, false, err
	}
	copy(p[:], n)
	return p, true, nil
}

// idList decodes a list of IDs: an array of strings, or one string.
func (a *args) idList(field string) ([]string, bool, error) {
	if !a.has(field) {
		return nil, false, nil
	}
	r := a.raw(field)
	if s, ok := decodeString(r); ok {
		return []string{s}, true, nil
	}
	var list []string
	if len(r) == 0 || r[0] != '[' || json.Unmarshal(r, &list) != nil {
		return nil, false, a.errf(`%q must be an array of IDs like ["c1","g2"]`, a.name(field))
	}
	return list, true, nil
}

// object decodes an object field.
func (a *args) object(field string) (map[string]json.RawMessage, error) {
	r := a.raw(field)
	var m map[string]json.RawMessage
	if len(r) == 0 || r[0] != '{' || json.Unmarshal(r, &m) != nil {
		return nil, a.errf("%q must be an object", a.name(field))
	}
	return m, nil
}

// partName decodes and checks a part name field.
func (a *args) partName(field string) (string, bool, error) {
	s, ok, err := a.str(field)
	if err != nil || !ok {
		return "", ok, err
	}
	if msg := nameProblem(s); msg != "" {
		return "", false, a.errf("%q %s", a.name(field), msg)
	}
	return s, true, nil
}

// nameProblem describes why s is not a valid part or model name, or
// returns "".
func nameProblem(s string) string {
	if strings.TrimSpace(s) == "" {
		return "must not be empty"
	}
	if utf8.RuneCountInString(s) > maxNameLen {
		return "must be at most 64 characters long"
	}
	if !utf8.ValidString(s) {
		return "must be valid UTF-8"
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "must not contain control characters (such as line breaks)"
		}
	}
	return ""
}

// clip shortens a raw JSON value for an error message.
func clip(r []byte) string {
	const max = 40
	s := string(r)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "..."
}
