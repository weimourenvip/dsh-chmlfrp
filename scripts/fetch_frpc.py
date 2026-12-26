#!/usr/bin/env python3
"""Fetch ChmlFrp's official frpc binary for a target platform into core/internal/embedded/bin/.

Usage:
  python scripts/fetch_frpc.py --os linux --arch amd64
  python scripts/fetch_frpc.py --os windows --arch amd64 --version-tag 0.51.2_251023

Uses only Python standard library. The binary is gitignored and never committed.
"""
import argparse
import io
import os
import sys
import tarfile
import zipfile
import urllib.request

DEFAULT_VERSION = "0.51.2_251023"
SUPPORTED = {
    "linux": ["amd64", "386", "arm", "arm64", "mips", "mipsle", "mips64", "mips64le", "riscv64"],
    "windows": ["amd64", "386", "arm64"],
}

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--os", default=sys.platform.startswith("win") and "windows" or "linux",
                    choices=list(SUPPORTED.keys()))
    ap.add_argument("--arch", default="amd64")
    ap.add_argument("--version-tag", default=DEFAULT_VERSION)
    ap.add_argument("--mirror", default="https://cf-v1.uapis.cn/download")
    args = ap.parse_args()
    if args.arch not in SUPPORTED[args.os]:
        sys.exit(f"Unsupported arch {args.arch} for {args.os}; supported: {SUPPORTED[args.os]}")

    ext = "zip" if args.os == "windows" else "tar.gz"
    name = f"ChmlFrp-{args.version_tag}_{args.os}_{args.arch}.{ext}"
    url = f"{args.mirror}/{name}"
    print(f"Downloading {url} ...")
    with urllib.request.urlopen(url, timeout=120) as resp:
        data = resp.read()

    target_name = "frpc.exe" if args.os == "windows" else "frpc"
    out_dir = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))),
                          "core", "internal", "embedded", "bin")
    os.makedirs(out_dir, exist_ok=True)
    out_path = os.path.join(out_dir, target_name)

    payload = None
    if ext == "zip":
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            for n in z.namelist():
                if os.path.basename(n) == "frpc.exe":
                    payload = z.read(n)
                    break
    else:
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as t:
            for m in t.getmembers():
                if os.path.basename(m.name) == "frpc":
                    f = t.extractfile(m)
                    if f:
                        payload = f.read()
                    break
    if not payload:
        sys.exit("Could not find frpc binary inside archive")

    # Clean other platform's file if switching target on a dev machine
    for other in ("frpc", "frpc.exe"):
        p = os.path.join(out_dir, other)
        if os.path.exists(p) and other != target_name and os.path.getsize(p) > 4096:
            os.remove(p)

    with open(out_path, "wb") as f:
        f.write(payload)
    os.chmod(out_path, 0o755)
    print(f"Saved {out_path} ({len(payload)} bytes)")
    # Write placeholder for the OTHER platform too so cross-compile never fails
    other_name = "frpc" if target_name == "frpc.exe" else "frpc.exe"
    other_path = os.path.join(out_dir, other_name)
    if not os.path.exists(other_path) or os.path.getsize(other_path) < 4096:
        with open(other_path, "wb") as f:
            f.write(b"PLACEHOLDER-FRPC-BINARY\n")

if __name__ == "__main__":
    main()
