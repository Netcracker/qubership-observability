package main

import (
	"slices"
	"testing"
)

func TestDiff(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want []string
	}{
		{"equal objects", `{"a":1,"b":{"c":null}}`, `{"a":1,"b":{"c":null}}`, nil},
		{"key missing on the right, null on the left", `{"a":null}`, `{}`, []string{".a"}},
		{"key missing on the left, null on the right", `{}`, `{"a":null}`, []string{".a"}},
		{"nested key missing on one side", `{"s":{"t":null}}`, `{"s":{}}`, []string{".s.t"}},
		{"adjacent integers above 2^53", `{"n":9007199254740993}`, `{"n":9007199254740992}`, []string{".n"}},
		{"equal integers above 2^53", `{"n":9007199254740993}`, `{"n":9007199254740993}`, nil},
		{"different list element", `{"l":[1,2]}`, `{"l":[1,3]}`, []string{".l[1]"}},
		{"lists of different length", `{"l":[1]}`, `{"l":[1,2]}`, []string{".l"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := diff("", object(t, tt.a), object(t, tt.b)); !slices.Equal(got, tt.want) {
				t.Errorf("diff(%s, %s) = %q, want %q", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

// TestComparableKeepsIntegerPrecision checks the path an object takes before diff: both
// sides go through comparable, which copies the object.
func TestComparableKeepsIntegerPrecision(t *testing.T) {
	a := comparable(object(t, `{"metadata":{"name":"x"},"spec":{"n":9007199254740993}}`))
	b := comparable(object(t, `{"metadata":{"name":"x"},"spec":{"n":9007199254740992}}`))
	if got := diff("", a, b); !slices.Equal(got, []string{".spec.n"}) {
		t.Errorf("diff of comparable objects = %q, want [\".spec.n\"]", got)
	}
}

func object(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := decode([]byte(s), &m); err != nil {
		t.Fatalf("decode(%s): %v", s, err)
	}
	return m
}
