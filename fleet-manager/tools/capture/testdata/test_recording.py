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
        encoded = base64.b64encode(directive.encode()).decode()
        old = json.dumps({"env": [{"name": "DB_PASSWORD", "value": MARKER}]})
        cases = {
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
                                                           "binaryData": {"file": encoded}}]},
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
                    binary = json.loads(projected)["items"][0]["binaryData"]["file"]
                    self.assertFalse(MARKER.encode() in base64.b64decode(binary), "binaryData kept a literal")
                self.assertEqual(run("check", dest).returncode, 0, "guard rejected projected data")
                captured = run("response", "--file", name + ".json", body=raw)
                self.assertEqual(hashlib.sha256(captured.stdout).digest(), hashlib.sha256(projected).digest(),
                                 "capture differs from unpack")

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
