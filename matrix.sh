#!/usr/bin/env bash
set -u
rc=0
for engine in docker podman; do
  for scenario in graceful delayed unready; do
    "${DOCKCHECK:-dockcheck}" check --engine "$engine" --case "$scenario" || {
      code=$?
      if ((code > rc)); then rc=$code; fi
    }
  done
done
exit "$rc"
