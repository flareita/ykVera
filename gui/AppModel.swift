// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import Foundation
import AppKit
import SwiftUI

extension Notification.Name {
    static let ykVeraOpenVolume = Notification.Name("ykVeraOpenVolume")
}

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

final class HIDTestRunner {
    func run(
        slot: Int,
        onTouch: @escaping () -> Void,
        completion: @escaping (Result<[UInt8], Error>) -> Void
    ) {
        DispatchQueue.global(qos: .userInitiated).async {
            let hid = YubiKeyHID()
            do {
                let response = try hid.challengeResponse(
                    slot: slot,
                    challenge: [UInt8](repeating: 0, count: 64),
                    onTouch: onTouch
                )
                completion(.success(response))
            } catch {
                completion(.failure(error))
            }
        }
    }
}

@MainActor
final class AppModel: ObservableObject {
    // Main form
    @Published var volumePath = ""
    @Published var slot = 1
    @Published var pim = "0"
    @Published var passphrase = "" {
        didSet { notePassphrase(passphrase) }
    }
    @Published var readonly = false

    // Mount without the YubiKey: off every time the Mount sheet opens, and the
    // typed VeraCrypt password is never shared with the YubiKey passphrase.
    @Published var mountWithoutYubiKey = false
    @Published var veraPassword = ""

    // Status
    @Published var status = "Ready."
    @Published var errorMessage: String?
    @Published var logText = ""
    @Published var busy = false
    @Published var progress: Double?
    @Published var volumes: [GuiVolume] = []

    // Permissions. Input Monitoring is only asked for when an action uses the
    // YubiKey; needsInputMonitoring is set when one could not get it.
    @Published var inputMonitoring = false
    @Published var needsInputMonitoring = false
    @Published var needsNetworkVolumes = false
    @Published var yubiKey: YubiKeyPresence = .notFound

    // Sheets
    @Published var showMount = false
    @Published var showCreate = false
    @Published var showPermissions = false
    @Published var createPath = ""
    @Published var createSize = "500"
    @Published var createUnit = "MB"
    @Published var createCipher = "aes"
    @Published var createFS = "exfat"
    @Published var createLabel = "YKVERA"
    @Published var createQuick = false
    @Published var createNoFormat = false
    @Published var createPassphrase = ""
    @Published var createPassphraseConfirm = ""

    // Change-password sheet
    @Published var showChange = false
    @Published var changeCurrentPassphrase = ""
    @Published var changeMode: ChangeMode = .keep
    @Published var changeNewPassphrase = ""
    @Published var changeConfirmPassphrase = ""
    @Published var changeNewPIM = ""
    /// How the volume is unlocked now, and how it will be after the change.
    @Published var changeCurrentUsesYubiKey = true {
        // A VeraCrypt password has no passphrase to remove.
        didSet { if !changeCurrentUsesYubiKey && changeMode == .remove { changeMode = .keep } }
    }
    @Published var changeCurrentPassword = ""
    @Published var changeNewUsesYubiKey = true
    @Published var changeNewPassword = ""
    @Published var changeNewPasswordConfirm = ""
    /// Required before a volume stops needing the YubiKey.
    @Published var changeReleaseConfirmed = false

    private var runner: HelperRunner?
    private var refreshTask: Task<Void, Never>?
    private var activeObserver: NSObjectProtocol?
    private var openObserver: NSObjectProtocol?
    private var presenceCheckInFlight = false
    private var passphraseLastUsed = Date.distantPast
    private let passphraseLifetime: TimeInterval
    private let now: () -> Date
    private let inputMonitoringGranted: () -> Bool
    private let requestInputMonitoring: () -> Void
    private let logURL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Logs/ykVera.log")

    /// A VeraCrypt password shorter than this gets the same warning VeraCrypt shows.
    static let weakPasswordLength = 20
    /// VeraCrypt's limit, in UTF-8 bytes.
    static let maxPasswordBytes = 128

    init(
        passphraseLifetime: TimeInterval = 180,
        now: @escaping () -> Date = Date.init,
        inputMonitoringGranted: @escaping () -> Bool = YubiKeyHID.inputMonitoringGranted,
        requestInputMonitoring: @escaping () -> Void = YubiKeyHID.requestInputMonitoring
    ) {
        self.passphraseLifetime = passphraseLifetime
        self.now = now
        self.inputMonitoringGranted = inputMonitoringGranted
        self.requestInputMonitoring = requestInputMonitoring
        self.inputMonitoring = inputMonitoringGranted()
    }

