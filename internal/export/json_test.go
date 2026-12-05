package export

import (
	"encoding/json"
	"math"
	"testing"
)

func TestEncodeFormatting(t *testing.T) {
	v := obj{
		{"name", `a "quoted" <name> & 頭`},
		{"from", []float64{math.Copysign(0, -1), 1.5, 1e-7}},
		{"big", 1e21},
		{"empty_object", obj{}},
		{"empty_array", []any{}},
		{"numbers", []any{1, 2.25, json.Number("3.50")}},
		{"mixed", []any{1, "two", nil, true}},
		{"nested", obj{{"x", false}}},
	}
	got, err := encode(v)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "name": "a \"quoted\" <name> & 頭",
  "from": [0, 1.5, 0.0000001],
  "big": 1000000000000000000000,
  "empty_object": {},
  "empty_array": [],
  "numbers": [1, 2.25, 3.5],
  "mixed": [
    1,
    "two",
    null,
    true
  ],
  "nested": {
    "x": false
  }
}
`
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !json.Valid(got) {
		t.Error("not valid JSON")
	}
}

func TestEncodeRejectsNonFinite(t *testing.T) {
	for _, v := range []any{math.NaN(), []float64{0, math.Inf(1)}, obj{{"a", math.Inf(-1)}}} {
		if _, err := encode(v); err == nil {
			t.Errorf("encode(%v): no error", v)
		}
	}
	if _, err := encode(struct{}{}); err == nil {
		t.Error("encode(struct): no error")
	}
}

func TestParseJSONKeepsOrder(t *testing.T) {
	v, err := parseJSON([]byte(` {"b": 1, "a": [1, 2.50, {"c": null}], "e": {}, "s": "xé"} `))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encode(v)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "b": 1,
  "a": [
    1,
    2.5,
    {
      "c": null
    }
  ],
  "e": {},
  "s": "xé"
}
`
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, bad := range []string{``, `{"a":}`, `[1, 2`, `1 2`, `{"a" 1}`, `]`} {
		if _, err := parseJSON([]byte(bad)); err == nil {
			t.Errorf("parseJSON(%q): no error", bad)
		}
	}
}
