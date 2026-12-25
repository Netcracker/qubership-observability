"""VMAgent Secret names and the job-only format retained by the recorder."""

import base64
import gzip
import json
import zlib

KEY = "vmagent.yaml.gz"
MAX_ENCODED = 1 << 20
MAX_CONFIG = 16 << 20


def config_object_name(agent):
    return agent if agent == "vmagent" else "vmagent-" + agent


def projection_secret(name):
    return name == config_object_name("vmagent") or name.startswith("vmagent-")


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate key")
        result[key] = value
    return result


def scrape_job_projection(value):
    """Return canonical job-name JSON for a valid, single-stream projection."""
    if not isinstance(value, str) or len(value) > MAX_ENCODED:
        return None
    try:
        packed = base64.b64decode(value, validate=True)
        if len(packed) < 10 or packed[3] != 0:
            return None
        decoder = zlib.decompressobj(31)
        raw = decoder.decompress(packed, MAX_CONFIG + 1)
        if len(raw) > MAX_CONFIG or not decoder.eof or decoder.unused_data:
            return None
        jobs = json.loads(raw, object_pairs_hook=unique_object)
        if (isinstance(jobs, dict) and set(jobs) == {"scrape_configs"}
                and isinstance(jobs["scrape_configs"], list)
                and all(isinstance(job, dict) and set(job) == {"job_name"}
                        and isinstance(job["job_name"], str) and job["job_name"]
                        for job in jobs["scrape_configs"])):
            canonical = json.dumps(jobs).encode()
            if raw == canonical:
                return canonical
    except (ValueError, zlib.error):
        pass
    return None


def encode_jobs(jobs):
    raw = json.dumps({"scrape_configs": [{"job_name": job["job_name"]} for job in jobs]}).encode()
    if len(raw) > MAX_CONFIG:
        raise ValueError("VMAgent job projection exceeds 16 MiB")
    encoded = base64.b64encode(gzip.compress(raw, mtime=0)).decode()
    if scrape_job_projection(encoded) is None:
        raise ValueError("invalid or oversized VMAgent job projection")
    return encoded
