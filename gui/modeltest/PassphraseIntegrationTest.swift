// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import Foundation
import Darwin

// Stubs for the two symbols AppModel takes from the app target. The test
// compiles the real AppModel, HelperRunner and YubiKeyHID, not a copy.
enum BuildInfo {
    static let version = "passphrase-integration-test"
}

enum AppDelegate {
    static var pendingOpenURL: URL?
}

@main
struct PassphraseIntegrationTest {
    static func main() async {
        await MainActor.run {
            run()
        }
    }

    @MainActor
    private static func run() {
        var now = Date(timeIntervalSince1970: 1_000_000)
        let model = AppModel(passphraseLifetime: 180, now: { now })

        check(model.passphrase.isEmpty, "the model starts without a passphrase")

        model.passphrase = "first"
        model.forgetExpiredPassphraseIfNeeded()
        check(model.passphrase == "first", "must not forget a fresh passphrase")

        now = now.addingTimeInterval(179)
        model.forgetExpiredPassphraseIfNeeded()
        check(model.passphrase == "first", "must keep the passphrase before 180 seconds")

        now = now.addingTimeInterval(2)
        model.forgetExpiredPassphraseIfNeeded()
        check(model.passphrase.isEmpty, "must forget the passphrase after 180 seconds")
        check(
            model.status == "Passphrase forgotten after 3 minutes.",
            "the timeout must explain why the field was cleared"
        )

        // Editing the field restarts the 180-second window.
        model.passphrase = "second"
        now = now.addingTimeInterval(100)
        model.passphrase = "second-edited"
        now = now.addingTimeInterval(100)
        model.forgetExpiredPassphraseIfNeeded()
        check(model.passphrase == "second-edited", "an edit must restart the timeout")

        now = now.addingTimeInterval(81)
        model.forgetExpiredPassphraseIfNeeded()
        check(model.passphrase.isEmpty, "must forget 180 seconds after the last edit")

        // Exactly 180 seconds is enough to expire.
        model.passphrase = "third"
        now = now.addingTimeInterval(180)
        model.forgetExpiredPassphraseIfNeeded()
        check(model.passphrase.isEmpty, "180 seconds must expire the passphrase")

        // An empty field is a no-op and must not overwrite the status.
        model.status = "unchanged"
        model.forgetExpiredPassphraseIfNeeded()
        check(model.status == "unchanged", "an empty passphrase must not change the status")

        checkMountWithoutYubiKey()

        print("passphrase integration test: OK")
    }

    /// Mounting with a VeraCrypt password never asks for Input Monitoring, is
    /// not remembered, and never mixes the password with the passphrase.
    @MainActor
    private static func checkMountWithoutYubiKey() {
        var requests = 0
        let model = AppModel(
            inputMonitoringGranted: { false },
            requestInputMonitoring: { requests += 1 }
        )
        check(requests == 0, "Input Monitoring must not be requested at launch")
        check(!model.needsInputMonitoring, "no permission banner before the YubiKey is used")

        model.volumePath = "/nonexistent/ykvera-model-test.hc"
        model.passphrase = "pin"
        model.openMount()
        check(requests == 0, "opening Mount must not request Input Monitoring")
        check(!model.mountWithoutYubiKey, "Mount must start in YubiKey mode")

        model.mountWithoutYubiKey = true
        model.veraPassword = "vera password"
        let plain = model.mountRequest()
        check(plain?.noYubiKey == true, "the request must ask for no YubiKey")
        check(plain?.password == "vera password", "the VeraCrypt password must be sent as password")
        check(plain?.passphrase == nil, "the YubiKey passphrase must not be sent without the YubiKey")

        model.veraPassword = String(repeating: "x", count: AppModel.maxPasswordBytes + 1)
        check(model.mountRequest() == nil, "a password over 128 bytes must be refused")
        model.veraPassword = "vera password"

        // busy keeps run() from starting a helper process; the permission
        // check happens before it.
        model.busy = true
        model.mount()
        check(requests == 0, "a password-only mount must not request Input Monitoring")

        model.showMount = false
        model.openMount()
        check(!model.mountWithoutYubiKey, "the password-only option must not be remembered")
        check(model.veraPassword.isEmpty, "the VeraCrypt password must be forgotten")

        let keyed = model.mountRequest()
        check(keyed?.noYubiKey == nil && keyed?.password == nil, "YubiKey mode must not send a password")
        check(keyed?.passphrase == "pin", "YubiKey mode must send the passphrase")

        model.busy = true
        model.mount()
        check(requests == 1, "a YubiKey mount must request Input Monitoring")
        check(model.needsInputMonitoring, "a refused permission must show the banner")

        let bad = "vc: header did not decrypt (wrong YubiKey/passphrase/PIM)"
        check(AppModel.withBadPasswordHint(bad, hint: "H").hasSuffix(" H"), "a wrong password must get the hint")
        check(AppModel.withBadPasswordHint("other", hint: "H") == "other", "other errors must not get the hint")
    }

    private static func check(_ condition: @autoclosure () -> Bool, _ message: String) {
        guard condition() else {
            fputs("passphrase integration test: FAIL: \(message)\n", stderr)
            exit(1)
        }
    }
}
