"""Package the standalone service, public reference data, source and notices."""
import argparse
import datetime
import hashlib
import io
import json
from pathlib import Path
import re
import shutil
import subprocess
import zipfile


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--binary", type=Path, required=True)
    p.add_argument("--bank-dir", type=Path, required=True)
    p.add_argument("--go", default="go")
    args = p.parse_args()
    root = Path(__file__).resolve().parent.parent
    version = "0.1.0"
    lock = json.loads((root / "reference.lock.json").read_text(encoding="utf-8"))
    bank = json.loads((args.bank_dir / "unified_bank.json").read_text(encoding="utf-8"))
    detector = (args.bank_dir / "shared_detector.bin").read_bytes()
    if hashlib.sha256(detector).hexdigest() != lock["detector_sha256"] or len(bank["models"]) != lock["model_count"] or bank["built_at"] != lock["built_at"]:
        raise SystemExit("Reference data does not match reference.lock.json")
    stamp = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    stage = root / "dist" / ("package-" + stamp)
    package = stage / "codex2api-model-attribution"
    package.mkdir(parents=True)
    shutil.copy2(args.binary, package / "codex2api-model-attribution")
    for name in ("README.md", "DEPLOYMENT.md", "CHANGELOG.md", "VERIFICATION.md", "LICENSE", "THIRD_PARTY_NOTICES.md", "reference.lock.json", ".env.example"):
        shutil.copy2(root / name, package / name)
    for directory in ("console", "scripts", "deploy", "licenses"):
        shutil.copytree(root / directory, package / directory, ignore=shutil.ignore_patterns("__pycache__", "*.pyc"))
    reference = package / "reference"
    reference.mkdir()
    for name in ("unified_bank.json", "shared_detector.bin", "LICENSE", "PROVENANCE.json", "fixture.json"):
        if (args.bank_dir / name).exists():
            shutil.copy2(args.bank_dir / name, reference / name)
    deps = subprocess.check_output([args.go, "list", "-deps", "-json", "./cmd/codex2api"], cwd=root, text=True, encoding="utf-8")
    decoder, index, seen = json.JSONDecoder(), 0, set()
    while index < len(deps):
        while index < len(deps) and deps[index].isspace():
            index += 1
        if index == len(deps):
            break
        item, index = decoder.raw_decode(deps, index)
        module = item.get("Module") or {}
        if not module.get("Dir") or module.get("Path") in seen:
            continue
        seen.add(module["Path"])
        for path in Path(module["Dir"]).iterdir():
            if path.is_file() and (path.name.upper().startswith("LICENSE") or path.name.upper() in ("COPYING", "NOTICE")):
                name = re.sub(r"[^a-zA-Z0-9._-]", "_", module["Path"]) + "-" + path.name
                shutil.copy2(path, package / "licenses" / name)
    goroot = Path(subprocess.check_output([args.go, "env", "GOROOT"], cwd=root, text=True, encoding="utf-8").strip())
    shutil.copy2(goroot / "LICENSE", package / "licenses/Go-LICENSE")
    tracked = subprocess.check_output(["git", "ls-files", "-z"], cwd=root).decode().split("\0")
    with zipfile.ZipFile(package / "source.zip", "w", zipfile.ZIP_DEFLATED) as src:
        for name in tracked:
            if name:
                src.write(root / name, "codex2api-model-attribution/" + name)
    manifest = {f.relative_to(package).as_posix(): hashlib.sha256(f.read_bytes()).hexdigest() for f in package.rglob("*") if f.is_file()}
    (package / "SHA256SUMS.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    target = root / "dist" / f"codex2api-model-attribution-{version}-linux-amd64.zip"
    with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as out:
        for file in package.rglob("*"):
            if file.is_file():
                out.write(file, file.relative_to(stage).as_posix())
    print(json.dumps({"package": str(target), "sha256": hashlib.sha256(target.read_bytes()).hexdigest(), "models": len(bank["models"])}))


if __name__ == "__main__":
    main()
