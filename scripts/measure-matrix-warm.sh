#!/usr/bin/env bash
# Build once, prime the Matrix index, then measure repeated warm global builds.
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
refresh_command = [binary, "sessions", "--graph", "--all", "--json"]
cached_command = [binary, "sessions", "--graph", "--all", "--cached", "--json"]

def build(command=refresh_command):
    start = time.perf_counter()
    result = subprocess.run(command, capture_output=True, text=True, check=True)
    return (time.perf_counter() - start) * 1000, json.loads(result.stdout)

prime = build()  # cold only when the support directory has no Matrix index
cached = [build(cached_command) for _ in range(count)]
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
cached_wall = [elapsed for elapsed, _ in cached]
unchanged = [elapsed for elapsed, graph in samples
             if graph["build_stats"]["transcript_parses"] == 0]
summary = f"prime_wall_ms={prime[0]:.1f} warm_runs={count} no_change_runs={len(unchanged)} "
summary += f"cached_p95_ms={percentile(cached_wall, 95):.1f} "
if unchanged:
    summary += f"no_change_p95_ms={percentile(unchanged, 95):.1f} "
summary += (f"wall_p50_ms={percentile(wall, 50):.1f} "
            f"wall_p95_ms={percentile(wall, 95):.1f} graph_changed_runs={changed}")
print(summary)
fields = ("registry_us", "inventory_us", "features_us", "dedup_us", "graph_us",
          "index_load_us", "index_save_us", "evidence_us", "learning_us", "serialization_us")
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
      f"last_feature_misses={stats['feature_cache_misses']} "
      f"last_index_hits={stats['index_hits']} "
      f"last_index_misses={stats['index_misses']} "
      f"last_index_entries={stats['index_entries']} "
      f"last_index_deletes={stats['index_deletes']} "
      f"last_index_tombstones={stats['index_tombstones']} "
      f"last_index_state={stats['index_state']} "
      f"last_transcript_parses={stats['transcript_parses']}")
for profile in stats["profiles"]:
    print(f"profile={profile['provider']}/{profile['account']} "
          f"roots={profile['roots_scanned']} files={profile['files_scanned']} "
          f"inventory_ms={profile['inventory_us']/1000:.3f} "
          f"features_ms={profile['features_us']/1000:.3f}")
PY