    var selectedVolumeIsMounted: Bool {
        let path = normalized(volumePath)
        guard !path.isEmpty else { return false }
        return volumes.contains { normalized($0.volume) == path }
    }

    var createPathExists: Bool {
        !createPath.isEmpty && FileManager.default.fileExists(atPath: createPath)
    }

    var createPassphrasesMatch: Bool {
        createPassphrase == createPassphraseConfirm
    }

    /// Problems with the new VeraCrypt password of the Change password sheet,
    /// shown under the field; nil when it is acceptable.
    var changeNewPasswordProblem: String? {
        guard !changeNewUsesYubiKey else { return nil }
        if changeNewPassword.isEmpty { return "Enter the new VeraCrypt password." }
        if changeNewPassword.utf8.count > Self.maxPasswordBytes {
            return "VeraCrypt passwords are at most \(Self.maxPasswordBytes) bytes."
        }
        if changeNewPassword != changeNewPasswordConfirm { return "The new passwords do not match." }
        return nil
    }

    var changeNewPasswordIsWeak: Bool {
        !changeNewUsesYubiKey && !changeNewPassword.isEmpty &&
            changeNewPassword.count < Self.weakPasswordLength
    }

    /// True when the change makes a YubiKey volume open with a password alone.
    var changeReleasesYubiKey: Bool {
        changeCurrentUsesYubiKey && !changeNewUsesYubiKey
    }

    var canChangePassword: Bool {
        guard !busy, !volumePath.isEmpty, !selectedVolumeIsMounted else { return false }
        if !changeCurrentUsesYubiKey && changeCurrentPassword.isEmpty { return false }
        if changeNewPasswordProblem != nil { return false }
        if changeReleasesYubiKey && !changeReleaseConfirmed { return false }
        return true
    }

    private func normalized(_ path: String) -> String {
        guard !path.isEmpty else { return "" }
        return URL(fileURLWithPath: path).standardizedFileURL.resolvingSymlinksInPath().path
    }

    // MARK: Permissions

    func onAppear() {
        // Input Monitoring is not requested at launch: only the first action
        // that uses the YubiKey asks for it, so password-only use never sees
        // the prompt.
        inputMonitoring = inputMonitoringGranted()
        logToFile("launch build=\(BuildInfo.version) inputMonitoring=\(inputMonitoring)")
        startAutoRefresh()
        refresh()
        installOpenObserver()
        consumePendingOpen()
    }

    deinit {
        refreshTask?.cancel()
        if let activeObserver {
            NotificationCenter.default.removeObserver(activeObserver)
        }
        if let openObserver {
            NotificationCenter.default.removeObserver(openObserver)
        }
    }

