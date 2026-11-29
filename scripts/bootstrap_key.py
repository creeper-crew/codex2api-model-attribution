"""Provision only this extension's dedicated fixed-account API credential."""
import argparse
import json
import os
from pathlib import Path
import urllib.error
import urllib.parse
import urllib.request


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--upstream", default="http://127.0.0.1:3007")
    p.add_argument("--output", required=True, type=Path)
    p.add_argument("--name", default="codex2api-model-attribution")
    args = p.parse_args()
    url = urllib.parse.urlsplit(args.upstream)
    if url.scheme not in ("http", "https") or url.hostname not in ("127.0.0.1", "localhost", "::1") or url.username or url.password or url.query or url.fragment or url.path not in ("", "/"):
        raise SystemExit("Upstream must be a loopback root address.")
    admin = os.environ.get("CODEX_ADMIN_KEY", "")
    if not admin or any(ord(c) < 32 for c in admin):
        raise SystemExit("Set CODEX_ADMIN_KEY to the existing management credential.")
    if args.output.exists():
        raise SystemExit("The environment file already exists; refusing to replace it.")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

    def call(path, body=None, key=None):
        req = urllib.request.Request(args.upstream.rstrip("/") + path, data=json.dumps(body).encode() if body is not None else None, headers={"Authorization": "Bearer " + (key or admin), "Content-Type": "application/json"})
        try:
            with opener.open(req, timeout=20) as r:
                return r.status, json.load(r)
        except urllib.error.HTTPError as e:
            try:
                return e.code, json.load(e)
            except ValueError:
                return e.code, {}

    status, rows = call("/api/admin/keys?view=lite")
    if status != 200:
        raise SystemExit("Management authentication or connection failed.")
    matches = [r for r in rows["keys"] if r["name"] == args.name]
    if len(matches) > 1:
        raise SystemExit("Duplicate extension key names; review them first.")
    if matches:
        row = matches[0]
        if not row.get("enabled") or not row.get("limits", {}).get("external_scheduler"):
            raise SystemExit("Existing extension key is not an enabled external scheduler key.")
        key_id, key = row["id"], row["raw_key"]
    else:
        status, row = call("/api/admin/keys", {"name": args.name, "allowed_group_ids": [], "limits": {"external_scheduler": True, "max_concurrency": 1, "allow_live": False, "image_generation_policy": "block"}})
        if status != 200:
            raise SystemExit("Could not provision the extension execution key.")
        key_id, key = row["id"], row["key"]
    # Empty payload plus missing pin must fail at ingress, before model execution.
    status, rejection = call("/v1/responses", {}, key)
    if status != 400 or rejection.get("error", {}).get("code") != "pinned_account_required":
        raise SystemExit("Upstream does not enforce fixed-account mode; refusing configuration.")
    args.output.parent.mkdir(parents=True, exist_ok=True)
    fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write("CODEX_ADMIN_KEY=" + json.dumps(admin, ensure_ascii=False) + "\n")
        f.write("CODEX_DETECTOR_KEY=" + json.dumps(key, ensure_ascii=False) + "\n")
        f.write("CODEX_DETECTOR_KEY_ID=" + str(key_id) + "\n")
    print(f"Configured dedicated fixed-account key ID {key_id}; wrote {args.output}. No model request was executed.")


if __name__ == "__main__":
    main()
