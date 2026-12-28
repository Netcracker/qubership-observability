package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestFromDocumentEscapesScriptCharactersThatTheDocumentHoldsLiterally(t *testing.T) {
	const text = "</script><script>&\u2028\u2029"
	quoted, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Replace(clusterFixture, `"name":"prod"`, `"name":`+string(quoted), 1)
	input = strings.Replace(input, `"results":{}`, `"results":{"MON-010":{"status":"ok","value":"installed",
		"evidence":[{"resource":"v1/services","namespace":"apps","name":"demo","field":"counter","value":9007199254740993}]}}`, 1)
	literal := literalDocument(t, buildReport(t, load(t, seed(t, t.TempDir(), "collected.json", input))))
	for _, char := range []rune{'<', '>', '&', '\u2028', '\u2029'} {
		if !bytes.ContainsRune(literal, char) {
			t.Fatalf("test document lacks a literal %U, so it cannot show the escaping", char)
		}
	}

	report, err := FromDocument(literal)
	if err != nil {
		t.Fatalf("FromDocument(): %v", err)
	}
	html, err := HTML([]byte(testTemplate), report)
	if err != nil {
		t.Fatalf("HTML(FromDocument()): %v", err)
	}
	data := bytes.TrimSuffix(bytes.TrimPrefix(html, []byte(templateStart)), []byte(templateEnd))
	var doc struct {
		Clusters []struct {
			Cluster struct{ Name string }
			Runs    []struct {
				Results map[string]struct{ Evidence []struct{ Value json.Number } }
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		t.Fatalf("decode HTML report block: %v", err)
	}
	if got := doc.Clusters[0].Cluster.Name; got != text {
		t.Errorf("FromDocument() cluster name = %q, want %q", got, text)
	}
	if got, want := doc.Clusters[0].Runs[0].Results["MON-010"].Evidence[0].Value, json.Number("9007199254740993"); got != want {
		t.Errorf("FromDocument() evidence value = %s, want %s", got, want)
	}
}

func TestFromDocumentRejectsADocumentOutsideTheSchema(t *testing.T) {
	data, err := json.Marshal(buildReport(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	invalid := bytes.Replace(data, []byte(`"clusters":[]`), []byte(`"clusters":{}`), 1)
	_, err = FromDocument(invalid)
	requireErrorParts(t, "FromDocument", err, "validate report document", "/clusters")
}

func TestMarshalJSONReturnsTheDocumentThatHTMLSubstitutes(t *testing.T) {
	report := buildReport(t, nil)
	got, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal(report): %v", err)
	}
	html, err := HTML([]byte(testTemplate), report)
	if err != nil {
		t.Fatalf("HTML(): %v", err)
	}
	if want := bytes.TrimSuffix(bytes.TrimPrefix(html, []byte(templateStart)), []byte(templateEnd)); !bytes.Equal(got, want) {
		t.Errorf("json.Marshal(report) = %s, want %s", got, want)
	}
}

func TestMarshalJSONRejectsAZeroReport(t *testing.T) {
	_, err := Report{}.MarshalJSON()
	if !errors.Is(err, errNoDocument) {
		t.Errorf("Report{}.MarshalJSON() error = %v, want %v", err, errNoDocument)
	}
}

// literalDocument encodes the document of report with <, >, &, U+2028, and U+2029
// written as themselves, which encoding/json never produces on its own.
func literalDocument(t *testing.T, report Report) []byte {
	t.Helper()
	var doc any
	decoder := json.NewDecoder(bytes.NewReader(report.data))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(doc); err != nil {
		t.Fatal(err)
	}
	return []byte(strings.NewReplacer(`\u2028`, "\u2028", `\u2029`, "\u2029").Replace(buffer.String()))
}
