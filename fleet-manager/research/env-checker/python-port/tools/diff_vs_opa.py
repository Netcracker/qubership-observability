"""Evaluate the Rego rules (opa eval) and the Python port over every case of
tools/cases.py and compare the results.

    python3 -m tools.diff_vs_opa [substring-filter]

out/diff.json holds every difference in full: the case and check, the path of the
field, and both values. out/results.json holds both versions' results. The console
output is a preview: for each mismatched result, its first four differences with each
value cut to 160 characters, then a line with the case and mismatch counts.
"""

import json
import os
import subprocess
import sys
import tempfile
import time

from fleet.checks import CHECKS
from fleet.lib.kubernetes import Snapshot
from fleet.run import evaluate_check
from tools.cases import REPO, all_cases

OPA = os.environ.get("OPA", "opa")
CHECK_NAMES = sorted(CHECKS)
# "with input as data.cases[name]" inside the comprehension evaluated every rule with an
# empty input under OPA 1.23; binding the snapshot to a variable first does not.
QUERY = (
    "{name: {c: r | some c in %s; r := data.fleet.checks[c].result with input as snap}"
    " | some name, snap in data.cases}"
) % json.dumps(CHECK_NAMES)
UNDEFINED = "<undefined>"
CHUNK = 40


def opa_eval(cases):
    os.makedirs(os.path.dirname(__file__) + "/../out", exist_ok=True)
    with tempfile.NamedTemporaryFile("w", suffix=".json", dir=os.path.dirname(__file__) + "/../out") as f:
        json.dump({"cases": cases}, f)
        f.flush()
        p = subprocess.run(
            [OPA, "eval", "--format", "json", "-d", f"{REPO}/lib", "-d", f"{REPO}/checks", "-d", f.name, QUERY],
            capture_output=True,
            text=True,
        )
    out = json.loads(p.stdout)
    if "errors" in out:
        return None, out["errors"]
    return out["result"][0]["expressions"][0]["value"], None


def opa_results(cases):
    results = {}
    names = sorted(cases)
    for i in range(0, len(names), CHUNK):
        chunk = {n: cases[n] for n in names[i:i + CHUNK]}
        value, errors = opa_eval(chunk)
        if value is not None:
            results.update(value)
            continue
        for n, snap in chunk.items():  # an error aborts the chunk; find which case and check raised it
            results[n] = {}
            for c in CHECK_NAMES:
                one = {"cases": {n: snap}}
                v, errs = opa_eval_one(one, c)
                # The Go evaluator reports an evaluation error as a limitation (Design.md section 4).
                results[n][c] = (
                    v if errs is None else {"status": "limitation", "value": "unknown", "reason": "evaluation error"}
                )
                if errs is not None:
                    print(f"opa: {n} :: {c}: {errs[0]['message'][:120]}", file=sys.stderr)
    for n in results:
        for c in CHECK_NAMES:
            if results[n].get(c, UNDEFINED) == UNDEFINED:  # the evaluator turns an undefined result into a limitation
                results[n][c] = {"status": "limitation", "value": "unknown", "reason": "undefined result"}
    return results


def opa_eval_one(data, check):
    with tempfile.NamedTemporaryFile("w", suffix=".json", dir=os.path.dirname(__file__) + "/../out") as f:
        json.dump(data, f)
        f.flush()
        (name,) = data["cases"]
        q = f"snap := data.cases[{json.dumps(name)}]; r := data.fleet.checks.{check}.result with input as snap"
        p = subprocess.run(
            [OPA, "eval", "--format", "json", "-d", f"{REPO}/lib", "-d", f"{REPO}/checks", "-d", f.name, q],
            capture_output=True,
            text=True,
        )
    out = json.loads(p.stdout)
    if "errors" in out:
        return None, out["errors"]
    res = out.get("result")
    return (res[0]["bindings"]["r"] if res else UNDEFINED), None


def py_results(cases):
    results = {}
    for n, snap in cases.items():
        s = Snapshot(snap)
        results[n] = {}
        for c in CHECK_NAMES:
            try:
                results[n][c] = evaluate_check(CHECKS[c], s)
            except Exception as e:  # noqa: BLE001 - recorded as a difference
                results[n][c] = f"EXCEPTION: {type(e).__name__}: {e}"
    return results


def diff(a, b, path=""):
    if isinstance(a, dict) and isinstance(b, dict):
        for k in sorted(set(a) | set(b)):
            yield from diff(a.get(k, UNDEFINED), b.get(k, UNDEFINED), f"{path}.{k}")
    elif isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
        for i, (x, y) in enumerate(zip(a, b)):
            yield from diff(x, y, f"{path}[{i}]")
    elif a != b or type(a) is not type(b):
        yield path or ".", a, b


def main():
    flt = sys.argv[1] if len(sys.argv) > 1 else ""
    cases = {k: v for k, v in all_cases().items() if flt in k}
    t0 = time.perf_counter()
    rego = opa_results(cases)
    t1 = time.perf_counter()
    py = py_results(cases)
    t2 = time.perf_counter()
    mismatched = 0
    report = {}
    for n in sorted(cases):
        for c in CHECK_NAMES:
            d = list(diff(rego[n][c], py[n][c]))
            if d:
                mismatched += 1
                report[f"{n} :: {c}"] = [{"path": p, "rego": r, "python": q} for p, r, q in d]
    out = os.path.join(os.path.dirname(__file__), "..", "out")
    os.makedirs(out, exist_ok=True)
    with open(os.path.join(out, "diff.json"), "w") as f:
        json.dump(report, f, indent=1, ensure_ascii=False)
    with open(os.path.join(out, "results.json"), "w") as f:
        json.dump({"rego": rego, "python": py}, f, indent=1, sort_keys=True, ensure_ascii=False)
    for k, ds in report.items():
        print(k)
        for d in ds[:4]:
            rego_text = json.dumps(d["rego"], ensure_ascii=False)[:160]
            python_text = json.dumps(d["python"], ensure_ascii=False)[:160]
            print(f"   {d['path']}: rego={rego_text} | python={python_text}")
        if len(ds) > 4:
            print(f"   ... {len(ds) - 4} more")
    print(
        f"cases={len(cases)} results={len(cases) * len(CHECK_NAMES)} mismatched={mismatched} "
        f"opa={t1 - t0:.2f}s python={t2 - t1:.2f}s"
    )


if __name__ == "__main__":
    main()
