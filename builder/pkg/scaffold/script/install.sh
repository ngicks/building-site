#!/bin/sh
# install.sh <image> [bootc install args...]
# Runs inside the scaffold VM as root. Installs <image> over the running root.
# The old OS stays on disk until cleanup-oldroot.sh removes it.
set -eux
image=$1
shift
podman run --rm --privileged --pid=host \
  -v /dev:/dev -v /var/lib/containers:/var/lib/containers -v /:/target \
  --security-opt label=type:unconfined_t \
  "$image" \
  bootc install to-existing-root --acknowledge-destructive --cleanup "$@"