    private func startAutoRefresh() {
        refreshTask?.cancel()
        refreshTask = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 2_500_000_000)
                if Task.isCancelled { return }
                self?.refreshQuietly()
            }
        }
        if let activeObserver {
            NotificationCenter.default.removeObserver(activeObserver)
        }
        activeObserver = NotificationCenter.default.addObserver(
            forName: NSApplication.didBecomeActiveNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                self?.refreshQuietly()
            }
        }
    }

    func openVolume(_ url: URL) {
        guard !url.hasDirectoryPath else { return }
        volumePath = url.path
        errorMessage = nil
        resetMountWithoutYubiKey()
        showMount = true
        NSApplication.shared.activate(ignoringOtherApps: true)
    }

    private func installOpenObserver() {
        guard openObserver == nil else { return }
        openObserver = NotificationCenter.default.addObserver(
            forName: .ykVeraOpenVolume,
            object: nil,
            queue: .main
        ) { [weak self] note in
            guard let url = note.object as? URL else { return }
            Task { @MainActor in
                AppDelegate.pendingOpenURL = nil
                self?.openVolume(url)
            }
        }
    }

    private func consumePendingOpen() {
        guard let url = AppDelegate.pendingOpenURL else { return }
        AppDelegate.pendingOpenURL = nil
        openVolume(url)
    }

    private func notePassphrase(_ value: String) {
        passphraseLastUsed = value.isEmpty ? .distantPast : now()
    }

    /// Internal so the integration test can drive the same timeout check that
    /// the dashboard poll uses.
    func forgetExpiredPassphraseIfNeeded() {
        guard !passphrase.isEmpty else { return }
        guard now().timeIntervalSince(passphraseLastUsed) >= passphraseLifetime else { return }
        passphrase = ""
        passphraseLastUsed = .distantPast
        status = "Passphrase forgotten after 3 minutes."
    }

    func refreshQuietly() {
        guard !busy else { return }
        forgetExpiredPassphraseIfNeeded()
        updateYubiKeyPresence()
        run(GuiRequest(action: "list", slot: slot, pim: 0), quiet: true) { [weak self] event in
            self?.volumes = event.volumes ?? []
        }
    }

    /// Runs on the same 2.5 s cadence as the volume list. The HID enumeration
    /// happens off the main thread so it cannot make the dashboard stutter.
    private func updateYubiKeyPresence() {
        // Checking the permission is cheap and never prompts; keep the banner
        // in step when it is granted in System Settings.
        inputMonitoring = inputMonitoringGranted()
        if inputMonitoring {
            needsInputMonitoring = false
        } else {
            yubiKey = .noPermission
            return
        }
        guard !presenceCheckInFlight else { return }
        presenceCheckInFlight = true
        DispatchQueue.global(qos: .utility).async {
            let presence = YubiKeyHID.presence()
            DispatchQueue.main.async { [weak self] in
                guard let self else { return }
                self.yubiKey = presence
                self.presenceCheckInFlight = false
            }
        }
    }

    func recheckPermissions() {
        inputMonitoring = inputMonitoringGranted()
        if inputMonitoring {
            needsInputMonitoring = false
        }
        status = inputMonitoring ? "Input Monitoring granted." : "Input Monitoring not granted."
        logToFile("recheck inputMonitoring=\(inputMonitoring)")
    }

    /// Called by every action that uses the YubiKey. The first call asks macOS
    /// for Input Monitoring (the system prompt appears only once per app).
    @discardableResult
    func requireInputMonitoring() -> Bool {
        inputMonitoring = inputMonitoringGranted()
        guard inputMonitoring else {
            requestInputMonitoring()
            inputMonitoring = inputMonitoringGranted()
            if inputMonitoring { return true }
            needsInputMonitoring = true
            status = "Input Monitoring is required for the YubiKey. Grant it in Settings, then restart ykVera."
            errorMessage = status
            if !showMount && !showCreate && !showChange {
                showPermissions = true
            }
            return false
        }
        return true
    }

    func openPermissions() {
        inputMonitoring = inputMonitoringGranted()
        showPermissions = true
    }

    func testPermissionsAndYubiKey() {
        guard requireInputMonitoring() else { return }
        testYubiKey()
    }

    func restartApp() {
        // NSApplication.terminate is deferred while a SwiftUI sheet is modal.
        // Launch a new instance first, then force the old process out.
        let task = Process()
        task.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        task.arguments = ["-n", Bundle.main.bundleURL.path]
        do {
            try task.run()
            task.waitUntilExit()
            guard task.terminationStatus == 0 else {
                status = "Could not restart ykVera (open exited with \(task.terminationStatus))."
                return
            }
        } catch {
            status = "Could not restart ykVera: \(error.localizedDescription)"
            return
        }
        exit(0)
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

    func testYubiKey() {
        guard !busy else { return }
        let testSlot = 1
        busy = true
        status = "Waiting for the YubiKey..."
        logToFile("HID test slot \(testSlot) start")

        HIDTestRunner().run(
            slot: testSlot,
            onTouch: { [weak self] in
                DispatchQueue.main.async {
                    self?.status = "Touch your YubiKey."
                    self?.logToFile("HID test waiting for touch")
                }
            },
            completion: { [weak self] result in
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.busy = false
                    switch result {
                    case .success(let response):
                        let hex = response.map { String(format: "%02x", $0) }.joined()
                        self.status = "YubiKey okay (slot 1)."
                        self.logToFile("HID test ok slot 1")
                        self.appendLog("YubiKey test: \(hex)")
                    case .failure(let error):
                        self.inputMonitoring = YubiKeyHID.inputMonitoringGranted()
                        self.fail(error.localizedDescription)
                    }
                }
            }
        )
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

    /// Input Monitoring is checked by mount(), once the user has chosen
    /// between the YubiKey and a VeraCrypt password.
    func openMount() {
        errorMessage = nil
        resetMountWithoutYubiKey()
        if !passphrase.isEmpty {
            passphraseLastUsed = now()
        }
        showMount = true
    }

    /// The password-only option is never remembered between mounts.
    func resetMountWithoutYubiKey() {
        mountWithoutYubiKey = false
        veraPassword = ""
    }

    func openCreate() {
        guard requireInputMonitoring() else { return }
        errorMessage = nil
        if createPath.isEmpty || FileManager.default.fileExists(atPath: createPath) {
            let home = FileManager.default.homeDirectoryForCurrentUser
            var candidate = home.appendingPathComponent("vault.hc")
            var suffix = 2
            while FileManager.default.fileExists(atPath: candidate.path) {
                candidate = home.appendingPathComponent("vault-\(suffix).hc")
                suffix += 1
            }
            createPath = candidate.path
        }
        createPassphrase = passphrase
        createPassphraseConfirm = passphrase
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
        guard mountWithoutYubiKey || requireInputMonitoring() else { return }
        guard let request = mountRequest() else { return }
        if !mountWithoutYubiKey && !passphrase.isEmpty {
            passphraseLastUsed = now()
        }
        let hint = mountWithoutYubiKey ? nil :
            "If this is a stock VeraCrypt volume, tick “Use VeraCrypt password (no YubiKey)”."
        run(request, badPasswordHint: hint) { [weak self] event in
            guard let self else { return }
            self.showMount = false
            self.resetMountWithoutYubiKey()
            self.needsNetworkVolumes = false
            self.status = "Mounted."
            self.noteFormatUpdate(event)
            self.refresh()
        }
    }

    /// Builds the mount request, or reports why it cannot. Internal so the
    /// model test can check that the YubiKey passphrase never travels as the
    /// VeraCrypt password and vice versa.
    func mountRequest() -> GuiRequest? {
        guard !volumePath.isEmpty else {
            fail("Choose a volume first.")
            return nil
        }
        guard !selectedVolumeIsMounted else {
            fail("This volume is already mounted. Unmount it first.")
            return nil
        }
        guard let pimValue = parsePIM() else { return nil }
        var request = GuiRequest(
            action: "mount",
            file: volumePath,
            slot: slot,
            pim: pimValue,
            readonly: readonly ? true : nil
        )
        if mountWithoutYubiKey {
            guard !veraPassword.isEmpty else {
                fail("Enter the VeraCrypt password.")
                return nil
            }
            guard veraPassword.utf8.count <= Self.maxPasswordBytes else {
                fail("VeraCrypt passwords are at most \(Self.maxPasswordBytes) bytes.")
                return nil
            }
            request.noYubiKey = true
            request.password = veraPassword
        } else {
            request.passphrase = optional(passphrase)
        }
        return request
    }

    func refresh() {
        // A refresh is housekeeping, not an operation: keep it out of the log
        // and out of the busy/status UI. Otherwise every click adds "list"
        // lines and makes the log pane grow.
        refreshQuietly()
    }

    func createVolume() {
        guard requireInputMonitoring() else { return }
        guard !createPath.isEmpty else {
            fail("Choose where to create the volume.")
            return
        }
        guard !FileManager.default.fileExists(atPath: createPath) else {
            fail("That file already exists. Choose another name.")
            return
        }
        guard let size = createSizeBytes() else { return }
        guard let pimValue = parsePIM() else { return }
        guard createPassphrasesMatch else {
            fail("The passphrases do not match.")
            return
        }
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
            self.needsNetworkVolumes = false
            self.volumePath = self.createPath
            self.passphrase = self.createPassphrase
            self.status = "Created."
            self.refresh()
        }
    }

    /// Input Monitoring is checked by changePassword(): converting a stock
    /// VeraCrypt volume, or between two typed passwords, may not need it.
    func openChangePassword() {
        errorMessage = nil
        changeCurrentPassphrase = passphrase
        changeMode = .keep
        changeNewPassphrase = ""
        changeConfirmPassphrase = ""
        changeNewPIM = ""
        changeCurrentUsesYubiKey = true
        changeNewUsesYubiKey = true
        clearChangePasswords()
        showChange = true
    }

    /// Forgets the typed VeraCrypt passwords of the Change password sheet.
    func clearChangePasswords() {
        changeCurrentPassword = ""
        changeNewPassword = ""
        changeNewPasswordConfirm = ""
        changeReleaseConfirmed = false
    }

    func changePassword() {
        let usesYubiKey = changeCurrentUsesYubiKey || changeNewUsesYubiKey
        guard !usesYubiKey || requireInputMonitoring() else { return }
        guard !volumePath.isEmpty else {
            fail("Choose a volume first.")
            return
        }
        guard !selectedVolumeIsMounted else {
            fail("Unmount the volume before changing its password or removing the passphrase.")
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

        var request = GuiRequest(
            action: "change-password",
            file: volumePath,
            slot: slot,
            pim: pimValue,
            newPIM: newPIM
        )

        if changeCurrentUsesYubiKey {
            request.passphrase = optional(changeCurrentPassphrase)
        } else {
            guard !changeCurrentPassword.isEmpty else {
                fail("Enter the current VeraCrypt password.")
                return
            }
            request.noYubiKey = true
            request.password = changeCurrentPassword
        }

        if changeNewUsesYubiKey {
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
                request.newPassphrase = changeNewPassphrase
            case .remove:
                request.removePassphrase = true
            }
        } else {
            if let problem = changeNewPasswordProblem {
                fail(problem)
                return
            }
            guard !changeReleasesYubiKey || changeReleaseConfirmed else {
                fail("Confirm that the volume will no longer need the YubiKey.")
                return
            }
            request.newNoYubiKey = true
            request.newPassword = changeNewPassword
        }

        let hint = changeCurrentUsesYubiKey
            ? "If the volume still has a VeraCrypt password, choose “VeraCrypt password” as the current access."
            : nil
        let usedYubiKeyBefore = changeCurrentUsesYubiKey
        let usedYubiKeyAfter = changeNewUsesYubiKey
        let mode = changeMode
        run(request, badPasswordHint: hint) { [weak self] event in
            guard let self else { return }
            self.noteFormatUpdate(event)
            if usedYubiKeyAfter {
                switch mode {
                case .keep:
                    // A volume adopted from a VeraCrypt password has no passphrase.
                    if !usedYubiKeyBefore {
                        self.passphrase = ""
                    }
                case .setNew:
                    self.passphrase = self.changeNewPassphrase
                case .remove:
                    self.passphrase = ""
                }
            }
            self.clearChangePasswords()
            self.showChange = false
            self.needsNetworkVolumes = false
            self.status = usedYubiKeyAfter ? "Password changed." :
                "Password changed: the volume now opens with its VeraCrypt password, without the YubiKey."
            self.refresh()
        }
    }

    // MARK: Helpers

    private func run(
        _ request: GuiRequest,
        quiet: Bool = false,
        badPasswordHint: String? = nil,
        completion: ((HelperEvent) -> Void)? = nil
    ) {
        guard !busy else { return }
        if !quiet {
            busy = true
            progress = nil
            errorMessage = nil
            if let text = actionStatus(request.action) {
                status = text
            }
            appendLog("→ \(request.action)")
        }

        let runner = HelperRunner()
        if !quiet {
            self.runner = runner
        }
        runner.run(
            request,
            onEvent: { [weak self] event in
                guard !quiet else { return }
                DispatchQueue.main.async {
                    self?.handle(event)
                }
            },
            onLog: { [weak self] line in
                guard !quiet else { return }
                DispatchQueue.main.async {
                    self?.appendLog(line)
                }
            },
            onHIDStatus: { [weak self] text in
                guard !quiet else { return }
                DispatchQueue.main.async {
                    self?.status = text
                }
            },
            completion: { [weak self] result in
                DispatchQueue.main.async {
                    guard let self else { return }
                    if !quiet {
                        self.busy = false
                        self.progress = nil
                        self.runner = nil
                    }
                    switch result {
                    case .success(let event):
                        if event.ok == false {
                            if !quiet {
                                self.fail(Self.withBadPasswordHint(
                                    event.error ?? "Operation failed.", hint: badPasswordHint))
                            }
                        } else {
                            if !quiet {
                                self.errorMessage = nil
                                if completion == nil {
                                    self.status = "Done."
                                }
                            }
                            completion?(event)
                        }
                    case .failure(let error):
                        if !quiet {
                            self.fail(error.localizedDescription)
                        }
                    }
                }
            }
        )
    }

    /// Adds hint to a wrong-password error: the header did not decrypt, which
    /// is also what happens when the volume uses the other kind of unlock.
    nonisolated static func withBadPasswordHint(_ message: String, hint: String?) -> String {
        guard let hint, message.contains("header did not decrypt") else { return message }
        return message + " " + hint
    }

    /// The helper updates volumes of ykVera 1.0.x from password format v1 to
    /// v2 on its own and says so in the log pane; keep it in the log file too.
    private func noteFormatUpdate(_ event: HelperEvent) {
        guard event.updated == true else { return }
        logToFile("updated \(event.state?.volume ?? volumePath) from password format v1 to v2")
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
        errorMessage = message
        appendLog("error: \(message)")
        logToFile("error: \(message)")
        let lower = message.lowercased()
        if lower.contains("input monitoring") {
            needsInputMonitoring = true
            inputMonitoring = inputMonitoringGranted()
        } else if lower.contains("network volumes") ||
            lower.contains("operation not permitted") ||
            lower.contains("not permitted") ||
            lower.contains("permission") ||
            lower.contains("permesso") {
            needsNetworkVolumes = true
            if !showMount && !showCreate && !showChange {
                showPermissions = true
            }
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
