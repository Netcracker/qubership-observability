import base64
import gzip
import hashlib
import json
from pathlib import Path
import random
import subprocess
import sys
import tarfile
import tempfile
import unittest


SANITIZER = Path(__file__).resolve().parents[1] / "sanitize-vmagent.py"


sys.path.insert(0, str(SANITIZER.parent))
from vmagent import encode_jobs, scrape_job_projection  # noqa: E402


class VMAgentProjection(unittest.TestCase):
    def run_sanitizer(self, config):
        secret = {"data": {
            "vmagent.yaml.gz": base64.b64encode(gzip.compress(config.encode())).decode(),
            "another-key": "dW51c2Vk",
        }}
        return subprocess.run(
            [sys.executable, SANITIZER], input=json.dumps(secret), capture_output=True, text=True, check=False,
        )

    def test_retains_only_job_names(self):
        result = self.run_sanitizer("""
global:
  external_labels:
    private: lab-private-value
scrape_configs:
  - job_name: serviceScrape/fm-test/sample/0
    basic_auth:
      password: lab-private-value
    static_configs:
      - targets: [example.invalid]
  - job_name: podScrape/fm-test/sample/0
    bearer_token: lab-private-value
""")
        self.assertEqual(result.returncode, 0, result.stderr)
        decoded = json.loads(gzip.decompress(base64.b64decode(result.stdout)))
        self.assertEqual(decoded, {"scrape_configs": [
            {"job_name": "serviceScrape/fm-test/sample/0"},
            {"job_name": "podScrape/fm-test/sample/0"},
        ]})

    def test_large_projections(self):
        for count, width in [(10000, 50), (8000, 60)]:
            jobs = [{"job_name": f"serviceScrape/{'a'*width}/{'b'*width}{i}/0"} for i in range(count)]
            config = json.dumps({"scrape_configs": jobs})
            result = self.run_sanitizer(config)
            self.assertEqual(result.returncode, 0)
            for name in ("vmagent", "vmagent-k8s"):
                with self.subTest(count=count, name=name), tempfile.TemporaryDirectory() as tmp:
                    manifest = {"kind": "Secret", "metadata": {"name": name},
                                "data": {"vmagent.yaml.gz": result.stdout.strip()}}
                    path = Path(tmp) / "secret.json"
                    path.write_text(json.dumps(manifest))
                    guard = SANITIZER.with_name("redact-recording.py")
                    archive = Path(tmp) / "capture.tar"
                    with tarfile.open(archive, "w") as tar:
                        tar.add(path, "capture/secret.json")
                    subprocess.run([sys.executable, guard, "check", archive], check=True)
                    dest = Path(tmp) / "capture"
                    subprocess.run([sys.executable, guard, "unpack", archive, dest], check=True)
                    projected = json.loads((dest / "secret.json").read_text())["data"]["vmagent.yaml.gz"]
                    actual = scrape_job_projection(projected)
                    self.assertIsNotNone(actual, "unpack removed the projection")
                    self.assertEqual(hashlib.sha256(actual).digest(), hashlib.sha256(config.encode()).digest())

    def test_projection_limits(self):
        overhead = len(json.dumps({"scrape_configs": [{"job_name": ""}]}))
        name = "a" * ((16 << 20) - overhead)
        self.assertIsNotNone(scrape_job_projection(encode_jobs([{"job_name": name}])))
        with self.assertRaises(ValueError):
            encode_jobs([{"job_name": name + "a"}])

        noisy = base64.b64encode(random.Random(0).randbytes(790000)).decode()
        near_limit = encode_jobs([{"job_name": noisy[:1035000]}])
        self.assertLessEqual(len(near_limit), 1 << 20)
        with self.assertRaises(ValueError):
            encode_jobs([{"job_name": noisy}])

    def test_oversized_projection(self):
        result = self.run_sanitizer("scrape_configs: [{job_name: " + "a" * (16 << 20) + "}]")
        self.assertNotEqual(result.returncode, 0)

    def test_invalid_yaml_does_not_log_the_original_configuration(self):
        result = self.run_sanitizer("scrape_configs: [lab-private-value: [")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, "")
        self.assertNotIn("lab-private-value", result.stderr)


if __name__ == "__main__":
    unittest.main()
