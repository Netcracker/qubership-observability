package collect

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestLoggingConfigRetainsOnlyActiveFacts(t *testing.T) {
	files := map[string][]byte{
		"fluent-bit.conf": []byte("@INCLUDE /fluent-bit/etc/input-containerd.conf\n" +
			"@INCLUDE /fluent-bit/etc/output-http.conf\n"),
		"input-containerd.conf": []byte("[INPUT]\n Name tail\n Path /var/log/pods/*/*/*.log\n" +
			" Exclude_Path /var/log/pods/noisy_*/*/*.log\n"),
		"input-audit.conf": []byte("[INPUT]\n Name tail\n Path /var/log/audit/audit.log\n"),
		"output-http.conf": []byte("[OUTPUT]\n Name http\n" +
			" Host https://fixture-user:fixture-value@logs.example.org:9428/write?extra=fixture-query\n" +
			" Header X-Example fixture-header\n"),
	}
	parsed, ok := parseLoggingConfig(files, loggingLayouts[1], nil)
	if !ok {
		t.Errorf("parseLoggingConfig of fluent-bit.conf and its two active includes returned ok=%t, want true", ok)
	}
	body, err := json.Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"excludeLayouts":{"/var/log/pods/noisy_*/*/*.log":["pods"]},"exclusionsKnown":true,"outputs":[{"host":"logs.example.org","port":"9428","type":"http"}],` +
		`"outputsKnown":true,"patterns":["/var/log/pods/noisy_*/*/*.log"],"sources":[],"systemTypes":[]}`
	if string(body) != want {
		if strings.Contains(string(body), "fixture-") {
			t.Fatal("logging facts retained a synthetic credential, header, or query parameter")
		}
		t.Errorf("logging facts = %s, want %s", body, want)
	}
}

func TestLoggingConfigMissingActiveIncludeIsUnavailable(t *testing.T) {
	files := map[string][]byte{
		"fluent.conf": []byte("@include /fluentd/etc/output.conf"),
	}
	parsed, ok := parseLoggingConfig(files, loggingLayouts[0], nil)
	if ok || parsed != nil {
		t.Fatalf("configuration with a missing active include = (%v, %t), want (nil, false)", parsed, ok)
	}
}

func TestRunReadsAndRedactsOwnedLoggingConfiguration(t *testing.T) {
	const (
		namespace   = "logging"
		requestPath = "/api/v1/namespaces/logging/secrets/logging-fluentd"
	)
	for _, tc := range []struct {
		name, outcome string
		status        int
		payload       string
	}{
		{
			name: "owned and mounted", outcome: "ok", status: 200,
			payload: configurationResponse("@include /fluentd/etc/check.conf\n<match **>\n @type gelf\n" +
				" host \"#{ENV['GRAYLOG_HOST']}\"\n port \"#{ENV['GRAYLOG_PORT']}\"\n</match>"),
		},
		{name: "missing", outcome: "absent", status: 404, payload: "fixture-response"},
		{name: "forbidden", outcome: "forbidden", status: 403, payload: "fixture-response"},
		{name: "malformed", outcome: "failed", status: 200, payload: "fixture-response"},
		{name: "oversized", outcome: "failed", status: 200, payload: strings.Repeat("x", maxSecretResponseBytes+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gets := 0
			ds := need("apps/v1/daemonsets")
			ds.Projection = &snapshot.Projection{
				Fields: []string{"metadata.ownerReferences", "spec.template.spec.volumes",
					"spec.template.spec.containers.name", "spec.template.spec.containers.volumeMounts"},
				Env: []string{"GRAYLOG_HOST", "GRAYLOG_PORT"},
			}
			config := snapshot.Need{Resource: snapshot.LoggingConfig, Derived: &snapshot.NamedConfigurationNeed{}}
			snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/apis/logging.netcracker.com/v1":
					return reply(200, `{"groupVersion":"logging.netcracker.com/v1","resources":[{"name":"loggingservices","namespaced":true}]}`), nil
				case "/apis/logging.netcracker.com/v1/loggingservices":
					return reply(200, `{"items":[{"apiVersion":"logging.netcracker.com/v1","kind":"LoggingService",
						"metadata":{"name":"logging","namespace":"logging","uid":"owner"}}]}`), nil
				case "/apis/apps/v1":
					return reply(200, `{"groupVersion":"apps/v1","resources":[{"name":"daemonsets","namespaced":true}]}`), nil
				case "/apis/apps/v1/daemonsets":
					return reply(200, `{"items":[{"metadata":{"name":"logging-fluentd","namespace":"logging","ownerReferences":[
						{"apiVersion":"logging.netcracker.com/v1","kind":"LoggingService","name":"logging","uid":"owner","controller":true}]},
						"spec":{"template":{"spec":{"volumes":[{"name":"config","secret":{"secretName":"logging-fluentd"}},
						{"name":"other","secret":{"secretName":"unapproved"}}],"containers":[
						{"name":"logging-fluentd","volumeMounts":[{"name":"config","mountPath":"/fluentd/etc"}],"env":[
						{"name":"GRAYLOG_HOST","value":"https://user:fixture-value@graylog.example.org/path?extra=fixture-query"},
						{"name":"GRAYLOG_PORT","value":"12201"}]}]}}}}]}`), nil
				case requestPath:
					if req.Method != http.MethodGet {
						t.Errorf("configuration request method = %s, want GET", req.Method)
					}
					gets++
					return reply(tc.status, tc.payload), nil
				default:
					t.Errorf("unexpected logging configuration request %s %s", req.Method, req.URL.Path)
					return reply(404, ""), nil
				}
			}, need(snapshot.LoggingServices), ds, config)
			facts := snap.Derived[snapshot.LoggingConfig].Items
			if gets != 1 || len(facts) != 1 {
				t.Fatalf("configuration requests/facts = %d/%d, want 1/1", gets, len(facts))
			}
			fact := facts[0].(map[string]any)
			if fact["outcome"] != tc.outcome || fact["namespace"] != namespace {
				t.Errorf("configuration outcome/namespace = %v/%v, want %s/%s",
					fact["outcome"], fact["namespace"], tc.outcome, namespace)
			}
			body, err := json.Marshal(snap)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(body), "fixture-") {
				t.Fatal("snapshot retained synthetic private response data")
			}
			if tc.outcome == "ok" {
				outputs := fact["outputs"].([]any)
				if len(outputs) != 1 {
					t.Fatalf("active destinations = %d, want 1; probe must be excluded", len(outputs))
				}
				output := outputs[0].(map[string]any)
				if output["host"] != "graylog.example.org" || output["port"] != "12201" {
					t.Error("Graylog output did not retain the expected sanitized host and port")
				}
			}
		})
	}
}

func configurationResponse(main string) string {
	data, _ := json.Marshal(map[string]map[string][]byte{"data": {
		"fluent.conf": []byte(main),
		"check.conf":  []byte("<match none>\n @type gelf\n host probe.example.org\n port 12201\n</match>"),
	}})
	return string(data)
}

func TestLoggingCustomKeysRetainPresenceAcrossLayouts(t *testing.T) {
	owner := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{
		"fluentbit": map[string]any{
			"customOutputConf": "present",
			"customLuaScriptConf": map[string]any{
				"parsers.conf": "present", "transform": "present", "output-custom.conf": "present",
				"loki-labels.json": "present",
			},
			"aggregator": map[string]any{
				"customOutputConf":    "present",
				"customLuaScriptConf": map[string]any{"output-custom.conf": "present", "loki-labels.json": "present"},
			},
		},
	}}}
	files := map[string][]byte{
		"input-custom.conf": nil, "output-custom.conf": []byte("synthetic configuration"),
		"parsers.conf": []byte("synthetic replacement"), "transform": []byte("synthetic Lua"),
		"stale.lua": []byte("synthetic Lua"), "count_fields.lua": []byte("built-in Lua"),
	}
	for _, test := range []struct {
		name       string
		keys       map[string]any
		collisions map[string]string
	}{
		{"logging-fluentd", map[string]any{"input-custom.conf": false, "output-custom.conf": true}, map[string]string{}},
		{"logging-fluentbit", map[string]any{
			"input-custom.conf": false, "output-custom.conf": true, "parsers.conf": true,
			"transform": true, "stale.lua": true,
		}, map[string]string{
			"parsers.conf":       "Lua key overrides a generated configuration key when applied",
			"output-custom.conf": "customOutputConf takes precedence over the Lua key in standalone mode",
			"loki-labels.json":   "generated Loki labels take precedence when label mapping is enabled",
		}},
		{"logging-fluentbit-forwarder", map[string]any{
			"input-custom.conf": false, "output-custom.conf": true, "parsers.conf": true,
			"transform": true, "stale.lua": true, "count_fields.lua": true,
		}, map[string]string{"parsers.conf": "Lua key overrides a generated configuration key when applied"}},
		{"logging-fluentbit-aggregator", map[string]any{
			"input-custom.conf": false, "output-custom.conf": true, "stale.lua": true,
		}, map[string]string{
			"output-custom.conf": "Lua key overrides a generated configuration key when applied",
			"loki-labels.json":   "Lua key takes precedence over generated Loki labels when label mapping is enabled",
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			index := slices.IndexFunc(loggingLayouts, func(layout loggingLayout) bool { return layout.name == test.name })
			if index < 0 {
				t.Fatalf("no collector layout for %q", test.name)
			}
			keys, collisions := loggingCustomKeys(owner, loggingLayouts[index], files)
			if !reflect.DeepEqual(keys, test.keys) || !reflect.DeepEqual(collisions, test.collisions) {
				t.Errorf("mounted keys and overrides = %v, %v; want %v, %v", keys, collisions, test.keys, test.collisions)
			}
		})
	}
}

func TestRunReadsOnlyForwarderCustomKeyFacts(t *testing.T) {
	apiVersion := strings.TrimSuffix(snapshot.LoggingServices, "/loggingservices")
	for _, test := range []struct {
		name string
		code int
		want map[string]any
	}{
		{"readable", http.StatusOK, map[string]any{"forwarder.lua": true, "filter-custom.conf": false}},
		{"forbidden", http.StatusForbidden, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			gets := 0
			service := snapshot.Need{Resource: snapshot.LoggingServices, Projection: &snapshot.Projection{
				Fields: []string{"metadata.uid", "spec.fluentbit.customLuaScriptConf"},
			}}
			config := snapshot.Need{Resource: snapshot.LoggingForwarderConfig, Derived: &snapshot.NamedConfigurationNeed{}}
			snap := run(t, t.Context(), func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/apis/" + apiVersion:
					return reply(200, `{"groupVersion":"`+apiVersion+`","resources":[{"name":"loggingservices","namespaced":true}]}`), nil
				case "/apis/" + snapshot.LoggingServices:
					return reply(200, `{"items":[{"apiVersion":"`+apiVersion+`","kind":"LoggingService",
						"metadata":{"name":"logging","namespace":"logging","uid":"owner"},
						"spec":{"fluentbit":{"customLuaScriptConf":{"forwarder.lua":"synthetic-declared-body"}}}}]}`), nil
				case "/apis/apps/v1":
					return reply(200, `{"groupVersion":"apps/v1","resources":[{"name":"daemonsets","namespaced":true}]}`), nil
				case "/apis/apps/v1/daemonsets":
					return reply(200, `{"items":[{"metadata":{"name":"logging-fluentbit-forwarder","namespace":"logging",
						"ownerReferences":[{"apiVersion":"`+apiVersion+`","kind":"LoggingService","name":"logging","uid":"owner","controller":true}]},
						"spec":{"template":{"spec":{"volumes":[{"name":"config","configMap":{"name":"logging-fluentbit-forwarder"}}],
						"containers":[{"name":"logging-fluentbit-forwarder","volumeMounts":[{"name":"config","mountPath":"/fluent-bit/etc"}]}]}}}}]}`), nil
				case "/api/v1/namespaces/logging/configmaps/logging-fluentbit-forwarder":
					gets++
					if req.Method != http.MethodGet {
						t.Errorf("configuration request method = %s, want GET", req.Method)
					}
					return reply(test.code, `{"data":{"fluent-bit.conf":"","filter-custom.conf":"","forwarder.lua":"synthetic-mounted-body"}}`), nil
				default:
					t.Errorf("unexpected logging configuration request %s %s", req.Method, req.URL.Path)
					return reply(404, ""), nil
				}
			}, service, need("apps/v1/daemonsets"), config)
			facts := snap.Derived[snapshot.LoggingForwarderConfig].Items
			if gets != 1 || len(facts) != 1 {
				t.Fatalf("configuration requests/facts = %d/%d, want 1/1", gets, len(facts))
			}
			fact := facts[0].(map[string]any)
			keys, _ := fact["customKeys"].(map[string]any)
			if !reflect.DeepEqual(keys, test.want) {
				t.Errorf("forwarder custom keys = %v, want %v", keys, test.want)
			}
			if test.code == http.StatusForbidden && fact["outcome"] != "forbidden" {
				t.Errorf("denied ConfigMap read outcome = %v, want forbidden", fact["outcome"])
			}
			body, err := json.Marshal(snap)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(body), "synthetic-") {
				t.Error("snapshot retained synthetic custom configuration contents")
			}
		})
	}
}

func TestLoggingConfigRejectsUnbalancedFluentdBlocks(t *testing.T) {
	for name, main := range map[string]string{
		"open match":             "<match **>\n @type http",
		"open included source":   "@include input.conf",
		"unexpected close":       "</source>",
		"mismatched output tags": "<match **>\n</store>",
	} {
		files := map[string][]byte{"fluent.conf": []byte(main), "input.conf": []byte("<source>\n @type tail")}
		if got := loggingConfigFact(200, files, loggingLayouts[0], nil)["outcome"]; got != "failed" {
			t.Errorf("%s outcome = %v, want failed", name, got)
		}
	}
}

func TestLoggingConfigNestedStore(t *testing.T) {
	files := map[string][]byte{"fluent.conf": []byte("<match **>\n @type copy\n <store>\n @type forward\n host logs\n port 24224\n </store>\n</match>")}
	want := []any{map[string]any{"type": "forward", "host": "logs", "port": "24224"}}
	if got := loggingConfigFact(200, files, loggingLayouts[0], nil)["outputs"]; !reflect.DeepEqual(got, want) {
		t.Errorf("nested store outputs = %v, want %v", got, want)
	}
}

func TestLoggingConfigForwarderWildcard(t *testing.T) {
	files := map[string][]byte{
		"fluent-bit.conf": []byte("@INCLUDE output-*.conf"),
		"inactive.conf":   []byte("@INCLUDE missing.conf"),
	}
	var want []any
	for _, host := range []string{"extra", "forward"} {
		files["output-"+host+".conf"] = []byte("[OUTPUT]\n Name forward\n Host " + host + "\n Port 24224")
		want = append(want, map[string]any{"type": "forward", "host": host, "port": "24224"})
		fact := loggingConfigFact(200, files, loggingLayouts[2], nil)
		if fact["outputsKnown"] != true || !reflect.DeepEqual(fact["outputs"], want) {
			t.Errorf("wildcard outputs = %v (known %v), want %v", fact["outputs"], fact["outputsKnown"], want)
		}
	}
}

func TestLoggingPatternsRejectInvalidGlobs(t *testing.T) {
	for _, path := range []string{"/var/log/pods/[", "/var/log/pods/*/[a"} {
		if _, known := loggingPatterns(path, false); known {
			t.Errorf("loggingPatterns(%q) marked an invalid glob as known", path)
		}
	}
	if _, known := loggingPatterns("/var/log/pods/*/[ab]*", false); !known {
		t.Error("valid character class rejected")
	}
}
