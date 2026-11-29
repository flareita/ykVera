#!/bin/bash
# Migrate the ykVera signing identity so that macOS asks before codesign may
# use the key.
#
# An identity created by an earlier make-signing-cert.sh was imported with
# "-T codesign -T security" and a partition list that lets Apple tools use the
# key without asking. This script exports the identity, deletes it, and imports
# the same certificate and key again without those entries. The certificate
# hash does not change, so the designated requirement and the macOS permissions
# for ykVera stay valid.
#
#   bash scripts/migrate-signing-identity.sh --check   read-only: show the state
#   bash scripts/migrate-signing-identity.sh           migrate (asks questions)
#
# Run it in Terminal on the Mac. Nothing is deleted until the backup is confirmed.

set -euo pipefail

NAME="ykVera Self Signed"
KEYCHAIN="$HOME/Library/Keychains/ykvera-signing.keychain-db"
PASS_FILE="$HOME/.ykvera-signing-pass"
BACKUP="$HOME/ykvera-identity-backup.p12"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP="$ROOT_DIR/dist/ykVera.app"

old_hash=""
app_hash=""
trusted="no"
WORK=""

die() {
    echo "error: $*" >&2
    exit 1
}

warn() {
    echo "warning: $*" >&2
}

# Yes/no question. Returns 0 only for an explicit yes.
confirm() {
    local answer=""
    read -r -p "$1 [y/N] " answer || true
    case "$answer" in
        y | Y | yes | s | S | si | SI) return 0 ;;
        *) return 1 ;;
    esac
}

# SHA-1 hashes (lowercase) of the certificates named $NAME in keychain $1.
cert_hashes() {
    security find-certificate -a -c "$NAME" -Z "$1" 2>/dev/null |
        awk '/SHA-1 hash:/ { print tolower($3) }' || true
}

# Number of certificates of any name in keychain $1.
cert_total() {
    security find-certificate -a -Z "$1" 2>/dev/null | grep -c 'SHA-1 hash:' || true
}

# Leaf certificate hash named by the designated requirement of the built app.
app_requirement_hash() {
    codesign -d -r- "$APP" 2>&1 |
        sed -n 's/.*certificate leaf = H"\([0-9a-fA-F]*\)".*/\1/p' | tr 'A-F' 'a-f' || true
}

# Reads the keychain and the built app. Sets old_hash, app_hash and trusted.
check_state() {
    [ -f "$KEYCHAIN" ] || die "signing keychain not found: $KEYCHAIN"

    local hashes named total identities
    hashes="$(cert_hashes "$KEYCHAIN")"
    named="$(printf '%s\n' "$hashes" | grep -c . || true)"
    [ "$named" -eq 1 ] || die "expected one certificate named \"$NAME\", found $named"
    old_hash="$hashes"

    total="$(cert_total "$KEYCHAIN")"
    [ "$total" -eq 1 ] || die "the keychain holds $total certificates; it must hold only the signing identity"

    app_hash=""
    if [ -d "$APP" ]; then
        app_hash="$(app_requirement_hash)"
        if [ -n "$app_hash" ] && [ "$app_hash" != "$old_hash" ]; then
            die "$APP is signed with another identity ($app_hash); find out why before migrating"
        fi
    fi

    identities="$(security find-identity -v -p codesigning "$KEYCHAIN" 2>/dev/null || true)"
    trusted="no"
    case "$identities" in
        *"$NAME"*) trusted="yes" ;;
    esac
}

print_state() {
    echo "Keychain:               $KEYCHAIN"
    echo "Certificate SHA-1:      $old_hash"
    echo "Requirement of the app: ${app_hash:-n/a}"
    echo "Trusted for signing:    $trusted"
    if [ -f "$PASS_FILE" ]; then echo "Password file:          present"; else echo "Password file:          gone"; fi
    if [ -e "$BACKUP" ]; then echo "Backup file:            present"; else echo "Backup file:            none"; fi
}

