#!/bin/bash
# Create a stable local code-signing identity for ykVera.
#
# Ad-hoc signatures change on every build, so macOS forgets Input Monitoring
# and Network Volumes after a rebuild. A self-signed certificate keeps the
# designated requirement stable. Run this once in your normal Terminal:
#
#   bash scripts/make-signing-cert.sh
#
# Then scripts/build-app.py uses "ykVera Self Signed" automatically.

set -euo pipefail

NAME="ykVera Self Signed"
KEYCHAIN="$HOME/Library/Keychains/ykvera-signing.keychain-db"
PASSFILE="$HOME/.ykvera-signing-pass"
LOGIN_KEYCHAIN="$HOME/Library/Keychains/login.keychain-db"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

if [ ! -f "$PASSFILE" ]; then
    openssl rand -hex 24 >"$PASSFILE"
    chmod 600 "$PASSFILE"
fi
PASS="$(cat "$PASSFILE")"

openssl req -x509 -newkey rsa:2048 -sha256 -days 3650 -nodes \
    -keyout "$WORK/key.pem" -out "$WORK/cert.pem" \
    -subj "/CN=$NAME" \
    -addext "basicConstraints=critical,CA:false" \
    -addext "keyUsage=critical,digitalSignature" \
    -addext "extendedKeyUsage=codeSigning"

openssl pkcs12 -export -inkey "$WORK/key.pem" -in "$WORK/cert.pem" \
    -out "$WORK/key.p12" -name "$NAME" -passout "pass:$PASS"

if [ ! -f "$KEYCHAIN" ]; then
    security create-keychain -p "$PASS" "$KEYCHAIN"
    security set-keychain-settings -lut 21600 "$KEYCHAIN"
fi
security unlock-keychain -p "$PASS" "$KEYCHAIN"
security import "$WORK/key.p12" -k "$KEYCHAIN" -P "$PASS" \
    -T /usr/bin/codesign -T /usr/bin/security
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$PASS" "$KEYCHAIN" >/dev/null

# Make sure the signing keychain is searched by codesign.
security list-keychains -d user -s "$KEYCHAIN" "$LOGIN_KEYCHAIN"

# Trust the self-signed certificate for code signing. This may show an
# authorization prompt; choose Always Trust / enter your login password.
security add-trusted-cert -r trustAsRoot -k "$LOGIN_KEYCHAIN" "$WORK/cert.pem" 2>/dev/null || \
    security add-trusted-cert -r trustRoot -k "$LOGIN_KEYCHAIN" "$WORK/cert.pem" || true

echo
security find-identity -v -p codesigning "$KEYCHAIN" || true
echo
if security find-identity -v -p codesigning "$KEYCHAIN" | grep -q "$NAME"; then
    echo "Signing identity ready: $NAME"
    echo "Now rebuild with: python3 scripts/build-app.py"
else
    echo "The certificate exists but is not trusted yet."
    echo "Open Keychain Access -> login -> $NAME -> Trust -> Code Signing -> Always Trust."
    echo "Then run: python3 scripts/build-app.py"
    exit 1
fi
