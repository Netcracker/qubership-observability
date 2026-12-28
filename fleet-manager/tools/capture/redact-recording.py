"""Redact Kubernetes recordings before saving them, or check an existing recording."""

import argparse
import base64
import json
from pathlib import Path
import re
import sys
import tarfile
import xml.etree.ElementTree as ET

import yaml

from vmagent import KEY, projection_secret, scrape_job_projection, unique_object

REDACTED = "__REDACTED__"
ANNOTATIONS = {"kopf.zalando.org/last-handled-configuration"}
MISSING_API = b"404 page not found\n"
FIXTURES = Path(__file__).resolve().parents[2] / "testdata"
CONFIG_FIELDS = json.loads((FIXTURES.parent / "internal/snapshot/embedded-config.json").read_text())
EMBEDDED_CONFIG = {entry["kind"]: entry["paths"] for entry in CONFIG_FIELDS.values()}
LIST_KINDS = {resource.split("/")[-1]: entry["kind"] + "List" for resource, entry in CONFIG_FIELDS.items()}
LIST_KINDS.update(secrets="SecretList", configmaps="ConfigMapList")
SAFE_SETTINGS = {"token_bucket_size", "token_bucket_rate", "scrapesecret"}
# Names of references and noncredential configuration are useful replay evidence.
REFERENCE_SUFFIXES = {"file", "name", "namespace", "ref", "selector"}
SETTING_SUFFIXES = {"enabled", "encryption", "samesite", "secure", "validity", "interval", "update"}
CREDENTIAL = re.compile(r"password|passwd|secret|token|cookie|credential|privatekey|apikey", re.I)
# Replay does not use Redis or Sentinel authentication, Redis ACL passwords, or kubeconfig user records. Discard the
# whole setting that holds one. A Redis ACL `user` line holds a credential when one of its rules, quoted or not, sets
# a password (`>`), removes one (`<`), or names a password hash (`#` and 64 hexadecimal digits); a `user` directive
# of nginx or Fluentd has no such rule. A kubeconfig user list is a key named exactly `users` whose value is a list.
ACL_CREDENTIAL = r"""["']?(?:[><]|#[0-9A-Fa-f]{64}(?![0-9A-Fa-f]))"""
YAML_LIST_START = r"""(?:\[|(?:#[^\r\n]*)?\r?\n(?:[ \t]*(?:#[^\r\n]*)?\r?\n)*[ \t]*-[ \t\r\n])"""
ACCESS_CONFIG = re.compile(
    r"""(?im)^[ \t]*(?:requirepass|masterauth|sentinel[ \t]+(?:auth-pass|sentinel-pass))[ \t]+"""
    r"""|^[ \t]*user[ \t]+\S+(?:[ \t]+\S+)*?[ \t]+""" + ACL_CREDENTIAL
    + r"""|(?:^[ \t]*|[{,][ \t]*)["']?users["']?[ \t]*:[ \t]*""" + YAML_LIST_START
)
REFERENCE_PATTERN = r"\$\{[A-Za-z_][\w.]*\}|\$\([A-Za-z_][\w.]*\)|\{\{[ \t]*[.A-Za-z_][\w.]*[ \t]*\}\}"
REFERENCE_VALUE = re.compile(REFERENCE_PATTERN)
FIELDS = re.compile(
    r'''(?mx)(?P<left>(?<![\w./-])(?P<quote>["']?)(?P<key>[\w.-]+)(?P=quote)[ \t]*[:=][ \t]*)'''
    r"(?P<value>(?i:basic|bearer)[ \t]+[A-Za-z0-9._~+/-]+=*|(?:" + REFERENCE_PATTERN + r")(?![^\s,}\]#])|"
    r'''"(?:\\.|[^"\\])*"|'(?:''|[^'\r\n])*'|[^\s,}\]#][^\s,}\]#]*)'''
)
LINE_FIELD = re.compile(
    r"""(?m)^(?P<left>[ \t]*(?P<quote>["']?)(?P<key>[\w.-]+)(?P=quote)[ \t]*[:=][ \t]*)"""
    r"""(?P<value>"(?:\\.|[^"\\])*"|'(?:''|[^'\r\n])*'|[^\s#][^\r\n]*?)(?=[ \t]+#|[ \t]*\r?$)"""
)
DIRECTIVE = re.compile(
    r"""(?mi)^(?P<left>[ \t]*(?P<key>[\w.-]+)[ \t]+)(?P<value>[^\s#;=:<>{}][^\r\n]*)"""
)
BLOCK = re.compile(r'''(?m)^(?P<indent>[ \t]*)(?P<key>[\w.-]+)(?P<sep>:[ \t]*)[|>][+-]?[ \t]*\r?\n'''
                   r'''(?P<block>(?:(?P=indent)[ \t]+[^\n]*\n?)+)''')
