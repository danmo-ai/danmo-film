package jsonout

import "testing"

func TestUnwrapObject(t *testing.T) {
	dto := map[string]any{"logline": "x", "characters": []any{}}
	cases := []struct {
		name string
		in   map[string]any
	}{
		{"single key wrapper", map[string]any{"global_skeleton": dto}},
		{"named envelope", map[string]any{"data": dto}},
		{"nested envelopes", map[string]any{"result": map[string]any{"data": dto}}},
		{"already flat", dto},
	}
	for _, tc := range cases {
		got := UnwrapObject(tc.in)
		if _, ok := got["logline"]; !ok {
			t.Fatalf("%s: envelope not peeled: %+v", tc.name, got)
		}
	}
}

func TestUnwrapObjectKeepsPayloadWithExtras(t *testing.T) {
	in := map[string]any{"logline": "outer", "meta": map[string]any{"a": 1}}
	got := UnwrapObject(in)
	if got["logline"] != "outer" {
		t.Fatalf("must not peel when outer has its own payload: %+v", got)
	}
}

func TestSnippet(t *testing.T) {
	if got := Snippet("a\n  b\tc", 0); got != "a b c" {
		t.Fatalf("snippet flatten: %q", got)
	}
	if got := Snippet("abcdefg", 3); got != "abc…" {
		t.Fatalf("snippet cap: %q", got)
	}
}
