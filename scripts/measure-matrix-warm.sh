#!/usr/bin/env bash
# Build once, prime feature caches, then measure repeated warm global Matrix builds.
# Usage: scripts/measure-matrix-warm.sh [runs=10]
set -euo pipefail

runs="${1:-10}"
if ! [[ "$runs" =~ ^[1-9][0-9]*$ ]]; then
  echo "runs must be a positive integer" >&2
  exit 2
fi

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT
export GOCACHE="${GOCACHE:-$tmp_dir/go-cache}"
go build -o "$tmp_dir/commandem" ./cmd/commandem

python3 - "$tmp_dir/commandem" "$runs" <<'PY'
import json
import subprocess
import sys
import time

binary, count = sys.argv[1], int(sys.argv[2])
command = [binary, "sessions", "--graph", "--all", "--json"]

def build():
    start = time.perf_counter()
    result = subprocess.run(command, capture_output=True, text=True, check=True)
    return (time.perf_counter() - start) * 1000, json.loads(result.stdout)

build()  # warm the provider feature caches before taking samples
samples = [build() for _ in range(count)]
graph_keys = ("nodes", "edges", "evidence_edges", "truncated")
first_graph = {key: samples[0][1].get(key) for key in graph_keys}
changed = sum(
    {key: graph.get(key) for key in graph_keys} != first_graph
    for _, graph in samples[1:]
)

def percentile(values, p):
    ordered = sorted(values)
    return ordered[max(0, (len(ordered) * p + 99) // 100 - 1)]

wall = [elapsed for elapsed, _ in samples]
print(f"warm_runs={count} wall_p50_ms={percentile(wall, 50):.1f} "
      f"wall_p95_ms={percentile(wall, 95):.1f} graph_changed_runs={changed}")
fields = ("registry_us", "inventory_us", "features_us", "dedup_us", "graph_us",
          "evidence_us", "learning_us", "serialization_us")
for field in fields:
    values = [graph["build_stats"][field] / 1000 for _, graph in samples]
    print(f"{field[:-3]}_p50_ms={percentile(values, 50):.3f} "
          f"{field[:-3]}_p95_ms={percentile(values, 95):.3f}")
stats = samples[-1][1]["build_stats"]
print(f"last_roots_scanned={stats['roots_scanned']} "
      f"last_files_scanned={stats['files_scanned']} "
      f"last_unique_sessions={stats['unique_sessions']} "
      f"last_duplicate_discoveries={stats['duplicate_discoveries']} "
      f"last_feature_hits={stats['feature_cache_hits']} "
      f"last_feature_misses={stats['feature_cache_misses']}")
for profile in stats["profiles"]:
    print(f"profile={profile['provider']}/{profile['account']} "
          f"roots={profile['roots_scanned']} files={profile['files_scanned']} "
          f"inventory_ms={profile['inventory_us']/1000:.3f} "
          f"features_ms={profile['features_us']/1000:.3f}")
PY
