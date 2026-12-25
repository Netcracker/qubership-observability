import base64
import hashlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "redact-recording.py"
MARKER = "syntheticMarker"


def run(*args, body=None):
    return subprocess.run([sys.executable, SCRIPT, *args], input=body, capture_output=True, timeout=5)


class Recording(unittest.TestCase):
    def test_projection_round_trip(self):
        directive = "HTTP_Passwd " + MARKER
        encoded = base64.b64encode(f"masterauth {MARKER}".encode()).decode()
        encoded_directive = base64.b64encode(directive.encode()).decode()
        old = json.dumps({"env": [{"name": "DB_PASSWORD", "value": MARKER}]})
        cases = {
            "redis": {"kind": "ConfigMap", "data": {"redis.conf": f"requirepass {MARKER}"}},
            "replica": {"kind": "ConfigMap", "data": {"redis.conf": f'  MasterAuth "{MARKER} with spaces"'}},
            "acl": {"kind": "ConfigMap", "data": {"users.acl": f"user default on >{MARKER} ~* +@all"}},
            "acl-quoted": {"kind": "ConfigMap", "data": {"redis.conf": f'user default "on" ">{MARKER}" "+@all"'}},
            "kubeconfig-crlf": {"kind": "ConfigMap", "data": {"config": (
                "users:\r\n- name: admin\r\n  user:\r\n    exec:\r\n      command: kubelogin\r\n"
                f"      args: [get-token, --client-secret, {MARKER}]\r\n")}},
            "kubeconfig-comment": {"kind": "ConfigMap", "data": {"config": (
                "users: # credentials\n- name: admin\n  user:\n    exec:\n      command: kubelogin\n"
                f"      args: [get-token, --client-secret, {MARKER}]\n")}},
            "sentinel": {"kind": "ConfigMap", "data": {"sentinel.conf": f"sentinel auth-pass primary {MARKER}"}},
            "sentinel-pass": {"kind": "ConfigMap", "data": {"sentinel.conf": f"sentinel sentinel-pass {MARKER}"}},
            "kubeconfig": {"kind": "ConfigMap", "data": {
                "config": f"users:\n- name: admin\n  user:\n    client-key-data: {MARKER}\n"}},
            "client-key": {"kind": "ConfigMap", "data": {"client-key-data": MARKER}},
            "uri": {"kind": "ConfigMap", "data": {"url": f"redis://:{MARKER}@cache"}},
            "headers": {"kind": "ConfigMap", "data": {"app.yaml": f"headers:\n  Authorization: Bearer {MARKER}"}},
            "embedded": {"kind": "ConfigMap", "data": {"app.yaml": f"cache: rediss://:{MARKER}@cache"}},
            "free-header": {"args": ["-H", "Authorization: Bearer " + MARKER]},
            "named-header": {"kind": "ConfigMap", "data": {
                "app.yaml": f"headers: [{{name: Authorization, value: Basic {MARKER}}}]"}},
            "nested-args": {"tokens": {"args": [MARKER]}},
            "secret-map": {"secrets": {"alice": MARKER}},
            "basic": {"headers": {"Authorization": "Basic " + MARKER}},
            "keys": {"apiKey": MARKER, "API_KEY": MARKER},
            "args": {"containers": [{"args": ["--password", MARKER]}],
                     "initContainers": [{"command": ["app", "--token", MARKER]}]},
            "config": {"kind": "ConfigMapList", "items": [{"data": {"app.conf": directive},
                                                           "binaryData": {"file": encoded,
                                                                          "legacy": encoded_directive}}]},
            "secret": {"kind": "SecretList", "items": [{"data": {"opaque": MARKER}}]},
            "api__v1__namespaces__demo__secrets": {"items": [{"data": {"opaque": MARKER}}]},
            "annotation": {"kind": "Pod", "metadata": {"annotations": {
                "kubectl.kubernetes.io/last-applied-configuration": old}}},
            "maps": {"kind": "ConfigMap", "data": {"app.yaml": f"passwords:\n  alice: {MARKER}\n"}},
            "nested": {"tokens": {"alice": MARKER}},
        }
        for name, obj in cases.items():
            with self.subTest(name=name), tempfile.TemporaryDirectory() as tmp:
                raw = json.dumps(obj).encode()
                path = Path(tmp) / "capture.tar"
                member = tarfile.TarInfo(f"capture/{name}.json")
                member.size = len(raw)
                with tarfile.open(path, "w") as archive:
                    archive.addfile(member, io.BytesIO(raw))
                self.assertNotEqual(run("check", path).returncode, 0, "guard accepted the original")
                dest = Path(tmp) / "capture"
                self.assertEqual(run("unpack", path, dest).returncode, 0)
                projected = (dest / f"{name}.json").read_bytes()
                self.assertFalse(MARKER.encode() in projected, "unpack kept a literal")
                if name == "config":
                    for key, binary in json.loads(projected)["items"][0]["binaryData"].items():
                        self.assertNotIn(MARKER.encode(), base64.b64decode(binary), key)
                self.assertEqual(run("check", dest).returncode, 0, "guard rejected projected data")
                captured = run("response", "--file", name + ".json", body=raw)
                self.assertEqual(hashlib.sha256(captured.stdout).digest(), hashlib.sha256(projected).digest(),
                                 "capture differs from unpack")

    def test_user_directives_outside_redis_acl(self):
        nginx = {"kind": "ConfigMap", "data": {"nginx.conf": "user nginx;\nworker_processes 1;\n"}}
        self.assertEqual(json.loads(run("response", body=json.dumps(nginx).encode()).stdout), nginx)
        fluentd = {"kind": "ConfigMap", "data": {"fluent.conf": f"<match **>\n  @type forward\n  user fluentd\n"
                                                                f"  password {MARKER}\n</match>\n"}}
        projected = json.loads(run("response", body=json.dumps(fluentd).encode()).stdout)["data"]["fluent.conf"]
        self.assertIn("user fluentd", projected)
        self.assertNotIn(MARKER, projected)
        kept = {"kind": "ConfigMap", "data": {
            "app.yaml": "allowedUsers: [alice]\nport: 8181\n",
            "nginx.conf": "user nginx; # worker account\nworker_processes 1;\n",
            "settings.yaml": "users:\n  enabled: true\nport: 8181\n",
            "fluent-bit.conf": "[OUTPUT]\n    Name pgsql\n    User telemetry\n    Host db\n    Port 5432\n"}}
        self.assertEqual(json.loads(run("response", body=json.dumps(kept).encode()).stdout), kept)

    def test_replay_settings(self):
        obj = {"containers": [{"args": ["collect"]}], "password": {"name": "backend", "key": "password"},
               "kind": "ConfigMap", "data": {"config": "password:\n  name: backend\n  key: password\n"}}
        self.assertEqual(json.loads(run("response", body=json.dumps(obj).encode()).stdout), obj)

    def test_long_scalar(self):
        payload = "abcdef01" * 32768
        obj = {"kind": "ConfigMap", "data": {"file": payload}, "metadata": {"annotations": {"note": payload}}}
        self.assertEqual(json.loads(run("response", body=json.dumps(obj).encode()).stdout), obj)


if __name__ == "__main__":
    unittest.main()
