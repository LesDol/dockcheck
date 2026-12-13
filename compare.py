"""Compare latest check reports for each pair of engine and case."""
import json
import sys
from pathlib import Path

root = Path(sys.argv[1] if len(sys.argv) > 1 else "reports")
print("case       engine   verdict  stop_ms  exit   oom    events / error")
for scenario in ("graceful", "delayed", "unready"):
    images = set()
    for engine in ("docker", "podman"):
        files = sorted(root.glob(f"{engine}-{scenario}-*.json"))
        if not files:
            print(f"{scenario:10} {engine:8} missing")
            continue
        r = json.loads(files[-1].read_text())
        o = r["Observed"]
        snap = o["Snapshot"] or {}
        state = snap.get("State", {})
        if snap.get("Image"):
            images.add(snap["Image"].removeprefix("sha256:"))
        events = " ".join(o["Events"] or []) or r["Reason"]
        print(f"{scenario:10} {engine:8} {r['Verdict']:8} {o['StopMS']:7} "
              f"{str(state.get('ExitCode', '-')):6} {str(state.get('OOMKilled', '-')):6} {events}")
    if len(images) > 1:
        print("WARNING: different image IDs")
