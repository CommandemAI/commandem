#!/bin/bash
# Source from a VM gate before acquiring its own per-VM lock.
vm_cleanup_orphans() {
  python3 "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/vm-orphan-cleanup.py"
}
