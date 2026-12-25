"""Write only the scrape job names from one VMAgent configuration Secret."""

import base64
import gzip
import io
import json
import sys

from vmagent import KEY, MAX_CONFIG, encode_jobs, config_object_name, unique_object


def sanitize(secret):
    import yaml

    compressed = base64.b64decode(secret["data"][KEY], validate=True)
    with gzip.GzipFile(fileobj=io.BytesIO(compressed)) as stream:
        raw = stream.read(MAX_CONFIG + 1)
    if len(raw) > MAX_CONFIG:
        raise ValueError("VMAgent configuration exceeds 16 MiB")
    return encode_jobs(yaml.safe_load(raw)["scrape_configs"])


if __name__ == "__main__":
    try:
        if sys.argv[1:2] == ["--secret-name"]:
            print(config_object_name(sys.argv[2]))
        else:
            sys.stdout.write(sanitize(json.load(sys.stdin, object_pairs_hook=unique_object)))
    except Exception:
        # Parser diagnostics can include the original configuration.
        sys.exit("Could not extract VMAgent job names. "
                 "Check the Secret key, configuration size, and PyYAML installation.")
