#!/bin/bash
# Runs inside the scaffold VM as root. Lays the tar on stdin over /.
#
# A dir that exists keeps its mode, so a tree that holds etc/ or root/ does not
# loosen them. A dir entry also follows an existing symlink: lib/ must not
# replace the symlink /lib.
set -euo pipefail
list=$(mktemp)
trap 'rm -f "$list"' EXIT
tar --extract --verbose --quoting-style=literal --directory=/ \
  --no-overwrite-dir --keep-directory-symlink --file=- > "$list"
# A new file takes the SELinux type of its parent dir, which often is not the
# one the policy assigns to its path.
if command -v restorecon >/dev/null; then
  cd /
  restorecon -f "$list"
fi
