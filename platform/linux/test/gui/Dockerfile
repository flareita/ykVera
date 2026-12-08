# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0
#
# The GUI on a virtual display, with udisks2: for screenshots and a smoke
# test of the app (platform/linux/test/gui/run.py).
FROM ykvera-udisks-test
RUN apt-get update && apt-get install -y --no-install-recommends \
        libgtk-4-1 libadwaita-1-0 libgirepository-1.0-1 adwaita-icon-theme librsvg2-common \
        fonts-cantarell fonts-dejavu-core \
        xvfb xdotool imagemagick dbus-x11 \
    && rm -rf /var/lib/apt/lists/*
