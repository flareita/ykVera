import Foundation
import AppKit
import SwiftUI

enum ChangeMode: String, CaseIterable, Identifiable {
    case keep
    case setNew
    case remove

    var id: String { rawValue }

    var title: String {
        switch self {
        case .keep: return "Keep current"
        case .setNew: return "Set new"
        case .remove: return "Remove"
        }
    }
}

@MainActor
final class AppModel: ObservableObject {
    // Main form
    @Published var volumePath = ""
    @Published var slot = 1
    @Published var pim = "0"
    @Published var passphrase = ""
    @Published var readonly = false

    // Status
    @Published var status = "Ready."
    @Published var logText = ""
    @Published var busy = false
    @Published var progress: Double?
    @Published var volumes: [GuiVolume] = []

    // Permissions
    @Published var inputMonitoring = YubiKeyHID.inputMonitoringGranted()
    @Published var needsNetworkVolumes = false

    // Create sheet
    @Published var showCreate = false
    @Published var createPath = ""
    @Published var createSize = "500"
    @Published var createUnit = "MB"
    @Published var createCipher = "aes"
    @Published var createFS = "apfs"
    @Published var createLabel = "YKVERA"
    @Published var createQuick = false
    @Published var createNoFormat = false
    @Published var createPassphrase = ""

    // Change-password sheet
    @Published var showChange = false
    @Published var changeCurrentPassphrase = ""
    @Published var changeMode: ChangeMode = .keep
    @Published var changeNewPassphrase = ""
    @Published var changeConfirmPassphrase = ""
    @Published var changeNewPIM = ""

    // Show-password sheet
    @Published var showPassword = false
    @Published var password = ""

    private var runner: HelperRunner?
    private let logURL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Logs/YkVera.log")

    // MARK: Permissions

    func onAppear() {
        logToFile("launch build=\(BuildInfo.version) inputMonitoring=\(YubiKeyHID.inputMonitoringGranted())")
        if !YubiKeyHID.inputMonitoringGranted() {
            YubiKeyHID.requestInputMonitoring()
        }
        recheckPermissions()
        refresh()
    }

    func recheckPermissions() {
        inputMonitoring = YubiKeyHID.inputMonitoringGranted()
        status = inputMonitoring ? "Input Monitoring granted." : "Input Monitoring not granted."
        logToFile("recheck inputMonitoring=\(inputMonitoring)")
    }

    func openInputMonitoringSettings() {
        openSettings("x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent")
    }

    func openFilesSettings() {
        openSettings("x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders")
    }

    private func openSettings(_ url: String) {
        guard let url = URL(string: url) else { return }
        NSWorkspace.shared.open(url)
    }

    // MARK: YubiKey test

    /// Rechecks Input Monitoring, then exercises the YubiKey on slot 1. Network
    /// Volumes cannot be requested from code; it is checked on the first
    /// mount/create.
    func testPermissionsAndYubiKey() {
        recheckPermissions()
        guard YubiKeyHID.inputMonitoringGranted() else {
            status = "Input Monitoring is not granted. Enable YkVera in System Settings > Privacy & Security > Input Monitoring, then restart the app."
            logToFile("permission test: input monitoring denied")
            return
        }
        status = "Input Monitoring granted. Testing the YubiKey on slot 1…"
        testYubiKey()
    }

