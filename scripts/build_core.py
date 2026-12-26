#!/usr/bin/env python3
"""Cross-compile chmlfrp core with embedded frpc for target OS/ARCH.

Example:
  python scripts/build_core.py --os linux --arch amd64
  python scripts/build_core.py --os windows --arch amd64
  python scripts/build_core.py --all-desktop   # linux/windows amd64+arm64 (+386, win arm64)
"""
import argparse
import os
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CORE_DIR = os.path.join(ROOT, "core")
DIST = os.path.join(ROOT, "dist")

def run(cmd, cwd=ROOT, env=None):
    print("+", " ".join(cmd))
    subprocess.check_call(cmd, cwd=cwd, env=env)

def build_one(goos, goarch):
    run([sys.executable, os.path.join(ROOT, "scripts", "fetch_frpc.py"), "--os", goos, "--arch", goarch])
    out_dir = os.path.join(DIST, f"{goos}_{goarch}")
    os.makedirs(out_dir, exist_ok=True)
    name = "chmlfrp.exe" if goos == "windows" else "chmlfrp"
    out = os.path.join(out_dir, name)
    env = dict(os.environ, GOOS=goos, GOARCH=goarch, CGO_ENABLED="0")
    run(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, "./cmd/chmlfrp"], cwd=CORE_DIR, env=env)
    print("Built:", out)

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--os", default="linux")
    ap.add_argument("--arch", default="amd64")
    ap.add_argument("--all-desktop", action="store_true")
    args = ap.parse_args()
    if args.all_desktop:
        for goos, archs in [("linux", ["amd64", "arm64", "386"]), ("windows", ["amd64", "arm64", "386"])]:
            for a in archs:
                build_one(goos, a)
    else:
        build_one(args.os, args.arch)

if __name__ == "__main__":
    main()