BLOCK_LIST = re.compile(
    r"""(?m)^(?P<indent>[ \t]*)(?P<key>[\w.-]+)(?P<sep>:[ \t]*)\r?\n"""
    r"""(?=(?P=indent)[ \t]+-[ \t])(?P<block>(?:(?P=indent)[ \t]+[^\n]*\n?|[ \t]*\r?\n)+)"""
)
XML = re.compile(r'''(?is)(?P<left><(?P<key>[\w.-]+)(?:\s+[^<>]*?)?>)(?P<value>[^<]+)(?P<right></(?P=key)\s*>)''')
PRIVATE_KEY = re.compile(r"-----BEGIN [^-\n]*PRIVATE KEY-----.*?-----END [^-\n]*PRIVATE KEY-----", re.S)
AUTH_URI = re.compile(r"(?P<start>://)[^/@\s:]*:[^/@\s]+@")
SECRET_FIELD = re.compile(
    r'''(?i)\b(?:data|stringData|password|passwd|cookie|token|credential|private.?key)["']?\s*[:=]''')


def sensitive(key):
    key = key.rsplit("/", 1)[-1]
    if key.lower() in SAFE_SETTINGS:
        return False
    words = re.sub(r"([a-z0-9])([A-Z])", r"\1 \2", key).lower()
    parts = re.findall(r"[a-z0-9]+", words)
    if "".join(parts) in {"requirepass", "masterauth", "clientkeydata", "authorization", "proxyauthorization"}:
        return True
    return bool(parts and CREDENTIAL.search("".join(parts))
                and parts[-1] not in REFERENCE_SUFFIXES | SETTING_SUFFIXES)


def reference_mapping(key, fields):
    if key == "authorization" and "mode" in fields:
        return fields <= {"mode", "webhook"}
    if key.lower().endswith("secret") or key in {"password", "credentials", "token"}:
        return fields <= {"name", "namespace", "key", "secretName", "optional", "items", "defaultMode"}
    return False


def secret_value(value, name, section, key, allowed, authored):
    if value is None or isinstance(value, str) and value in allowed:
        return value
    if authored and section == "stringData" and key in PIPELINE_KEYS and isinstance(value, str):
        if redact_text(value, allowed, directives=True) == value:
            return value
    if section == "data" and key == KEY and projection_secret(name):
        canonical = scrape_job_projection(value)
        if canonical is not None:
            return value
    return REDACTED


def redact_yaml(text, allowed):
    try:
        nodes = list(yaml.compose_all(text, Loader=yaml.SafeLoader))
    except yaml.YAMLError:
        return text
    edits = {}
    seen = set()

    def visit(node, inherited=False):
        if node is None or (id(node), inherited) in seen:
            return
        seen.add((id(node), inherited))
        if isinstance(node, yaml.MappingNode):
            named = any(k.value == "name" and isinstance(v, yaml.ScalarNode) and sensitive(v.value)
                        for k, v in node.value)
            for key, value in node.value:
                if inherited or isinstance(key, yaml.ScalarNode) and (
                    sensitive(key.value) or named and key.value == "value"
                ):
                    if isinstance(value, yaml.ScalarNode) and (
                        value.tag == "tag:yaml.org,2002:null" or value.value in allowed
                        or REFERENCE_VALUE.fullmatch(value.value)
                    ):
                        continue
                    if not isinstance(value, yaml.MappingNode):
                        first, last = value.start_mark.index, value.end_mark.index
                        newlines = "\n" if text[first:last].endswith("\n") else ""
                        edits[first, last] = json.dumps(REDACTED) + newlines
                        continue
                    fields = {k.value for k, _ in value.value if isinstance(k, yaml.ScalarNode)}
                    visit(value, inherited or not reference_mapping(key.value, fields))
                else:
                    visit(value)
        elif isinstance(node, yaml.SequenceNode):
            for value in node.value:
                visit(value)

    for node in nodes:
        visit(node)
    # A parent edit replaces all its descendants, including any alias targets in its span.
    cutoff = len(text)
    for (first, last), replacement in sorted(edits.items(), reverse=True):
        if last <= cutoff:
            text = text[:first] + replacement + text[last:]
            cutoff = first
    return text


