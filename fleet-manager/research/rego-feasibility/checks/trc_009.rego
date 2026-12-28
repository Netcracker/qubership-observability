# METADATA
# title: TRC-009 Active configuration and pipelines
# description: |
#   Follows the Qubership OpenTelemetry collector's --config argument to the volume
#   mount, the ConfigMap, and the key that hold its configuration, parses the YAML,
#   resolves every pipeline reference, and names the installation mode by the
#   component that mode generates, once a pipeline uses it (see mode). A configuration
#   with no pipeline that has a receiver and an exporter is "no pipeline".
# custom:
#   check: TRC-009
#   component: qubership-open-telemetry-collector
#   needs:
#     - resource: apps/v1/deployments
#     - resource: v1/configmaps
#       namespaces: anchor:apps/v1/deployments?labelSelector=app.kubernetes.io/part-of=open-telemetry-collector
package fleet.checks.trc_009

import data.fleet.lib.kubernetes as k8s
import rego.v1

deployments := "apps/v1/deployments"

configmaps := "v1/configmaps"

default result := {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}

result := k8s.limitation_for(deployments) if not k8s.readable(deployments)

result := {"status": "not_applicable", "value": "not applicable", "reason": "no Qubership OpenTelemetry collector Deployment"} if {
	k8s.readable(deployments)
	count(collectors) == 0
}

result := {"status": "limitation", "value": "unknown", "reason": sprintf("%d collector Deployments; TRC-009 reports one", [count(collectors)])} if {
	count(collectors) > 1
}

result := from_collector(d) if {
	count(collectors) == 1
	some d in collectors
}

collectors := [d |
	some d in k8s.items(deployments)
	k8s.labels(d)["app.kubernetes.io/part-of"] == "open-telemetry-collector"
]

# --- Where the configuration lives ---------------------------------------------------

# The --config value, from command and args together: "--config <path>" or "--config=<path>".
config_path(c) := path if {
	argv := array.concat(k8s.field(c, "command", []), k8s.field(c, "args", []))
	some i, a in argv
	a == "--config"
	path := argv[i + 1]
} else := path if {
	argv := array.concat(k8s.field(c, "command", []), k8s.field(c, "args", []))
	some a in argv
	startswith(a, "--config=")
	path := substring(a, count("--config="), -1)
}

# The volume mounted at a directory that contains the path, and the path inside it.
source(d, c, path) := {"volume": v, "relative": rel} if {
	some m in c.volumeMounts
	dir := trim_suffix(m.mountPath, "/")
	startswith(path, concat("", [dir, "/"]))
	rel := substring(path, count(dir) + 1, -1)
	some v in d.spec.template.spec.volumes
	v.name == m.name
}

# The ConfigMap key behind a relative path. A volume with items projects only the listed
# keys, each at its path; an absent, null, or empty items list projects every key under
# its own name. Undefined when items list no key at that path.
configmap_key(v, rel) := item.key if {
	some item in configmap_items(v)
	item.path == rel
} else := rel if count(configmap_items(v)) == 0

configmap_items(v) := k8s.field(v.configMap, "items", [])

# The containers with a --config argument. The rule reads the configuration only when
# exactly one container has one.
config_containers(d) := [c | some c in d.spec.template.spec.containers; config_path(c)]

from_collector(d) := {"status": "limitation", "value": "unknown", "reason": "the collector container has no --config argument"} if {
	count(config_containers(d)) == 0
} else := from_path(d, c, config_path(c)) if {
	[c] := config_containers(d)
} else := {"status": "limitation", "value": "unknown", "reason": sprintf("%d containers of Deployment %s/%s have a --config argument; TRC-009 reads one", [count(config_containers(d)), d.metadata.namespace, d.metadata.name])}

from_path(d, c, path) := {"status": "limitation", "value": "unknown", "reason": sprintf("no volume mount contains %s", [path])} if {
	not source(d, c, path)
} else := {"status": "limitation", "value": "unknown", "reason": sprintf("the configuration is in Secret %s, which is not read", [s.volume.secret.secretName])} if {
	s := source(d, c, path)
	s.volume.secret
} else := r if {
	s := source(d, c, path)
	s.volume.configMap
	key := configmap_key(s.volume, s.relative)
	r := from_configmap(d, path, s.volume.configMap.name, key)
} else := {"status": "problem", "value": "missing", "reason": sprintf("volume %s projects no key of ConfigMap %s to %s", [s.volume.name, s.volume.configMap.name, s.relative])} if {
	s := source(d, c, path)
	s.volume.configMap
	not configmap_key(s.volume, s.relative)
} else := {"status": "limitation", "value": "unknown", "reason": sprintf("the configuration is in the %s volume %s, which the rule cannot read", [concat(", ", volume_types(s.volume)), s.volume.name])} if {
	s := source(d, c, path)
}

# The type of a volume is the key beside its name, such as emptyDir or hostPath.
volume_types(v) := sort([k | some k, _ in v; k != "name"])

# --- Reading and parsing the configuration ----------------------------------------------

from_configmap(_, _, _, _) := k8s.limitation_for(configmaps) if not k8s.readable(configmaps)

from_configmap(d, path, name, key) := {
	"status": "problem", "value": "missing",
	"reason": sprintf("ConfigMap %s/%s with key %s, mounted for %s, does not exist", [d.metadata.namespace, name, key, path]),
} if {
	k8s.readable(configmaps)
	not text_of(d.metadata.namespace, name, key)
}

