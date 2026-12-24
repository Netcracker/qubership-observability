package capture

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const redacted = "__REDACTED__"

func TestRecordingsContainNoCredentials(t *testing.T) {
	if out, err := exec.Command("python3", "redact-recording.py", "check-fixtures").CombinedOutput(); err != nil {
		t.Errorf("recording credential guard: %v\n%s", err, out)
	}
}

func redactResponse(t *testing.T, item map[string]any) map[string]any {
	t.Helper()
	payload, err := json.Marshal(item)
	if err != nil {
		t.Fatal("could not encode fixture")
	}
	cmd := exec.Command("python3", "redact-recording.py", "response")
	cmd.Stdin = bytes.NewReader(payload)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("redaction failed: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(output, &got); err != nil {
		t.Fatal("redactor returned malformed JSON")
	}
	return got
}

func fieldValue(obj map[string]any, path []string) any {
	var current any = obj
	for _, key := range path {
		mapping, _ := current.(map[string]any)
		current = mapping[key]
	}
	return current
}

func TestRecordingRedactorKeepsReferencesAndRemovesCredentialMaterial(t *testing.T) {
	secret := map[string]any{
		"kind": "Secret",
		"metadata": map[string]any{"annotations": map[string]any{
			"kopf.zalando.org/last-handled-configuration": `{"data":{"user":"fixture-private"}}`,
			"custom":                         `{"stringData":{"k":"fixture-private"}}`,
			"rabbitmq.example/erlang-cookie": "fixture-private",
			"preserve":                       "setting",
		}},
		"data":       map[string]any{"cookie": "fixture-private"},
		"stringData": map[string]any{"user": "fixture-private"},
	}
	tests := []struct {
		name  string
		input map[string]any
		path  string
		want  any
	}{
		{"Kopf annotation", secret, "metadata.annotations.kopf", nil},
		{"custom annotation carrying stringData", secret, "metadata.annotations.custom", nil},
		{"credential annotation key", secret, "metadata.annotations.rabbitmq.example/erlang-cookie", redacted},
		{"ordinary annotation", secret, "metadata.annotations.preserve", "setting"},
		{"Secret data key", secret, "data.cookie", redacted},
		{"Secret stringData key", secret, "stringData.user", redacted},
		{"credential in custom resource", map[string]any{
			"kind": "RabbitMQService", "spec": map[string]any{"erlangCookie": "fixture-private"},
		}, "spec.erlangCookie", redacted},
		{"ConfigMap binary key", map[string]any{
			"kind": "ConfigMap", "binaryData": map[string]any{"erlang-cookie": base64.StdEncoding.EncodeToString([]byte("fixture-private"))},
		}, "binaryData.erlang-cookie", redacted},
		{"Kubernetes runtime reference", map[string]any{"name": "HTTP_PASSWD", "value": "$(BACKEND_PASSWORD)"}, "value", "$(BACKEND_PASSWORD)"},
		{"literal environment credential", map[string]any{"name": "HTTP_PASSWD", "value": "fixture-private"}, "value", redacted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := strings.Split(tc.path, ".")
			switch tc.name {
			case "Kopf annotation":
				path = []string{"metadata", "annotations", "kopf.zalando.org/last-handled-configuration"}
			case "credential annotation key":
				path = []string{"metadata", "annotations", "rabbitmq.example/erlang-cookie"}
			}
			if fieldValue(redactResponse(t, tc.input), path) != tc.want {
				t.Errorf("unexpected redaction or missing field at %s", strings.Join(path, "."))
			}
		})
	}
}

func TestEmbeddedConfigurationRedaction(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		retained    string
		redacts     bool
	}{
		{"INI password and host", "host=localhost\npassword = \"fixture-private\"\nport=9121", "port=9121", true},
		{"multiword password", "password = fixture-private first fixture-private second", "", true},
		{"YAML quoted key and block", "\"erlangCookie\": |-\n  fixture-private\nhost: localhost", "host: localhost", true},
		{"YAML credential list", "password:\n  - fixture-private\nhost: localhost", "host: localhost", true},
		{"XML hash", "<password_sha256_hex>fixture-private</password_sha256_hex>", "", true},
		{"XML CDATA", "<password><![CDATA[fixture-private]]></password>", "", true},
		{"XML mixed credential text", "<password><piece/>fixture-private</password>", "", true},
		{"XML element reference", "<password>$(ENV)</password>", "", false},
		{"XML attribute reference", `<service password="${ENV}"/>`, "", false},
		{"embedded YAML reference", "password: ${ENV}", "", false},
		{"JSON Unicode key", `{"pass\u0077ord":"fixture-private","host":"localhost"}`, "localhost", true},
		{"secret key", "secret_key = fixture-private", "", true},
		{"reference with literal suffix", "password = ${ENV}fixture-private", "", true},
		{"configuration references", "password_file: /mounted/credentials\npasswordSecretRef: backend", "", false},
		{"pipeline rate setting", "token_bucket_size: 100", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const key = "settings"
			obj := map[string]any{"kind": "ConfigMap", "data": map[string]any{key: tc.input}}
			settings, ok := fieldValue(redactResponse(t, obj), []string{"data", key}).(string)
			if !ok {
				t.Fatal("data.settings was lost")
			}
			if tc.redacts && (strings.Contains(settings, "fixture-private") || !strings.Contains(settings, redacted)) {
				t.Error("data.settings did not redact the synthetic value")
			}
			if !tc.redacts && settings != tc.input {
				t.Error("data.settings changed a safe setting")
			}
			if !strings.Contains(settings, tc.retained) {
				t.Error("data.settings lost a safe setting")
			}
		})
	}
}