def redact_xml(text, allowed):
    try:
        root = ET.fromstring(text)
    except ET.ParseError:
        return text
    changed = False
    for node in root.iter():
        content = "".join(node.itertext()).strip()
        if (sensitive(node.tag.rsplit("}", 1)[-1])
                and content not in allowed and not REFERENCE_VALUE.fullmatch(content)):
            node[:] = []
            node.text = REDACTED
            changed = True
        for key, value in node.attrib.items():
            if (sensitive(key.rsplit("}", 1)[-1])
                    and value not in allowed and not REFERENCE_VALUE.fullmatch(value)):
                node.set(key, REDACTED)
                changed = True
    return ET.tostring(root, encoding="unicode") if changed else text


def redact_text(text, allowed, directives=False, description=False):
    def field(match):
        value = match["value"]
        scalar = value[1:-1] if value.startswith(('"', "'")) else value
        if description and match["key"].lower() == "authorization" and scalar.lower().startswith(("basic ", "bearer ")):
            return match[0]
        if not sensitive(match["key"]) or scalar in allowed or REFERENCE_VALUE.fullmatch(scalar):
            return match[0]
        if scalar in {"", "null", "~"} or value[0] in "{|>" or value[0] == "[" and not value.endswith("]"):
            return match[0]
        return match["left"] + (value[0] + REDACTED + value[0] if value[0] in "\"'" else REDACTED)

    def block(match):
        if not sensitive(match["key"]):
            return match[0]
        return match["indent"] + match["key"] + match["sep"] + REDACTED + "\n"

    def xml(match):
        value = match["value"].strip()
        if not sensitive(match["key"]) or value in allowed or REFERENCE_VALUE.fullmatch(value):
            return match[0]
        return match["left"] + REDACTED + match["right"]

    if directives:
        if ACCESS_CONFIG.search(text):
            return REDACTED
        if text.lstrip().startswith("<"):
            text = redact_xml(text, allowed)
        elif ":" in text:
            text = redact_yaml(text, allowed)
    text = PRIVATE_KEY.sub(REDACTED, text)
    text = AUTH_URI.sub(lambda match: match["start"] + REDACTED + "@", text)
    text = BLOCK_LIST.sub(block, BLOCK.sub(block, text))
    if directives:
        text = LINE_FIELD.sub(field, text)
        text = DIRECTIVE.sub(field, text)
    return XML.sub(xml, FIELDS.sub(field, text))


def literal(value, allowed):
    return value if isinstance(value, str) and (value in allowed or REFERENCE_VALUE.fullmatch(value)) else REDACTED


def presence(text):
    return "present" if isinstance(text, str) and text else ""


def project_config(value, path):
    """Replace inline text at a spec path with presence, preserving list positions and file names."""
    if isinstance(value, list):
        return [project_config(item, path) for item in value]
    if not path:
        if isinstance(value, dict):
            return {key: project_config(item, ()) for key, item in value.items()}
        if isinstance(value, str):
            return presence(value)
    elif isinstance(value, dict) and path[0] in value:
        value[path[0]] = project_config(value[path[0]], path[1:])
    return value


def project_logging(spec):
    """Keep the same configuration presence and script keys as the snapshot projection."""
    bit = spec.get("fluentbit")
    aggregator = bit.get("aggregator") if isinstance(bit, dict) else None
    for section in (spec.get("fluentd"), bit, aggregator):
        if not isinstance(section, dict):
            continue
        for key in ("customInputConf", "customFilterConf", "customOutputConf"):
            if key in section:
                section[key] = presence(section[key])
        if "customLuaScriptConf" in section:
            scripts = section["customLuaScriptConf"]
            section["customLuaScriptConf"] = (
                {key: presence(text) for key, text in scripts.items()} if isinstance(scripts, dict) else {}
            )


