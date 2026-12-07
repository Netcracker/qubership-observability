package main

import (
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/jsondiff"
)

// TestComparableKeepsIntegerPrecision checks the path an object takes before diff: both
// sides go through comparable, which copies the object.
func TestComparableKeepsIntegerPrecision(t *testing.T) {
	a := comparable(object(t, `{"metadata":{"name":"x"},"spec":{"n":9007199254740993}}`))
	b := comparable(object(t, `{"metadata":{"name":"x"},"spec":{"n":9007199254740992}}`))
	want := jsondiff.Difference{Path: ".spec.n", Got: "9007199254740992", Want: "9007199254740993"}
	if got := jsondiff.Compare(a, b); len(got) != 1 || got[0] != want {
		t.Errorf("compare after comparable = %v, want [%v]", got, want)
	}
}

func object(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := jsondiff.Decode([]byte(s), &m); err != nil {
		t.Fatalf("decode(%s): %v", s, err)
	}
	return m
}
