#!/bin/sh
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0
#
# Inside the GUI test container (after entrypoint.sh started udisks): drive
# the app on a virtual display. Mount a stock VeraCrypt volume with its
# password from the Mount dialog, unmount it from the volume list, and take
# screenshots on the way. Coordinates match a 1100x900 screen with the window
# at its default size and no banner.
set -e
Xvfb :99 -screen 0 1100x900x24 >/dev/null 2>&1 &
export DISPLAY=:99 GDK_BACKEND=x11 GSK_RENDERER=cairo NO_AT_BRIDGE=1 GTK_A11Y=none
sleep 1
cp /testdata/vc_1-sha512-xts-aes /tmp/stock.hc
log=/root/.local/state/ykVera/ykVera.log
rm -f "$log"

dbus-run-session -- sh -c '
  /app/ykVera >/tmp/app.log 2>&1 &
  sleep 3
  import -window root /out/1-main.png
  /app/ykVera /tmp/stock.hc &                     # opens the Mount dialog
  sleep 2
  xdotool mousemove 720 300 click 1; sleep 0.5    # Use VeraCrypt password
  xdotool mousemove 480 478 click 1; sleep 0.3    # password field
  xdotool type --delay 20 aaaaaaaaaaaa; sleep 0.3
  import -window root /out/2-mount-dialog.png
  xdotool mousemove 750 98 click 1                # Mount
  sleep 6
  import -window root /out/3-mounted.png
  xdotool mousemove 950 266 click 1               # eject on the first row
  sleep 4
  import -window root /out/4-unmounted.png
'

fail=0
grep -q "mounted /tmp/stock.hc at /media/" "$log" || { echo "FAIL: not mounted"; fail=1; }
grep -q "unmounted /tmp/stock.hc" "$log" || { echo "FAIL: not unmounted"; fail=1; }
if losetup -j /tmp/stock.hc | grep -q .; then echo "FAIL: loop device left"; fail=1; fi
echo "--- app log ---"
cat "$log"
[ "$fail" -eq 0 ] && echo "PASS"
exit "$fail"
