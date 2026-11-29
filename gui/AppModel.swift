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
    @Published var passphrase = ""
    @Published var readonly = false

    // Status
    @Published var status = "Ready."
    @Published var errorMessage: String?
    @Published var logText = ""
    @Published var busy = false
    @Published var progress: Double?
    @Published var volumes: [GuiVolume] = []

    // Permissions
    @Published var inputMonitoring = YubiKeyHID.inputMonitoringGranted()
    @Published var needsNetworkVolumes = false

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

    // Change-password sheet
    @Published var showChange = false
    @Published var changeCurrentPassphrase = ""
    @Published var changeMode: ChangeMode = .keep
    @Published var changeNewPassphrase = ""
    @Published var changeConfirmPassphrase = ""
    @Published var changeNewPIM = ""

    // Show-password sheet
    @Published var showPassword = false
    @Published var passwordReady = false
    @Published var password = ""

    private var runner: HelperRunner?
    private var refreshTask: Task<Void, Never>?
    private var activeObserver: NSObjectProtocol?
    private let logURL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Logs/ykVera.log")

    var selectedVolumeIsMounted: Bool {
        let path = normalized(volumePath)
        guard !path.isEmpty else { return false }
        return volumes.contains { normalized($0.volume) == path }
    }

    var createPathExists: Bool {
        !createPath.isEmpty && FileManager.default.fileExists(atPath: createPath)
    }

    private func normalized(_ path: String) -> String {
        guard !path.isEmpty else { return "" }
        return URL(fileURLWithPath: path).standardizedFileURL.resolvingSymlinksInPath().path
    }

    // MARK: Permissions

    func onAppear() {
        logToFile("launch build=\(BuildInfo.version) inputMonitoring=\(YubiKeyHID.inputMonitoringGranted())")
        if !YubiKeyHID.inputMonitoringGranted() {
            YubiKeyHID.requestInputMonitoring()
        }
        recheckPermissions()
        startAutoRefresh()
        refresh()
    }

    deinit {
        refreshTask?.cancel()
        if let activeObserver {
            NotificationCenter.default.removeObserver(activeObserver)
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

    func refreshQuietly() {
        guard !busy else { return }
        run(GuiRequest(action: "list", slot: slot, pim: 0), quiet: true) { [weak self] event in
            self?.volumes = event.volumes ?? []
        }
    }

    func recheckPermissions() {
        inputMonitoring = YubiKeyHID.inputMonitoringGranted()
        status = inputMonitoring ? "Input Monitoring granted." : "Input Monitoring not granted."
        logToFile("recheck inputMonitoring=\(inputMonitoring)")
    }

    @discardableResult
    private func requireInputMonitoring() -> Bool {
        inputMonitoring = YubiKeyHID.inputMonitoringGranted()
        guard inputMonitoring else {
            status = "Input Monitoring is required for the YubiKey. Grant it in Settings, then Recheck."
            if !showMount && !showCreate && !showChange && !showPassword {
                showPermissions = true
            }
            return false
        }
        return true
    }

    func openPermissions() {
        inputMonitoring = YubiKeyHID.inputMonitoringGranted()
        showPermissions = true
    }

    func testPermissionsAndYubiKey() {
        recheckPermissions()
        guard inputMonitoring else { return }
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

    func openMount() {
        guard requireInputMonitoring() else { return }
        errorMessage = nil
        showMount = true
    }

    func openShowPassword() {
        guard requireInputMonitoring() else { return }
        errorMessage = nil
        passwordReady = false
        password = ""
        showPassword = true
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
        guard requireInputMonitoring() else { return }
        guard !volumePath.isEmpty else {
            fail("Choose a volume first.")
            return
        }
        guard !selectedVolumeIsMounted else {
            fail("This volume is already mounted. Unmount it first.")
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
            self.showMount = false
            self.needsNetworkVolumes = false
            self.status = "Mounted."
            self.refresh()
        }
    }

    func refresh() {
        guard !busy else { return }
        run(GuiRequest(action: "list", slot: slot, pim: 0)) { [weak self] event in
            self?.volumes = event.volumes ?? []
        }
    }

    func fetchPassword() {
        guard requireInputMonitoring() else { return }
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
            self.passwordReady = true
            self.status = "Password retrieved."
        }
    }

    func copyPassword() {
        let pasteboard = NSPasteboard.general
        pasteboard.clearContents()
        pasteboard.setString(password, forType: .string)
        // Marks the value as secret, so clipboard managers do not keep it in their history.
        pasteboard.setData(Data(), forType: NSPasteboard.PasteboardType("org.nspasteboard.ConcealedType"))
        pasteboard.setData(Data(), forType: NSPasteboard.PasteboardType("org.nspasteboard.TransientType"))
        let copied = pasteboard.changeCount
        status = "Password copied. The clipboard is cleared in 60 seconds."
        DispatchQueue.main.asyncAfter(deadline: .now() + 60) {
            // Leave the clipboard alone if something else was copied in the meantime.
            if NSPasteboard.general.changeCount == copied {
                NSPasteboard.general.clearContents()
            }
        }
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

    func openChangePassword() {
        guard requireInputMonitoring() else { return }
        errorMessage = nil
        changeCurrentPassphrase = passphrase
        changeMode = .keep
        changeNewPassphrase = ""
        changeConfirmPassphrase = ""
        changeNewPIM = ""
        showChange = true
    }

    func changePassword() {
        guard requireInputMonitoring() else { return }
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
            self.needsNetworkVolumes = false
            self.status = "Password changed."
            self.refresh()
        }
    }

    // MARK: Helpers

    private func run(
        _ request: GuiRequest,
        quiet: Bool = false,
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
                                self.fail(event.error ?? "Operation failed.")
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
        errorMessage = message
        appendLog("error: \(message)")
        logToFile("error: \(message)")
        let lower = message.lowercased()
        if lower.contains("network volumes") ||
            lower.contains("operation not permitted") ||
            lower.contains("not permitted") ||
            lower.contains("permission") ||
            lower.contains("permesso") {
            needsNetworkVolumes = true
            if !showMount && !showCreate && !showChange && !showPassword {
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