from_configmap(d, _, name, key) := {"status": "limitation", "value": "unknown", "reason": sprintf("ConfigMap %s key %s is not valid YAML", [name, key])} if {
	text := text_of(d.metadata.namespace, name, key)
	not yaml.is_valid(text)
}

from_configmap(d, path, name, key) := judge(d, path, name, key, yaml.unmarshal(text)) if {
	text := text_of(d.metadata.namespace, name, key)
	yaml.is_valid(text)
}

text_of(ns, name, key) := cm.data[key] if {
	some cm in k8s.items_in(configmaps, ns)
	cm.metadata.name == name
}

# --- Judging the configuration ----------------------------------------------------------

judge(_, _, _, _, cfg) := {"status": "limitation", "value": "unknown", "reason": sprintf("pipelines reference undeclared components: %v", [dangling(cfg)])} if {
	count(dangling(cfg)) > 0
}

# The collector refuses to start without a pipeline that has a receiver and an exporter.
judge(d, path, name, key, cfg) := {
	"status": "problem", "value": "no pipeline",
	"reason": "service.pipelines has no pipeline with a receiver and an exporter",
	"evidence": evidence(d, path, name, key, cfg),
} if {
	count(dangling(cfg)) == 0
	count(usable_pipelines(cfg)) == 0
}

judge(d, path, name, key, cfg) := {"status": status_of[m], "value": m, "evidence": evidence(d, path, name, key, cfg)} if {
	count(dangling(cfg)) == 0
	count(usable_pipelines(cfg)) > 0
	m := mode(cfg)
}

status_of := {"span metrics": "ok", "Sentry envelopes": "ok", "custom": "recorded"}

# service.pipelines; empty when it is absent, null, or not an object.
pipelines(cfg) := cfg.service.pipelines if {
	is_object(cfg.service.pipelines)
} else := {}

# The pipelines with at least one receiver and one exporter.
usable_pipelines(cfg) := {p: pipe |
	some p, pipe in pipelines(cfg)
	count(k8s.field(pipe, "receivers", [])) > 0
	count(k8s.field(pipe, "exporters", [])) > 0
}

# The components that usable pipelines reference as receivers or as exporters.
used(cfg, kind) := {ref |
	some pipe in usable_pipelines(cfg)
	some ref in pipe[kind]
}

# A pipeline's receivers and exporters may be connectors; its processors may not. A
# section written as a bare key, such as "connectors:", is null and declares nothing.
declared(cfg, "receivers") := section(cfg, "receivers") | section(cfg, "connectors")

declared(cfg, "exporters") := section(cfg, "exporters") | section(cfg, "connectors")

declared(cfg, "processors") := section(cfg, "processors")

section(cfg, name) := object.keys(k8s.field(cfg, name, {}))

# A reference is printed with %v, so a number in YAML reads as written.
dangling(cfg) := {sprintf("%s.%s: %v", [p, kind, ref]) |
	some p, pipe in pipelines(cfg)
	some kind in ["receivers", "processors", "exporters"]
	some ref in k8s.field(pipe, kind, [])
	not ref in declared(cfg, kind)
}

# The installation mode, by the marker component that mode generates
# (templates/metrics_collector_config.yaml of the collector's chart), checked in this
# order:
#
#   1. "Sentry envelopes": receivers has the key sentryreceiver, and a usable pipeline
#      lists sentryreceiver in its receivers (SENTRY_ENVELOPES_PROCESSING mode).
#   2. "span metrics": connectors has the key spanmetrics, a usable pipeline lists it in
#      its exporters, and a usable pipeline lists it in its receivers
#      (SPAN_METRICS_PROCESSOR mode).
#   3. "custom": neither marker is wired; a CONFIG_MAP replaces the whole file.
#
# The chart never writes both markers, so a configuration with both wired is a custom
# one, and the first step reports it as Sentry envelopes. The keys are matched exactly:
# a named instance such as spanmetrics/extra is not a marker.
mode(cfg) := "Sentry envelopes" if {
	"sentryreceiver" in section(cfg, "receivers")
	"sentryreceiver" in used(cfg, "receivers")
} else := "span metrics" if {
	"spanmetrics" in section(cfg, "connectors")
	"spanmetrics" in used(cfg, "exporters")
	"spanmetrics" in used(cfg, "receivers")
} else := "custom"

pipeline_text(pipe) := concat(" -> ", [refs_text(pipe, "receivers"), refs_text(pipe, "processors"), refs_text(pipe, "exporters")])

refs_text(pipe, kind) := concat(",", [sprintf("%v", [ref]) | some ref in k8s.field(pipe, kind, [])])

evidence(d, path, name, key, cfg) := array.concat(
	[
		k8s.evidence(deployments, d, "spec.template.spec.containers[].command, args: --config", path),
		{"resource": configmaps, "namespace": d.metadata.namespace, "name": name, "field": sprintf("data[%q]", [key]), "value": "parsed"},
	],
	[{"resource": configmaps, "namespace": d.metadata.namespace, "name": name, "field": sprintf("service.pipelines.%s", [p]), "value": pipeline_text(pipe)} |
		some p, pipe in pipelines(cfg)
	],
)
