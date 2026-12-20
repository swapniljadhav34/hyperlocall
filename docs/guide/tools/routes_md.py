"""Writes docs/guide/api-routes.md from contracts/openapi.yaml (every route the server has).

Run from the repository root after `cd server && go run ./cmd/contracts`:
    python docs/guide/tools/routes_md.py
No packages needed (plain Python 3).
"""
import io
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
SRC = os.path.join(ROOT, "contracts", "openapi.yaml")
OUT = os.path.join(ROOT, "docs", "guide", "api-routes.md")

AUDIENCE = [
    ("Customer", "Customer app (signed-in customer)"),
    ("Partner", "Partner app (shop owners, managers, staff)"),
    ("Pilot", "Pilot app (riders and drivers)"),
    ("Admin", "Admin console and Studio (HyperLocall team)"),
    ("Public", "Public (no sign-in needed)"),
    ("Webhooks", "Webhooks (called by Telegram, Zoho, WhatsApp, banks)"),
    ("Internal", "Internal (private network only)"),
    ("Ops", "Health and metrics"),
]


def main():
    text = io.open(SRC, encoding="utf-8").read().split("\ncomponents:")[0]
    rows = []
    path = method = op = tag = None
    for line in text.splitlines():
        m = re.match(r'^  "(/[^"]*)":', line)
        if m:
            path = m.group(1)
            continue
        m = re.match(r"^    (get|post|put|patch|delete):", line)
        if m:
            method, op, tag = m.group(1).upper(), "", ""
            continue
        m = re.match(r'^      operationId: "([^"]+)"', line)
        if m:
            op = m.group(1)
            continue
        m = re.match(r'^        - "([^"]+)"', line)
        if m and method and not tag:
            tag = m.group(1)
            continue
        m = re.match(r'^      summary: "(.*)"$', line)
        if m and path and method:
            summary = m.group(1).replace('\\"', '"').replace("|", "\\|")
            pkg, _, fn = op.partition(".")
            rows.append((tag or "Public", pkg, method, path, fn, summary))
    out = [
        "# Every server route",
        "",
        "Generated from `contracts/openapi.yaml` by `python docs/guide/tools/routes_md.py`. Do not edit by",
        "hand: change the Go code, run `cd server && go run ./cmd/contracts`, then this script.",
        "",
        "Each row: the method and address, the Go package (folder `server/internal/<package>/`) and handler",
        "function, and what it does. Money is always in paise (100 paise = ₹1).",
        "",
        f"Total: {len(rows)} routes.",
        "",
    ]
    for key, title in AUDIENCE:
        part = [r for r in rows if r[0] == key]
        if not part:
            continue
        out += [f"## {title} ({len(part)})", "", "| Route | Package · handler | What it does |", "|---|---|---|"]
        for _, pkg, method, path, fn, summary in sorted(part, key=lambda r: (r[1], r[3], r[2])):
            words = re.sub(r"^(GET|POST|PUT|PATCH|DELETE) \S+\s*", "", summary).strip(" :")
            out.append(f"| `{method} {path}` | {pkg} · `{fn}` | {words[:220]} |")
        out.append("")
    io.open(OUT, "w", encoding="utf-8", newline="\n").write("\n".join(out))
    print(f"wrote {OUT} ({len(rows)} routes)")


if __name__ == "__main__":
    sys.exit(main())