func pack(t *testing.T, text string) string {
	t.Helper()
	var data bytes.Buffer
	zipper := gzip.NewWriter(&data)
	if _, err := zipper.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := zipper.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(data.Bytes())
}

func TestRecordingVMAgentExceptionRequiresCanonicalJobs(t *testing.T) {
	const key = "vmagent.yaml.gz"
	for _, tc := range []struct {
		name, body string
		keep       bool
	}{
		{"extractor projection", `{"scrape_configs": [{"job_name": "demo"}]}`, true},
		{"duplicate scrape field", `{"scrape_configs":[{"password":"fixture-private"}],"scrape_configs":[{"job_name":"demo"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obj := map[string]any{
				"kind": "Secret", "metadata": map[string]any{"name": "vmagent-demo"},
				"data": map[string]any{key: pack(t, tc.body)},
			}
			got := fieldValue(redactResponse(t, obj), []string{"data", key})
			if got == nil || tc.keep == (got == redacted) {
				t.Error("unexpected redaction for data.vmagent.yaml.gz")
			}
		})
	}
}

func TestRecordingArchiveGuard(t *testing.T) {
	for _, tc := range []struct {
		name, member, body string
		pass               bool
	}{
		{"known missing API response", "capture/api__v1__pods.json", "404 page not found\n", true},
		{"malformed API response", "capture/api__v1__pods.json", "404 unexpected response\n", false},
		{"nested compressed member", "capture/objects.json.gz", "unsupported recording", false},
		{"external cases cannot grant exceptions", "cases/capture.json",
			`{"kind":"Secret","stringData":{"fluent-bit.conf":"fixture-private"}}`, false},
		{"captured annotation value", "capture/objects.json",
			`{"kind":"Secret","metadata":{"annotations":{"rabbitmq.example/erlang-cookie":"fixture-private"}}}`, false},
		{"captured binary ConfigMap value", "capture/objects.json",
			`{"kind":"ConfigMap","binaryData":{"erlang-cookie":"Zml4dHVyZS1wcml2YXRl"}}`, false},
		{"captured custom resource value", "capture/objects.json",
			`{"kind":"RabbitMQService","spec":{"erlangCookie":"fixture-private"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "capture.tar")
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			w := tar.NewWriter(file)
			body := []byte(tc.body)
			if err := w.WriteHeader(&tar.Header{Name: tc.member, Mode: 0o600, Size: int64(len(body))}); err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(body); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("python3", "redact-recording.py", "check", path).CombinedOutput()
			if (err == nil) != tc.pass || bytes.Contains(out, []byte("fixture-private")) {
				t.Error("archive guard returned the wrong verdict or exposed the fixture value")
			}
			if tc.name == "known missing API response" || tc.name == "malformed API response" {
				dest := filepath.Join(t.TempDir(), "capture")
				if err := exec.Command("python3", "redact-recording.py", "unpack", path, dest).Run(); (err == nil) != tc.pass {
					t.Error("unpack returned the wrong verdict for the API response")
				} else if err == nil && readFile(t, filepath.Join(dest, "api__v1__pods.json")) != tc.body {
					t.Error("unpack changed the fixed missing-API response")
				}
			}
		})
	}
}

func TestRecordingProjection(t *testing.T) {
	if out, err := exec.Command("python3", "-m", "unittest", "discover", "-s", "testdata").CombinedOutput(); err != nil {
		t.Errorf("recording projection: %v\n%s", err, out)
	}
}

func TestCaptureVMAgentSecrets(t *testing.T) {
	lab := newLab(t)
	out := filepath.Join(lab.dir, "capture")
	lab.run(t, "agents", 20*time.Second, "capture.sh", out).requireSuccess(t)
	if err := exec.Command("python3", "redact-recording.py", "check", out).Run(); err != nil {
		t.Fatalf("guard rejected capture: %v", err)
	}
	if got := strings.Count(readFile(t, filepath.Join(out, "api__v1__secrets.json")), "vmagent.yaml.gz"); got != 2 {
		t.Errorf("got %d projections, want 2 for vmagent and vmagent-k8s", got)
	}
}