migrate() {
    [ -f "$KEYCHAIN" ] || die "signing keychain not found: $KEYCHAIN"
    if [ ! -f "$PASS_FILE" ] && confirm "The password file is already gone. Was the migration already done?"; then
        echo "Nothing to do."
        exit 0
    fi
    [ ! -e "$BACKUP" ] || die "$BACKUP exists from an earlier run; check it before migrating again"

    if [ -f "$PASS_FILE" ]; then
        echo "The keychain password is in $PASS_FILE. It is not your login password."
        echo "Copy it without showing it: tr -d '\n' < $PASS_FILE | pbcopy"
        echo "Paste it into the dialog, then clear the clipboard: pbcopy < /dev/null"
    fi
    security unlock-keychain "$KEYCHAIN" || die "the keychain could not be unlocked"
    check_state
    print_state
    echo
    echo "The identity will be exported to $BACKUP, deleted from the keychain and"
    echo "imported again without pre-authorized access. The certificate hash stays the same."
    echo

    if ! confirm "Is the keychain password saved in your password manager? (tr -d '\n' < \"$PASS_FILE\" | pbcopy copies it; pbcopy < /dev/null clears the clipboard)"; then
        die "save the keychain password first: without it the keychain cannot be unlocked"
    fi

    echo "A dialog asks you to choose a password for the backup. Save it with the file."
    security export -k "$KEYCHAIN" -t identities -f pkcs12 -o "$BACKUP" || die "export failed; nothing was changed"
    chmod 600 "$BACKUP"
    [ -s "$BACKUP" ] || die "export produced no file; nothing was changed"

    if ! confirm "Are $BACKUP and its password saved in your password manager? Without them the identity cannot be restored."; then
        rm -f "$BACKUP"
        die "nothing was changed; run the script again once the backup is saved"
    fi

    security delete-identity -Z "$(printf '%s' "$old_hash" | tr 'a-f' 'A-F')" "$KEYCHAIN" ||
        die "the old identity could not be deleted; nothing else was changed, the backup is at $BACKUP"

    if ! security import "$BACKUP" -k "$KEYCHAIN"; then
        die "import failed; the identity is not in the keychain. Restore it with: security import \"$BACKUP\" -k \"$KEYCHAIN\""
    fi

    local new_hashes new_count
    new_hashes="$(cert_hashes "$KEYCHAIN")"
    new_count="$(printf '%s\n' "$new_hashes" | grep -c . || true)"
    if [ "$new_count" -ne 1 ] || [ "$new_hashes" != "$old_hash" ]; then
        die "the imported certificate ($new_hashes) differs from the original ($old_hash); the backup is kept at $BACKUP"
    fi
    echo "Imported again: the certificate hash is unchanged."

    check_state
    if [ "$trusted" != "yes" ]; then
        warn "the identity is not trusted for code signing yet: in Keychain Access open login, \"$NAME\", Trust, Code Signing, Always Trust"
    fi

    echo "Signing test: if macOS asks whether codesign may use the key, choose Always Allow."
    cp /usr/bin/true "$WORK/probe"
    if codesign --force --sign "$NAME" "$WORK/probe"; then
        if confirm "Did macOS show a dialog asking whether codesign may use the key?"; then
            echo "OK: codesign now asks before it uses the key."
        else
            warn "no dialog appeared: codesign may still sign without asking. Check the key's access settings in Keychain Access."
        fi
    else
        warn "the signing test failed (was the dialog denied?). Run python3 scripts/build-app.py and allow codesign when asked."
    fi

    rm -f "$PASS_FILE"
    echo "Removed $PASS_FILE: the password is in your password manager."
    if confirm "Delete the backup $BACKUP from this Mac? The copy in your password manager is enough."; then
        rm -f "$BACKUP"
        echo "Removed $BACKUP."
    fi
    echo "Done. Next: python3 scripts/build-app.py"
}

main() {
    WORK="$(mktemp -d)"
    trap 'rm -rf "$WORK"' EXIT
    [ "$(uname -s)" = "Darwin" ] || die "this script runs on macOS only"

    case "${1:-}" in
        --check)
            check_state
            print_state
            ;;
        "")
            [ -t 0 ] || die "run this script in Terminal: it asks questions"
            migrate
            ;;
        *)
            die "usage: bash scripts/migrate-signing-identity.sh [--check]"
            ;;
    esac
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
    main "$@"
fi
