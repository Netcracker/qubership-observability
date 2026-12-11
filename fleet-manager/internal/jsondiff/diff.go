// Package jsondiff compares decoded JSON and reports differences by path.
package jsondiff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
)

// Decode reads a JSON value, preserving numbers as [json.Number] in untyped fields.
func Decode(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}

// Difference gives the path and both values. Values are rendered as JSON.
// A missing key is rendered as <absent>.
type Difference struct {
	Path string
	Got  string
	Want string
}

func (d Difference) String() string {
	return fmt.Sprintf("%s = %s, want %s", d.Path, d.Got, d.Want)
}

// Compare reports differences between decoded JSON values in path order, with
// object keys sorted and array indices in order. Decode both values with [Decode]
// to preserve number precision. A difference at the root has an empty path.
func Compare(want, got any) []Difference {
	return compare("", want, got)
}

func compare(path string, want, got any) []Difference {
	wm, wok := want.(map[string]any)
	gm, gok := got.(map[string]any)
	if wok && gok {
		var out []Difference
		for _, k := range unionKeys(wm, gm) {
			child := path + "." + k
			wv, inWant := wm[k]
			gv, inGot := gm[k]
			if inWant != inGot {
				out = append(out, Difference{child, render(gv, inGot), render(wv, inWant)})
				continue
			}
			out = append(out, compare(child, wv, gv)...)
		}
		return out
	}
	ws, wok := want.([]any)
	gs, gok := got.([]any)
	if wok && gok && len(ws) == len(gs) {
		var out []Difference
		for i := range ws {
			out = append(out, compare(path+"["+strconv.Itoa(i)+"]", ws[i], gs[i])...)
		}
		return out
	}
	if reflect.DeepEqual(want, got) {
		return nil
	}
	return []Difference{{path, render(got, true), render(want, true)}}
}

func render(value any, present bool) string {
	if !present {
		return "<absent>"
	}
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%#v", value)
	}
	return string(body)
}

func unionKeys(a, b map[string]any) []string {
	keys := make(map[string]bool)
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
