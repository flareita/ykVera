#!/bin/bash
# Copyright 2026 flare
# SPDX-License-Identifier: Apache-2.0

# Create the stable code-signing identity for ykVera. Run it once.
#
# Ad-hoc signatures change on every build, so macOS forgets Input Monitoring and
# Network Volumes after each rebuild. A self-signed certificate keeps the
# designated requirement stable:
#
#   bash scripts/make-signing-cert.sh
#
# The keychain password is chosen in a macOS dialog and is not written to disk:
# keep it in a password manager. The script does nothing when the signing
# keychain already exists, because a new certificate would change the designated
# requirement and macOS would ask for the permissions again.

set -euo pipefail

NAME="ykVera Self Signed"
KEYCHAIN="$HOME/Library/Keychains/ykvera-signing.keychain-db"
LOGIN_KEYCHAIN="$HOME/Library/Keychains/login.keychain-db"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

if [ -f "$KEYCHAIN" ]; then
    echo "$KEYCHAIN already exists, so the current identity is kept."
    echo "To create a new identity (macOS will ask for the permissions again),"
    echo "delete that file first."
    exit 0
fi

export P12_PASS
P12_PASS="$(openssl rand -hex 24)"

openssl req -x509 -newkey rsa:2048 -sha256 -days 3650 -nodes \
    -keyout "$WORK/key.pem" -out "$WORK/cert.pem" \
    -subj "/CN=$NAME" \
    -addext "basicConstraints=critical,CA:false" \
    -addext "keyUsage=critical,digitalSignature" \
    -addext "extendedKeyUsage=codeSigning"

# OpenSSL 4 defaults to a modern PKCS#12 MAC that macOS security import
# rejects as "MAC verification failed"; force SHA-1 + 3DES, which it accepts.
openssl pkcs12 -export -legacy -macalg sha1 \
    -keypbe PBE-SHA1-3DES -certpbe PBE-SHA1-3DES \
    -inkey "$WORK/key.pem" -in "$WORK/cert.pem" \
    -out "$WORK/key.p12" -name "$NAME" -passout env:P12_PASS

echo "A dialog will ask for the password of the new signing keychain."
echo "Save it in a password manager: it is not stored anywhere else."
security create-keychain -P "$KEYCHAIN"
security set-keychain-settings -lut 21600 "$KEYCHAIN"

if ! security import "$WORK/key.p12" -k "$KEYCHAIN" -P "$P12_PASS"; then
    echo "PKCS#12 import failed; importing the PEM key and certificate separately."
    security import "$WORK/cert.pem" -k "$KEYCHAIN" -f openssl
    security import "$WORK/key.pem" -k "$KEYCHAIN" -f openssl
fi

# Let codesign find the signing keychain, keeping the keychains already listed.
set --
while IFS= read -r line; do
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line#\"}"
    line="${line%\"}"
    if [ -n "$line" ]; then
        set -- "$@" "$line"
    fi
done < <(security list-keychains -d user)
listed=0
for keychain in "$@"; do
    if [ "$keychain" = "$KEYCHAIN" ]; then
        listed=1
    fi
done
if [ "$listed" -eq 0 ]; then
    security list-keychains -d user -s "$KEYCHAIN" "$@"
fi

# Trust the certificate for code signing only. This may show an authorization prompt.
security add-trusted-cert -r trustAsRoot -p codeSign -k "$LOGIN_KEYCHAIN" "$WORK/cert.pem" 2>/dev/null ||
    security add-trusted-cert -r trustRoot -p codeSign -k "$LOGIN_KEYCHAIN" "$WORK/cert.pem" || true

identities="$(security find-identity -v -p codesigning "$KEYCHAIN" || true)"
case "$identities" in
    *"$NAME"*)
        echo "Signing identity ready: $NAME"
        echo "The first build asks whether codesign may use the key: choose Always Allow."
        echo "Then run: python3 scripts/build-app.py"
        ;;
    *)
        echo "The identity is not trusted yet."
        echo "Open Keychain Access -> login -> $NAME -> Trust -> Code Signing -> Always Trust."
        echo "Then run: python3 scripts/build-app.py"
        exit 1
        ;;
esac