def redact(value, allowed, *, in_config=False, authored=False, kind=None, inherited=False, secret_metadata=False,
           schema=False):
    if isinstance(value, list):
        return [redact(item, allowed, in_config=in_config, authored=authored, kind=kind, inherited=inherited,
                       schema=schema)
                for item in value]
    if not isinstance(value, dict):
        if inherited and value is not None and not isinstance(value, bool):
            return literal(value, allowed)
        return redact_text(value, allowed, in_config) if isinstance(value, str) else value

    kind = kind or value.get("kind", "")
    secret = kind in ("Secret", "PartialObjectMetadata") or (
        isinstance(value.get("stringData"), dict) and "metadata" in value)
    config = kind == "ConfigMap"
    out = {}
    for key, child in value.items():
        if inherited:
            out[key] = redact(child, allowed, inherited=True)
        elif key == "items" and kind in LIST_KINDS.values():
            out[key] = redact(child, allowed, kind=kind[:-4], authored=authored)
        elif isinstance(child, dict) and key in {"data", "stringData", "binaryData"} and secret:
            name = value.get("metadata", {}).get("name", "")
            out[key] = {k: secret_value(v, name, key, k, allowed, authored) for k, v in child.items()}
        elif key == "annotations" and isinstance(child, dict):
            out[key] = {
                k: literal(v, allowed) if sensitive(k) else redact(v, allowed)
                for k, v in child.items()
                if "last-applied-configuration" not in k
                and not (secret_metadata and (k in ANNOTATIONS or isinstance(v, str) and
                                              (SECRET_FIELD.search(v) or redact_text(v, allowed) != v)))
            }
        elif key == "managedFields":
            continue
        elif config and key == "binaryData" and isinstance(child, dict):
            out[key] = {k: REDACTED if sensitive(k) else redact_binary_config(v, allowed) for k, v in child.items()}
        elif schema and key == "description" and isinstance(child, str):
            out[key] = redact_text(child, allowed, description=True)
        elif key in ("args", "command") and isinstance(child, list):
            out[key] = [literal(arg, allowed) if i and isinstance(child[i-1], str)
                        and child[i-1].startswith("-") and "=" not in child[i-1] and sensitive(child[i-1])
                        else redact(arg, allowed) for i, arg in enumerate(child)]
        else:
            named_value = key == "value" and set(value) <= {"name", "value", "valueFrom"}
            credential = sensitive(key) or (named_value and sensitive(str(value.get("name", ""))))
            if credential and isinstance(child, (dict, list)):
                # A Secret volume, selector, or CRD schema describes a reference or type.
                credential = not (
                    key in {"imagePullSecrets", "secrets"} and isinstance(child, list)
                    or key == "serviceAccountToken" and isinstance(child, dict)
                    and child.keys() <= {"audience", "expirationSeconds", "path"}
                    or isinstance(child, dict) and reference_mapping(key, child.keys())
                    or schema)
            out[key] = redact(child, allowed, in_config=in_config or (config and key == "data"),
                              authored=authored, inherited=credential, schema=schema or key == "openAPIV3Schema",
                              secret_metadata=secret and key == "metadata")
    if isinstance(kind, str) and kind in EMBEDDED_CONFIG:
        for path in EMBEDDED_CONFIG[kind]:
            project_config(out.get("spec"), path.split("."))
    if kind == "LoggingService" and isinstance(out.get("spec"), dict):
        project_logging(out["spec"])
    return out


def redact_response(obj, allowed, filename="", authored=False):
    resource = Path(filename).stem.split("__")[-1] if filename else ""
    kind = None
    if isinstance(obj, dict) and "items" in obj:
        kind = LIST_KINDS.get(resource)
    return redact(obj, allowed, kind=kind, authored=authored)


def redact_binary_config(value, allowed):
    if value == REDACTED:
        return value
    try:
        text = base64.b64decode(value, validate=True).decode()
    except (ValueError, TypeError):
        return REDACTED
    result = redact_text(text, allowed, directives=True)
    return value if text == result else base64.b64encode(result.encode()).decode()


def json_response(body):
    return json.loads(body, object_pairs_hook=unique_object)


