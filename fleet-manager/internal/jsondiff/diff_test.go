package jsondiff

import (
	"slices"
	"testing"
)

func TestCompare(t *testing.T) {
	tests := []struct {
		name      string
		wantJSON  string
		gotJSON   string
		wantDiffs []string
	}{
		{"equal objects", `{"a":1,"b":{"c":null}}`, `{"a":1,"b":{"c":null}}`, nil},
		{"expected null key is absent", `{"a":null}`, `{}`, []string{".a = <absent>, want null"}},
		{"absent key appears as null", `{}`, `{"a":null}`, []string{".a = null, want <absent>"}},
		{"nested null key is absent", `{"s":{"t":null}}`, `{"s":{}}`, []string{".s.t = <absent>, want null"}},
		{"distinct large integers", `{"n":9007199254740993}`, `{"n":9007199254740992}`,
			[]string{".n = 9007199254740992, want 9007199254740993"}},
		{"equal large integers", `{"n":9007199254740993}`, `{"n":9007199254740993}`, nil},
		{"different list element", `{"l":[1,2]}`, `{"l":[1,3]}`, []string{".l[1] = 3, want 2"}},
		{"lists of different length", `{"l":[1]}`, `{"l":[1,2]}`, []string{".l = [1,2], want [1]"}},
		{"different fields in key order", `{"z":2,"a":"old"}`, `{"z":1,"a":"new"}`,
			[]string{`.a = "new", want "old"`, ".z = 1, want 2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diffs := Compare(decodeValue(t, tt.wantJSON), decodeValue(t, tt.gotJSON))
			var got []string
			for _, diff := range diffs {
				got = append(got, diff.String())
			}
			if !slices.Equal(got, tt.wantDiffs) {
				t.Errorf("Compare(want %s, got %s) = %q, want %q", tt.wantJSON, tt.gotJSON, got, tt.wantDiffs)
			}
		})
	}
}

func decodeValue(t *testing.T, data string) any {
	t.Helper()
	var value any
	if err := Decode([]byte(data), &value); err != nil {
		t.Fatalf("Decode(%s): %v", data, err)
	}
	return value
}
