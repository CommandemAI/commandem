#!/bin/sh
# soak-seed-registry.sh SOAKDIR
# Seeds three fixture projects into the soak's throwaway support directory.
#
# Why (2026-11-17, batch 29): `make soak` points COMMANDEM_SUPPORT_DIR at an
# empty SOAKDIR, and LiveSoak waits up to 30 s for the project stream before
# it adds its own work repo. Until 4eb728b6c the Go CLI ignored that override
# and read the owner's REAL registry, which is where the soak's three target
# projects came from. Once the CLI honored it, the stream returned
# `"projects": []` and every soak stopped with "FAIL(harness): no projects
# loaded after 30s". Seeding a fixture registry keeps the soak hermetic (no
# owner state) and gives it the three projects it rotates across.
set -eu
dir=${1:?usage: soak-seed-registry.sh SOAKDIR}
reg="$dir/projects"
mkdir -p "$reg" "$dir/fixture-repos"
for name in soak-alpha soak-beta soak-gamma; do
  repo="$dir/fixture-repos/$name"
  mkdir -p "$repo"
  printf '# %s\n\nSoak fixture project.\n' "$name" > "$repo/README.md"
  git -C "$repo" init -q
  git -C "$repo" add README.md
  git -C "$repo" -c user.name=soak-fixture -c user.email=soak-fixture@example.invalid \
      -c commit.gpgsign=false commit -q -m "fixture: base"
  printf 'name = "%s"\nworking_dir = "%s"\n' "$name" "$repo" > "$reg/$name.toml"
done
echo "commandem: soak registry seeded with 3 fixture projects in $reg"
