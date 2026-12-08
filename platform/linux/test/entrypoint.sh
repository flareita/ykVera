#!/bin/sh
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0
#
# Start the system bus, udev and udisks2, then run the test binary given as
# arguments.
set -e
modprobe dm_crypt 2>/dev/null || true
modprobe loop 2>/dev/null || true

mkdir -p /run/dbus
dbus-daemon --system --fork

udevd=/usr/lib/systemd/systemd-udevd
[ -x "$udevd" ] || udevd=/lib/systemd/systemd-udevd
"$udevd" --daemon
udevadm trigger --action=add >/dev/null 2>&1 || true
udevadm settle --timeout=10 || true

/usr/libexec/udisks2/udisksd >/tmp/udisksd.log 2>&1 &
i=0
until dbus-send --system --print-reply --dest=org.freedesktop.UDisks2 \
        /org/freedesktop/UDisks2/Manager org.freedesktop.DBus.Properties.Get \
        string:org.freedesktop.UDisks2.Manager string:Version >/dev/null 2>&1; do
    i=$((i + 1))
    if [ "$i" -gt 100 ]; then
        echo "udisksd did not start:" >&2
        cat /tmp/udisksd.log >&2
        exit 1
    fi
    sleep 0.1
done

status=0
"$@" || status=$?
if [ "$status" -ne 0 ]; then
    echo "--- udisksd log ---" >&2
    tail -50 /tmp/udisksd.log >&2
fi
exit "$status"
