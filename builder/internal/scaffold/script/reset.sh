#!/bin/bash
# reset.sh <user>
# Runs inside the booted bootc system as a detached root unit. It removes
# per-instance identity and everything Lima/cloud-init created, so every VM
# booted from the disk boots like a first boot, then powers off.
# A detached unit is used because the script deletes <user>, the user that the
# Lima ssh session runs as.
set -uxo pipefail
exec >/dev/kmsg 2>&1 || true
user=$1

# Lima user. Clones get their user from the cidata of whatever host starts
# them, so a leftover user (possibly with another name/uid) must not survive.
loginctl terminate-user "$user" || true
pkill -KILL -u "$user" || true
sleep 1
userdel -r -f "$user" || true
groupdel "$user" 2>/dev/null || true
rm -rf /var/home/"$user".guest /var/home/"$user".linux
rm -f /etc/sudoers.d/90-cloud-init-users

# Files Lima's boot scripts write into /etc. Lima recreates all of them on
# every boot.
systemctl disable lima-guestagent.service || true
rm -f /etc/systemd/system/lima-guestagent.service \
      /etc/systemd/system/multi-user.target.wants/lima-guestagent.service
rm -rf /etc/systemd/system/user@.service.d/lima.conf \
       /etc/systemd/resolved.conf.d/00-lima-enable-mdns.conf \
       /etc/sysctl.d/99-lima.conf \
       /etc/ssh/sshd_config.d/10-acceptenv-colorterm.conf \
       /etc/cloud/cloud.cfg.d/99_lima_ssh_keep_host_keys.cfg
rmdir /etc/systemd/system/user@.service.d /etc/systemd/resolved.conf.d 2>/dev/null || true
cp -a /usr/etc/environment /etc/environment
cp -a /usr/etc/hosts /etc/hosts
rm -f /etc/hostname
rm -f /usr/local/bin/lima-guestagent

# cloud-init state, logs, seed and the network/ssh configs it generated.
# fstab is excluded: bootc wrote the /boot entry there.
cloud-init clean --logs --seed --machine-id -c ssh_config network datasource

# Identity: machine-id was reset by cloud-init clean (\"uninitialized\").
rm -f /etc/ssh/ssh_host_*
rm -rf /var/roothome/.ssh
rm -f /var/lib/systemd/random-seed /var/lib/systemd/credential.secret
rm -rf /var/lib/NetworkManager/*
rm -f /var/lib/dhcpcd/*

# Logs and login records.
journalctl --rotate || true
journalctl --vacuum-time=1s || true
rm -rf /var/log/journal/*
: > /var/log/wtmp; : > /var/log/btmp; : > /var/log/lastlog
rm -f /var/lib/lastlog/lastlog2.db
rm -rf /var/tmp/* /tmp/*

sync
fstrim -av
systemctl poweroff