class FixtureLoader(yaml.SafeLoader):
    def construct_mapping(self, node, deep=False):
        keys = set()
        for key_node, _ in node.value:
            key = self.construct_object(key_node)
            if key in keys:
                raise ValueError("duplicate YAML key")
            keys.add(key)
        return super().construct_mapping(node, deep)


def findings(name, body, authored):
    path = Path(name)
    if path.suffix == ".json" and body == MISSING_API:
        return 0
    if path.suffix == ".json":
        documents = [json_response(body)]
    elif path.suffix in {".yaml", ".yml"}:
        documents = yaml.load_all(body, Loader=FixtureLoader)
    else:
        raise ValueError("unexpected recording format")
    allowed = {REDACTED, ""}
    return sum(redact_response(doc, allowed, path.name, authored) != doc for doc in documents)


def archive_files(archive, discard_appledouble=False):
    for member in archive:
        path = Path(member.name)
        if member.isdir():
            continue
        if not member.isfile() or path.is_absolute() or ".." in path.parts:
            raise ValueError("unexpected archive member")
        if discard_appledouble and path.name.startswith("._"):
            continue
        with archive.extractfile(member) as source:
            yield path, source.read()


def check(path, fixtures=False):
    if path.is_dir():
        return sum(check(child, fixtures) for child in sorted(path.iterdir()) if not child.is_symlink())
    if path.name.endswith((".tar", ".tar.gz", ".tgz")):
        with tarfile.open(path) as archive:
            return sum(report(str(member), body) for member, body in archive_files(archive))
    return report(str(path), path.read_bytes(), authored=fixtures and "cases" in path.relative_to(FIXTURES).parts)


def report(name, body, authored=False):
    try:
        count = findings(name, body, authored)
    except (ValueError, yaml.YAMLError):
        print(f"{name}: unsupported or invalid recording", file=sys.stderr)
        return 1
    if count:
        print(f"{name}: credential material or sensitive annotation in {count} document(s)", file=sys.stderr)
    return count


# These hand-written Secret keys carry the synthetic pipeline programs used by logging cases.
PIPELINE_KEYS = {
    "filter-custom.conf", "fluent-bit.conf", "fluent.conf", "input-audit.conf", "input-custom.conf",
    "input-k8s-apiserver-audit.conf", "input-k8s-audit.conf", "input-k8s-container.conf",
    "input-os-audit.conf", "input-os-messages.conf", "output-custom.conf", "parse_key_value.lua",
    "parsers.conf", "stale.lua", "transform",
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="mode", required=True)
    response = sub.add_parser("response")
    response.add_argument("--file", default="")
    sub.add_parser("check-fixtures")
    verify = sub.add_parser("check")
    verify.add_argument("paths", nargs="+", type=Path)
    archive = sub.add_parser("unpack")
    archive.add_argument("source", type=Path)
    archive.add_argument("destination", type=Path)
    args = parser.parse_args()
    allowed = {REDACTED, ""}
    if args.mode == "response":
        obj = json.load(sys.stdin, object_pairs_hook=unique_object)
        if not isinstance(obj, dict):
            return 1
        json.dump(redact_response(obj, allowed, args.file), sys.stdout, indent=2)
        print()
    elif args.mode == "check-fixtures":
        return int(check(FIXTURES, fixtures=True) != 0)
    elif args.mode == "check":
        return int(sum(check(path) for path in args.paths) != 0)
    else:
        args.destination.mkdir(mode=0o700, exist_ok=False)
        with tarfile.open(args.source) as source:
            for path, body in archive_files(source, discard_appledouble=True):
                if path.is_absolute() or ".." in path.parts or path.suffix != ".json":
                    return 1
                if len(path.parts) == 2 and path.parts[0] == args.destination.name:
                    target = args.destination / path.name
                elif path.parts == (args.destination.name + "-mongodb-monitor-auth.json",):
                    target = args.destination.parent / path.name
                else:
                    return 1
                with target.open("x") as dest:
                    if body == MISSING_API:
                        dest.write(MISSING_API.decode())
                    else:
                        obj = redact_response(json_response(body), allowed, path.name)
                        json.dump(obj, dest, indent=2)
                        dest.write("\n")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception:
        # Parser diagnostics may contain the input.
        sys.exit("Could not read or redact the recording.")
