#!/usr/bin/env bash
# Stop the Fabric network and remove generated identities.
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export PATH="$HERE/fabric-samples/bin:$PATH"
cd "$HERE/fabric-samples/test-network"
./network.sh down || true
rm -rf "$HERE/identities"
echo "==> Network down, identities removed."
