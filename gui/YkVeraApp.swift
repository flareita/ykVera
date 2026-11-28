import SwiftUI
import AppKit
import Foundation

enum BuildInfo {
    static let version = "0.1.0-slot1"
}

@main
struct YkVeraApp: App {
    @StateObject private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            ContentView(model: model)
                .frame(minWidth: 640, minHeight: 430)
        }
        .windowResizability(.contentSize)
    }
}

@MainActor
final class AppModel: ObservableObject {
    @Published var inputMonitoring = YubiKeyHID.inputMonitoringGranted()
    @Published var status = "Ready."
    @Published var hidResponse = ""
    @Published var busy = false

    private let logURL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Logs/YkVera.log")

    private func log(_ message: String) {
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

    func requestInputMonitoringAtLaunch() {
        log("launch build=\(BuildInfo.version) inputMonitoring=\(YubiKeyHID.inputMonitoringGranted())")
        if !YubiKeyHID.inputMonitoringGranted() {
            YubiKeyHID.requestInputMonitoring()
        }
        recheckPermissions()
    }

    func recheckPermissions() {
        inputMonitoring = YubiKeyHID.inputMonitoringGranted()
        status = inputMonitoring ? "Input Monitoring granted." : "Input Monitoring not granted."
        log("recheck inputMonitoring=\(inputMonitoring)")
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

    func testYubiKey() {
        guard !busy else { return }
        // Slot 2 is reserved on this YubiKey; the HID test always uses slot 1.
        let slot = 1
        busy = true
        hidResponse = ""
        status = "Waiting for the YubiKey..."
        log("HID test slot 1 start")
        DispatchQueue.global(qos: .userInitiated).async {
            let hid = YubiKeyHID()
            do {
                let response = try hid.challengeResponse(slot: slot, challenge: [UInt8](repeating: 0, count: 64)) {
                    DispatchQueue.main.async {
                        self.status = "Touch your YubiKey."
                        self.log("HID test waiting for touch")
                    }
                }
                let hex = response.map { String(format: "%02x", $0) }.joined()
                DispatchQueue.main.async {
                    self.hidResponse = hex
                    self.status = "YubiKey okay."
                    self.busy = false
                    self.log("HID test ok slot 1")
                }
            } catch {
                DispatchQueue.main.async {
                    self.inputMonitoring = YubiKeyHID.inputMonitoringGranted()
                    self.status = error.localizedDescription
                    self.busy = false
                    self.log("HID test error: \(error.localizedDescription)")
                }
            }
        }
    }
}

struct ContentView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 8) {
                Image(systemName: "key.fill")
                Text("YkVera").font(.title2.bold())
            }

            GroupBox("Permissions") {
                VStack(alignment: .leading, spacing: 10) {
                    HStack {
                        Image(systemName: model.inputMonitoring ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                            .foregroundStyle(model.inputMonitoring ? .green : .orange)
                        Text("Input Monitoring (YubiKey)")
                        Spacer()
                        Button("Open Settings") { model.openInputMonitoringSettings() }
                        Button("Recheck") { model.recheckPermissions() }
                    }
                    HStack {
                        Image(systemName: "folder.badge.questionmark")
                            .foregroundStyle(.secondary)
                        Text("Files and Folders → Network Volumes (FUSE-T)")
                        Spacer()
                        Button("Open Settings") { model.openFilesSettings() }
                    }
                    Text("macOS grants these permissions per app and per user account. Restart YkVera after changing them.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                .padding(6)
            }

            GroupBox("YubiKey test (slot 1)") {
                HStack(spacing: 12) {
                    Button(model.busy ? "Waiting…" : "Test slot 1") {
                        model.testYubiKey()
                    }
                    .disabled(model.busy)
                    if !model.hidResponse.isEmpty {
                        Text(model.hidResponse)
                            .font(.system(.body, design: .monospaced))
                            .textSelection(.enabled)
                    }
                    Spacer()
                }
                .padding(6)
            }

            Text(model.status)
                .font(.callout)
                .foregroundStyle(.secondary)

            Spacer()

            HStack(alignment: .bottom) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Mount, unmount, create and password UI is the next step.")
                    Text("Build \(BuildInfo.version)")
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                Spacer()
                Button("Quit") {
                    NSApplication.shared.terminate(nil)
                }
            }
        }
        .padding(18)
        .onAppear {
            model.requestInputMonitoringAtLaunch()
        }
    }
}
