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

        print("passphrase integration test: OK")
    }

    private static func check(_ condition: @autoclosure () -> Bool, _ message: String) {
        guard condition() else {
            fputs("passphrase integration test: FAIL: \(message)\n", stderr)
            exit(1)
        }
    }
}
