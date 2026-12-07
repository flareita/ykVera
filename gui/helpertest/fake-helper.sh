#!/bin/sh
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

# Emits several NDJSON lines, like create/mount do, so HelperRunner's line
# buffering is exercised. Used by scripts/build-app.py as a regression test.

i=0
while [ "$i" -lt 10 ]; do
    printf 'stderr line %d\n' "$i" >&2
    i=$((i + 1))
done

i=0
while [ "$i" -lt 50 ]; do
    printf '{"event":"progress","done":%d,"total":50}\n' "$i"
    i=$((i + 1))
done
printf '%s\n' '{"ok":true}'
