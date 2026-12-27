#!/bin/bash
# Runs inside the booted bootc system as root. Finishes what
# bootc-destructive-cleanup.service could not do on the Fedora cloud image:
# - its single `rpm -e` of every old package fails once /bin/sh is gone
#   (%preun scriptlets), leaving packages and files behind;
# - it does not know about the cloud image's btrfs subvolumes, so the old
#   `var` (with the podman storage holding the install image) and `home`
#   subvolumes survive.
set -euxo pipefail
mount -o remount,rw /sysroot
rpm -qa --root=/sysroot --dbpath=/usr/lib/sysimage/rpm \
  | xargs -r rpm -e --noscripts --nodeps --root=/sysroot --dbpath=/usr/lib/sysimage/rpm
# Keep only what ostree/bootc own in the physical root.
for e in /sysroot/* /sysroot/.[!.]*; do
  case "${e##*/}" in
    ostree|.bootc-aleph.json) ;;
    *) rm -rf --one-file-system "$e" ;;
  esac
done
dev=$(findmnt -n -o SOURCE --target /sysroot | sed 's/\[.*//')
top=$(mktemp -d)
mount -o subvolid=5 "$dev" "$top"
for sv in var home; do
  [ -d "$top/$sv" ] && btrfs subvolume delete "$top/$sv"
done
btrfs subvolume list "$top"
ls -la "$top" "$top/root"
umount "$top"
rmdir "$top"
# The ostree var bind mount below /sysroot keeps it busy; the next boot mounts it ro again.
mount -o remount,ro /sysroot || true
systemctl reset-failed bootc-destructive-cleanup.service || true