    func testYubiKey() {
        guard !busy else { return }
        let testSlot = 1
        busy = true
        status = "Waiting for the YubiKey..."
        logToFile("HID test slot \(testSlot) start")
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let hid = YubiKeyHID()
            do {
                let response = try hid.challengeResponse(slot: testSlot, challenge: [UInt8](repeating: 0, count: 64)) {
                    DispatchQueue.main.async {
                        self?.status = "Touch your YubiKey."
                        self?.logToFile("HID test waiting for touch")
                    }
                }
                let hex = response.map { String(format: "%02x", $0) }.joined()
                DispatchQueue.main.async {
                    self?.busy = false
                    self?.status = "YubiKey okay (slot 1)."
                    self?.logToFile("HID test ok slot 1")
                    self?.appendLog("YubiKey test: \(hex)")
                }
            } catch {
                DispatchQueue.main.async {
                    self?.busy = false
                    self?.inputMonitoring = YubiKeyHID.inputMonitoringGranted()
                    self?.fail(error.localizedDescription)
                }
            }
        }
    }

    // MARK: File pickers

    func chooseVolume() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        if panel.runModal() == .OK, let url = panel.url {
            volumePath = url.path
        }
    }

    func openCreate() {
        if createPath.isEmpty {
            createPath = FileManager.default.homeDirectoryForCurrentUser
                .appendingPathComponent("vault.hc").path
        }
        createPassphrase = passphrase
        showCreate = true
    }

    func chooseCreatePath() {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "vault.hc"
        panel.canCreateDirectories = true
        if panel.runModal() == .OK, let url = panel.url {
            createPath = url.path
        }
    }

    // MARK: Actions

    func mount() {
        guard !volumePath.isEmpty else {
            fail("Choose a volume first.")
            return
        }
        guard let pimValue = parsePIM() else { return }
        let request = GuiRequest(
            action: "mount",
            file: volumePath,
            slot: slot,
            pim: pimValue,
            passphrase: optional(passphrase),
            readonly: readonly ? true : nil
        )
        run(request) { [weak self] _ in
            guard let self else { return }
            self.status = "Mounted."
            self.refresh()
        }
    }

    func unmount(_ volume: GuiVolume? = nil) {
        let target = volume?.volume ?? volumePath
        guard !target.isEmpty else {
            fail("Choose a volume first.")
            return
        }
        let request = GuiRequest(action: "unmount", file: target, slot: slot, pim: 0)
        run(request) { [weak self] _ in
            guard let self else { return }
            self.status = "Unmounted."
            self.refresh()
        }
    }

    func refresh() {
        guard !busy else { return }
        run(GuiRequest(action: "list", slot: slot, pim: 0)) { [weak self] event in
            self?.volumes = event.volumes ?? []
        }
    }

    func showPasswordAction() {
        guard !volumePath.isEmpty else {
            fail("Choose a volume first.")
            return
        }
        guard let pimValue = parsePIM() else { return }
        let request = GuiRequest(
            action: "show-password",
            file: volumePath,
            slot: slot,
            pim: pimValue,
            passphrase: optional(passphrase)
        )
        run(request) { [weak self] event in
            guard let self else { return }
            self.password = event.password ?? ""
            self.showPassword = true
            self.status = "Password retrieved."
        }
    }

    func copyPassword() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(password, forType: .string)
    }

    func createVolume() {
        guard !createPath.isEmpty else {
            fail("Choose where to create the volume.")
            return
        }
        guard let size = createSizeBytes() else { return }
        guard let pimValue = parsePIM() else { return }
        let request = GuiRequest(
            action: "create",
            file: createPath,
            slot: slot,
            pim: pimValue,
            passphrase: optional(createPassphrase),
            size: size,
            cipher: createCipher,
            fs: createFS,
            label: createLabel,
            quick: createQuick ? true : nil,
            noFormat: createNoFormat ? true : nil
        )
        run(request) { [weak self] _ in
            guard let self else { return }
            self.showCreate = false
            self.volumePath = self.createPath
            self.passphrase = self.createPassphrase
            self.status = "Created."
            self.refresh()
        }
    }

    func openChangePassword() {
        changeCurrentPassphrase = passphrase
        changeMode = .keep
        changeNewPassphrase = ""
        changeConfirmPassphrase = ""
        changeNewPIM = ""
        showChange = true
    }

    func changePassword() {
        guard !volumePath.isEmpty else {
            fail("Choose a volume first.")
            return
        }
        guard let pimValue = parsePIM() else { return }

        var newPIM: Int?
        if !changeNewPIM.isEmpty {
            guard let value = Int(changeNewPIM), value >= 0 else {
                fail("New PIM must be a non-negative integer.")
                return
            }
            newPIM = value
        }

        var newPhrase: String?
        var remove = false
        switch changeMode {
        case .keep:
            break
        case .setNew:
            guard !changeNewPassphrase.isEmpty else {
                fail("Enter the new passphrase.")
                return
            }
            guard changeNewPassphrase == changeConfirmPassphrase else {
                fail("The new passphrases do not match.")
                return
            }
            newPhrase = changeNewPassphrase
        case .remove:
            remove = true
        }

        let request = GuiRequest(
            action: "change-password",
            file: volumePath,
            slot: slot,
            pim: pimValue,
            passphrase: optional(changeCurrentPassphrase),
            newPassphrase: newPhrase,
            removePassphrase: remove ? true : nil,
            newPIM: newPIM
        )
        run(request) { [weak self] _ in
            guard let self else { return }
            switch self.changeMode {
            case .keep:
                break
            case .setNew:
                self.passphrase = self.changeNewPassphrase
            case .remove:
                self.passphrase = ""
            }
            self.showChange = false
            self.status = "Password changed."
            self.refresh()
        }
    }

    // MARK: Helpers

    private func run(_ request: GuiRequest, completion: ((HelperEvent) -> Void)? = nil) {
        guard !busy else { return }
        busy = true
        progress = nil
        if let text = actionStatus(request.action) {
            status = text
        }
        appendLog("→ \(request.action)")

        let runner = HelperRunner()
        self.runner = runner
        runner.run(
            request,
            onEvent: { [weak self] event in
                DispatchQueue.main.async {
                    self?.handle(event)
                }
            },
            onLog: { [weak self] line in
                DispatchQueue.main.async {
                    self?.appendLog(line)
                }
            },
            onHIDStatus: { [weak self] text in
                DispatchQueue.main.async {
                    self?.status = text
                }
            },
            completion: { [weak self] result in
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.busy = false
                    self.progress = nil
                    self.runner = nil
                    switch result {
                    case .success(let event):
                        if event.ok == false {
                            self.fail(event.error ?? "Operation failed.")
                        } else {
                            if completion == nil {
                                self.status = "Done."
                            }
                            completion?(event)
                        }
                    case .failure(let error):
                        self.fail(error.localizedDescription)
                    }
                }
            }
        )
    }

    private func handle(_ event: HelperEvent) {
        if let done = event.done, let total = event.total, total > 0 {
            let fraction = Double(done) / Double(total)
            progress = fraction
            status = "Creating… \(Int(fraction * 100))%"
        }
        if let text = event.text, !text.isEmpty {
            status = text
        }
    }

    private func actionStatus(_ action: String) -> String? {
        switch action {
        case "mount": return "Mounting…"
        case "unmount": return "Unmounting…"
        case "create": return "Creating…"
        case "show-password": return "Reading the password…"
        case "change-password": return "Changing the password…"
        case "list": return nil
        default: return "Working…"
        }
    }

    private func parsePIM() -> Int? {
        guard let value = Int(pim), value >= 0 else {
            fail("PIM must be a non-negative integer.")
            return nil
        }
        return value
    }

    private func createSizeBytes() -> Int64? {
        guard let value = Int64(createSize), value > 0 else {
            fail("Size must be a positive integer.")
            return nil
        }
        let multiplier: Int64 = createUnit == "GB" ? 1_073_741_824 : 1_048_576
        return value * multiplier
    }

    private func optional(_ value: String) -> String? {
        value.isEmpty ? nil : value
    }

    private func fail(_ message: String) {
        status = message
        appendLog("error: \(message)")
        logToFile("error: \(message)")
        let lower = message.lowercased()
        if lower.contains("network volumes") || lower.contains("hdiutil") ||
            lower.contains("fuse") || lower.contains("operation not permitted") {
            needsNetworkVolumes = true
        }
    }

    private func appendLog(_ line: String) {
        let text = line.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        logText += text + "\n"
        if logText.count > 20_000 {
            logText = String(logText.suffix(15_000))
        }
    }

    private func logToFile(_ message: String) {
        let line = "\(Date()) \(message)\n"
        guard let data = line.data(using: .utf8) else { return }
        if let handle = try? FileHandle(forWritingTo: logURL) {
            handle.seekToEndOfFile()
            handle.write(data)
            try? handle.close()
        } else {
            try? data.write(to: logURL)
        }
    }
}
