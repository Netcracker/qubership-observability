package testcluster

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const restrictedAccount = "system:serviceaccount:default:fm-restricted"

type scriptResult struct {
	output   string
	exitCode int
	elapsed  time.Duration
	deadline bool
	endedAt  time.Time
}

type lab struct {
	dir          string
	bin          string
	pids         string
	probeStarted string
	env          []string
}

func newLab(t *testing.T) lab {
	t.Helper()
	dir := t.TempDir()
	lab := lab{
		dir:          dir,
		bin:          filepath.Join(dir, "bin"),
		pids:         filepath.Join(dir, "proxy-pids"),
		probeStarted: filepath.Join(dir, "probe-started"),
	}
	mkdirAll(t, lab.bin)
	fake, err := filepath.Abs("testdata/cluster-command")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kubectl", "curl", "helm", "docker"} {
		if err := os.Symlink(fake, filepath.Join(lab.bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		pids, _ := os.ReadFile(lab.pids)
		for _, line := range strings.Fields(string(pids)) {
			pid, err := strconv.Atoi(line)
			if err != nil {
				t.Errorf("proxy PID %q = %v, want an integer", line, err)
				continue
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return lab
}

func (l lab) run(t *testing.T, fault string, limit time.Duration, script string, args ...string) scriptResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{script}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Env = append(os.Environ(),
		"PATH="+l.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"KCTX=kind-fake-fleet-manager",
		"FAULT="+fault,
		"FAKE_PROXY_PIDS="+l.pids,
		"FAKE_PROXY_IDENTITY="+filepath.Join(l.dir, "proxy-identity"),
		"FAKE_PROBE_STARTED="+l.probeStarted,
		"CAPTURE_REQUEST_TIMEOUT=2",
		"CAPTURE_PROXY_TIMEOUT=0.8",
	)
	if fault == "kubectl-stall" || fault == "curl-stall" {
		cmd.Env = append(cmd.Env, "CAPTURE_REQUEST_TIMEOUT=0.4")
	}
	cmd.Env = append(cmd.Env, l.env...)
	start := time.Now()
	output, err := cmd.CombinedOutput()
	end := time.Now()
	result := scriptResult{output: string(output), elapsed: end.Sub(start), deadline: ctx.Err() != nil, endedAt: end}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.exitCode = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("%s could not run: %v\n%s", script, err, output)
	}
	return result
}

func (r scriptResult) requireFailure(t *testing.T, diagnostic string) {
	t.Helper()
	if r.deadline || r.exitCode == 0 || !strings.Contains(r.output, diagnostic) || strings.Contains(r.output, "wrote ") {
		t.Fatalf("exit status = %d, harness deadline = %v, elapsed = %s, output:\n%s\nwant script failure with %q and no success summary",
			r.exitCode, r.deadline, r.elapsed, r.output, diagnostic)
	}
}

func (r scriptResult) requireSuccess(t *testing.T) {
	t.Helper()
	if r.deadline || r.exitCode != 0 {
		t.Fatalf("exit status = %d, harness deadline = %v, elapsed = %s, output:\n%s\nwant successful exit",
			r.exitCode, r.deadline, r.elapsed, r.output)
	}
}

func mkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, value string) {
	t.Helper()
	mkdirAll(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestCaptureStopsOnRequiredReadFailure(t *testing.T) {
	tests := []struct {
		fault      string
		diagnostic string
	}{
		{"crd-lookup", "Could not enumerate CRDs"},
		{"discovery-enumeration", "Could not enumerate API group versions"},
		{"group-discovery", "kubectl get --raw '/apis/logging.netcracker.com/v1' failed"},
		{"services-forbidden", "kubectl get --raw '/api/v1/services?limit=500' failed"},
	}
	for _, tt := range tests {
		t.Run(tt.fault, func(t *testing.T) {
			lab := newLab(t)
			out := filepath.Join(lab.dir, "capture")
			lab.run(t, tt.fault, 10*time.Second, "capture.sh", out, restrictedAccount).requireFailure(t, tt.diagnostic)
		})
	}
}

func TestCaptureRejectsStaleDirectory(t *testing.T) {
	lab := newLab(t)
	out := filepath.Join(lab.dir, "previous")
	const old = "previous capture\n"
	stale := filepath.Join(out, "api.json")
	writeFile(t, stale, old)
	result := lab.run(t, "healthy", 10*time.Second, "capture.sh", out)
	if got := readFile(t, stale); got != old {
		t.Errorf("previous api.json = %q, want %q", got, old)
	}
	result.requireFailure(t, "Choose a new capture directory")
}

func TestCaptureRequestDeadline(t *testing.T) {
	for _, tt := range []struct {
		fault      string
		diagnostic string
	}{
		{"kubectl-stall", "kubectl get --raw '/api/v1/services?limit=500' failed (exit 124"},
		{"curl-stall", "Request '/api/v1/secrets?limit=500' through kubectl proxy failed (curl exit 28"},
	} {
		t.Run(tt.fault, func(t *testing.T) {
			t.Parallel()
			lab := newLab(t)
			out := filepath.Join(lab.dir, "capture")
			result := lab.run(t, tt.fault, 10*time.Second, "capture.sh", out)
			t.Logf("elapsed = %s", result.elapsed)
			result.requireFailure(t, tt.diagnostic)
		})
	}
}

func TestCaptureAcceptsOneMillisecondRequestTimeout(t *testing.T) {
	lab := newLab(t)
	lab.env = []string{"CAPTURE_REQUEST_TIMEOUT=0.001"}
	out := filepath.Join(lab.dir, "no-crd")
	lab.run(t, "no-crd", 10*time.Second, "capture.sh", out, "--no-crd").requireSuccess(t)
}

func TestCaptureRejectsRequestTimeoutBelowOneMillisecond(t *testing.T) {
	for _, seconds := range []string{"0.0009", "0"} {
		t.Run(seconds, func(t *testing.T) {
			lab := newLab(t)
			lab.env = []string{"CAPTURE_REQUEST_TIMEOUT=" + seconds}
			out := filepath.Join(lab.dir, "no-crd")
			lab.run(t, "no-crd", 10*time.Second, "capture.sh", out, "--no-crd").
				requireFailure(t, "CAPTURE_REQUEST_TIMEOUT must be at least 0.001 seconds. Got '"+seconds+"'.")
			if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("stat capture directory = %v, want directory absent after rejecting timeout %s", err, seconds)
			}
		})
	}
}

func TestCaptureProxyStartupDeadline(t *testing.T) {
	t.Run("proxy refuses connections", func(t *testing.T) {
		t.Parallel()
		lab := newLab(t)
		out := filepath.Join(lab.dir, "capture")
		result := lab.run(t, "proxy-refused", 12*time.Second, "capture.sh", out)
		result.requireFailure(t, "kubectl proxy did not become ready within 0.8s")
		if !strings.Contains(result.output, "unable to listen on the proxy port") {
			t.Errorf("capture output = %q, want proxy bind diagnostic", result.output)
		}
	})
	t.Run("readiness request stalls", func(t *testing.T) {
		t.Parallel()
		lab := newLab(t)
		lab.env = []string{"CAPTURE_REQUEST_TIMEOUT=6", "CAPTURE_PROXY_TIMEOUT=1.5"}
		out := filepath.Join(lab.dir, "capture")
		result := lab.run(t, "proxy-stall", 15*time.Second, "capture.sh", out)
		result.requireFailure(t, "kubectl proxy did not become ready within 1.5s")
		stamp := strings.TrimSpace(readFile(t, lab.probeStarted))
		nanos, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			t.Fatalf("readiness probe timestamp = %q, want Unix nanoseconds: %v", stamp, err)
		}
		elapsed := result.endedAt.Sub(time.Unix(0, nanos))
		t.Logf("elapsed after the stalled readiness probe began = %s", elapsed)
		if elapsed >= 4*time.Second {
			t.Errorf("capture exit after the stalled readiness probe began = %s, want under 4s", elapsed)
		}
	})
}

func TestCaptureRejectsInvalidCRDList(t *testing.T) {
	for _, fault := range []string{"crd-whitespace", "crd-items-object", "crd-multiple-lists"} {
		t.Run(fault, func(t *testing.T) {
			lab := newLab(t)
			out := filepath.Join(lab.dir, "capture")
			lab.run(t, fault, 10*time.Second, "capture.sh", out).requireFailure(t, "Could not parse the CRD list")
		})
	}
}

func TestCaptureAcceptsEmptyCRDList(t *testing.T) {
	lab := newLab(t)
	out := filepath.Join(lab.dir, "capture")
	lab.run(t, "crd-empty-list", 10*time.Second, "capture.sh", out).requireSuccess(t)
	body := readFile(t, filepath.Join(out, "customresourcedefinitions.json"))
	var definitions struct{ Items []json.RawMessage }
	err := json.Unmarshal([]byte(body), &definitions)
	if err != nil || definitions.Items == nil || len(definitions.Items) != 0 {
		t.Errorf("recorded CRD definitions = %q (parse error: %v), want an empty items array", body, err)
	}
}

func TestCapturePreservesDeniedStatus(t *testing.T) {
	lab := newLab(t)
	out := filepath.Join(lab.dir, "denied")
	result := lab.run(t, "denied", 10*time.Second, "capture.sh", out, restrictedAccount)
	for _, name := range []string{
		"api__v1__pods.json",
		"apis__monitoring.coreos.com__v1__servicemonitors.json",
		"apis__logging.netcracker.com__v1__loggingservices.json",
	} {
		body := readFile(t, filepath.Join(out, name))
		var status struct {
			Kind   string
			Code   int
			Reason string
		}
		if err := json.Unmarshal([]byte(body), &status); err != nil {
			t.Fatalf("%s = %q, want JSON Status: %v", name, body, err)
		}
		if status.Kind != "Status" || status.Code != 403 || status.Reason != "Forbidden" {
			t.Errorf("%s status = %+v, want Forbidden Status 403", name, status)
		}
	}
	result.requireSuccess(t)
	body := readFile(t, filepath.Join(out, "customresourcedefinitions.json"))
	var definitions struct {
		APIVersion string
		Kind       string
		Metadata   struct{ ResourceVersion string }
		Items      []json.RawMessage
	}
	err := json.Unmarshal([]byte(body), &definitions)
	if err != nil || definitions.APIVersion != "apiextensions.k8s.io/v1" ||
		definitions.Kind != "CustomResourceDefinitionList" || definitions.Metadata.ResourceVersion != "22313" ||
		len(definitions.Items) != 2 {
		t.Errorf("recorded CRD definitions = %q (parse error: %v), want a v1 CRD list at resourceVersion 22313 with two items", body, err)
	}
	for _, field := range []string{"managedFields", "last-applied"} {
		if strings.Contains(body, field) {
			t.Errorf("recorded CRD definitions contain %q, want metadata field removed", field)
		}
	}
}

func TestCapturePreservesMissingAPIResponse(t *testing.T) {
	lab := newLab(t)
	out := filepath.Join(lab.dir, "no-crd")
	lab.run(t, "no-crd", 10*time.Second, "capture.sh", out, "--no-crd").requireSuccess(t)
	for _, name := range []string{
		"apis__operator.victoriametrics.com__v1beta1__vmagents.json",
		"apis__logging.netcracker.com__v1__loggingservices.json",
	} {
		if got := readFile(t, filepath.Join(out, name)); got != "404 page not found\n" {
			t.Errorf("%s = %q, want %q", name, got, "404 page not found\n")
		}
	}
}

func TestCaptureCompletesWhenProxyIgnoresTERM(t *testing.T) {
	lab := newLab(t)
	out := filepath.Join(lab.dir, "capture")
	lab.run(t, "proxy-ignores-term", 10*time.Second, "capture.sh", out).requireSuccess(t)
	lab.requireProxyExited(t)
	got := readFile(t, filepath.Join(out, "apis__logging.netcracker.com__v1.json"))
	var body struct{ Resources []json.RawMessage }
	if err := json.Unmarshal([]byte(got), &body); err != nil || body.Resources == nil || len(body.Resources) != 0 {
		t.Errorf("group discovery = %q, want an empty resources list", got)
	}
}

func TestCaptureStopsProxyWhenReadinessFails(t *testing.T) {
	lab := newLab(t)
	out := filepath.Join(lab.dir, "capture")
	lab.run(t, "proxy-ignores-term-unready", 10*time.Second, "capture.sh", out).
		requireFailure(t, "kubectl proxy did not become ready within 0.8s")
	lab.requireProxyExited(t)
}

func (l lab) requireProxyExited(t *testing.T) {
	t.Helper()
	pids := strings.TrimSpace(readFile(t, l.pids))
	pid, err := strconv.Atoi(pids)
	if err != nil || pid <= 0 {
		t.Fatalf("proxy PID = %q, want one positive PID (parse error: %v)", pids, err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("signal 0 to proxy PID %d after capture exit = %v, want ESRCH", pid, err)
	}
}

func (l lab) prepareOTel(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"install-otel.sh", "patch-otel-image.py"} {
		writeFile(t, filepath.Join(l.dir, name), readFile(t, name))
	}
	template := filepath.Join(l.dir, "src/qubership-open-telemetry-collector/charts/open-telemetry-collector/templates/deployment.yaml")
	writeFile(t, template, `image: {{ template "otec.image" }}`)
	return filepath.Join(l.dir, "install-otel.sh")
}

func TestInstallOTelFailsWithDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		fault      string
		diagnostic string
		events     string
		exitCode   int
	}{
		{"operator-install", "OpenTelemetry Operator installation failed", "cannot describe pods in namespace opentelemetry-operator-system", 23},
		{"collector-install", "Qubership OpenTelemetry Collector installation failed", "No resources found in otel namespace", 1},
		{"collector-missing", "Qubership OpenTelemetry Collector rollout failed", "No resources found in otel namespace", 1},
		{"demo-rollout", "Sample application rollout failed", "cannot describe pods in namespace demo-app", 24},
		{"java-not-ready", "Java sample Pod readiness failed", "Warning FailedMount", 1},
	} {
		t.Run(tt.fault, func(t *testing.T) {
			lab := newLab(t)
			result := lab.run(t, tt.fault, 5*time.Second, lab.prepareOTel(t))
			if !strings.Contains(result.output, tt.events) {
				t.Errorf("install output = %q, want diagnostics containing %q", result.output, tt.events)
			}
			if result.exitCode != tt.exitCode {
				t.Errorf("install exit status = %d, want %d", result.exitCode, tt.exitCode)
			}
			result.requireFailure(t, tt.diagnostic)
		})
	}
}

func TestInstallOTelSucceedsWhenReady(t *testing.T) {
	lab := newLab(t)
	lab.run(t, "healthy", 5*time.Second, lab.prepareOTel(t)).requireSuccess(t)
}
