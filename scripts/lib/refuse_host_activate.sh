# Sourced by the scripts/verify-*.sh probes that activate the app (key window,
# real clicks and key events). Owner directive 2026-11-28 ("Never take the
# owner's desktop for UI test runs"): such a probe must not run on the owner's
# desktop. It refuses unless it is inside the VM (COMMANDEM_IN_VM=1, set by
# scripts/vm-run.sh) or the owner explicitly opted in on this run with
# COMMANDEM_ALLOW_HOST_ACTIVATE=1.
#
#   . "$(dirname "$0")/lib/refuse_host_activate.sh"
if [ "${COMMANDEM_IN_VM:-}" != 1 ] && [ "${COMMANDEM_ALLOW_HOST_ACTIVATE:-}" != 1 ]; then
    echo "commandem: $(basename "$0") REFUSED: it activates the app and takes keyboard focus," >&2
    echo "  and it must not run on the owner's desktop (directive 2026-11-28)." >&2
    echo "  Run it in the VM:  ./scripts/vm-run.sh -- ./scripts/$(basename "$0") --skip-build" >&2
    echo "  (or set COMMANDEM_ALLOW_HOST_ACTIVATE=1 for one deliberate host run)." >&2
    exit 64
fi
