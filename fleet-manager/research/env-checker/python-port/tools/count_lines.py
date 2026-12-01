"""Non-blank, non-comment lines: Rego without # lines; Python without # lines and docstrings."""

import ast
import os
import sys


def rego(path):
    with open(path) as f:
        return sum(1 for line in f if line.strip() and not line.strip().startswith("#"))


def python(path):
    with open(path) as f:
        src = f.read()
    doc = set()
    for node in ast.walk(ast.parse(src)):
        body = getattr(node, "body", None)
        if (
            isinstance(body, list)
            and body
            and isinstance(body[0], ast.Expr)
            and isinstance(body[0].value, ast.Constant)
            and isinstance(body[0].value.value, str)
        ):
            doc.update(range(body[0].lineno, body[0].end_lineno + 1))
    return sum(
        1
        for i, line in enumerate(src.splitlines(), 1)
        if line.strip() and not line.strip().startswith("#") and i not in doc
    )


def main():
    for path in sys.argv[1:]:
        n = rego(path) if path.endswith(".rego") else python(path)
        print(f"{n:5d}  {os.path.relpath(path)}")


if __name__ == "__main__":
    main()
