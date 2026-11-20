#!/usr/bin/env bash
# commandem prepare-commit-msg: ticket stamp.
#
# Stamps `Ticket: <repo-slug>#<issue>` onto feat/fix/perf commit messages,
# sourced from the project's ACTIVE promoted roadmap Mission -- the first
# status="now" [[mission]] carrying a promoted issue number (`issue = <n>`,
# written by `commandem roadmap --promote`) in commandem.toml / polaris.toml
# -- falling back to `git config commandem.ticket` (used verbatim). The
# roadmap-binding pre-push gate accepts this trailer, so an auto-stamped
# commit satisfies the gate without hand-editing messages.
#
# Never stamps merge / squash / amend messages; never duplicates an existing
# Ticket: trailer; a repo with no manifest and no config stamps nothing.
# Distributed by `commandem health --apply` (ticket_stamp_hook check).
# Dependency-free on purpose: git + grep/awk only, never shells commandem.

msgfile="${1:-}"
source="${2:-}"

[ -n "$msgfile" ] && [ -f "$msgfile" ] || exit 0
case "$source" in
    merge|squash|commit) exit 0 ;; # merge/squash/amend: never stamp
esac

# Only conventional feat/fix/perf subjects carry a ticket.
subject="$(head -1 "$msgfile" 2>/dev/null || true)"
printf '%s' "$subject" | grep -qE '^(feat|fix|perf)([(!]|:)' || exit 0

# Never duplicate an existing trailer.
grep -qE '^Ticket:' "$msgfile" && exit 0

# Manifest -> the first now-status Mission with a promoted issue number.
issue=""
for m in commandem.toml polaris.toml; do
    [ -f "$m" ] || continue
    issue="$(awk '
        /^\[\[(mission|phase)\]\][[:space:]]*$/ {
            if (st == "now" && iss > 0 && !found) { print iss; found = 1 }
            st = ""; iss = 0; next
        }
        /^[[:space:]]*status[[:space:]]*=/ {
            if (match($0, /"[a-z-]+"/)) st = substr($0, RSTART + 1, RLENGTH - 2)
        }
        /^[[:space:]]*issue[[:space:]]*=[[:space:]]*[0-9]+/ {
            if (match($0, /[0-9]+/)) iss = substr($0, RSTART, RLENGTH) + 0
        }
        END { if (st == "now" && iss > 0 && !found) print iss }
    ' "$m")"
    break
done

if [ -f .commandem/roadmap/roadmap.toml ]; then
    issue="$(awk '
        function emit() {
            if (st == "now" && iss > 0 && ord != "" && (best == "" || ord + 0 < best + 0)) {
                best = ord; selected = iss
            }
        }
        FNR == 1 { emit(); st = ""; iss = 0; ord = ""; inrow = 1 }
        /^[[:space:]]*\[/ { inrow = 0 }
        inrow && /^order[[:space:]]*=/ { sub(/^[^=]*=[[:space:]]*/, ""); ord = $0 }
        inrow && /^status[[:space:]]*=/ && /"now"/ { st = "now" }
        inrow && /^issue[[:space:]]*=/ { sub(/^[^=]*=[[:space:]]*/, ""); iss = $0 + 0 }
        END { emit(); if (selected > 0) print selected }
    ' .commandem/roadmap/missions/*.toml 2>/dev/null || true)"
fi

ticket=""
if [ -n "$issue" ]; then
    origin="$(git config --get remote.origin.url 2>/dev/null || true)"
    slug=""
    if [ -n "$origin" ]; then
        slug="$(printf '%s' "${origin%.git}" | awk -F'[/:]' 'NF >= 2 { print $(NF-1) "/" $NF }')"
    fi
    ticket="${slug}#${issue}"
else
    # No active promoted Mission: the per-repo override, used verbatim.
    ticket="$(git config --get commandem.ticket 2>/dev/null || true)"
fi
[ -z "$ticket" ] && exit 0

printf '\nTicket: %s\n' "$ticket" >> "$msgfile"
exit 0
