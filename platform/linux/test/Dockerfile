# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0
#
# udisks2 without systemd, for the linuxmount integration tests. Run it with
# platform/linux/test/run.py: the container needs --privileged and the host's
# kernel modules (dm_crypt).
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
        udisks2 libblockdev-crypto3 libblockdev-fs3 libblockdev-loop3 libblockdev-mdraid3 \
        dbus udev kmod procps cryptsetup-bin \
        e2fsprogs exfatprogs dosfstools \
    && rm -rf /var/lib/apt/lists/*
# What the ykVera install step does: let udisks try TCRYPT (VeraCrypt) on
# devices with unknown content.
RUN touch /etc/udisks2/tcrypt.conf
COPY entrypoint.sh /entrypoint.sh
ENTRYPOINT ["/bin/sh", "/entrypoint.sh"]
