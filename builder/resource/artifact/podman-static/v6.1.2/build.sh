#!/usr/bin/env bash
# Builds podman-static inside the build VM.
#
# Usage: build.sh <repo-dir> <platform>
#   repo-dir: podman-static checkout as seen from the guest
#   platform: buildx platform, e.g. linux/amd64
#
# The result lands in <repo-dir>/build/asset/podman-linux-<arch>.
set -euo pipefail

repo_dir="${1:-${REPO_DIR:-}}"
platform="${2:-${PLATFORM:-}}"
if [ -z "$repo_dir" ] || [ -z "$platform" ]; then
  echo "usage: build.sh <repo-dir> <platform>" >&2
  exit 2
fi

# Lima's docker template does not ship make. Installing it from a boot-time
# provision step races the template's own apt run for the dpkg lock, so it is
# installed here once the VM is idle. DPkg::Lock::Timeout waits out any
# straggler. Only this install uses sudo; the build itself runs rootless.
if ! command -v make >/dev/null 2>&1; then
  sudo apt-get -o DPkg::Lock::Timeout=300 update
  sudo DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=300 install -y make
fi

cd "$repo_dir"
make create-builder
make singlearch-tar PLATFORM="$platform"
