import SwiftUI
import AppKit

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
    @Published var slot = 1

    func requestInputMonitoringAtLaunch() {
        if !YubiKeyHID.inputMonitoringGranted() {
            YubiKeyHID.requestInputMonitoring()
        }
        recheckPermissions()
    }

    func recheckPermissions() {
        inputMonitoring = YubiKeyHID.inputMonitoringGranted()
        status = inputMonitoring ? "Input Monitoring granted." : "Input Monitoring not granted."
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
        let slot = self.slot
        busy = true
        hidResponse = ""
        status = "Waiting for the YubiKey..."
        DispatchQueue.global(qos: .userInitiated).async {
            let hid = YubiKeyHID()
            do {
                let response = try hid.challengeResponse(slot: slot, challenge: [UInt8](repeating: 0, count: 64)) {
                    DispatchQueue.main.async {
                        self.status = "Touch your YubiKey."
                    }
                }
                let hex = response.map { String(format: "%02x", $0) }.joined()
                DispatchQueue.main.async {
                    self.hidResponse = hex
                    self.status = "YubiKey okay."
                    self.busy = false
                }
            } catch {
                DispatchQueue.main.async {
                    self.inputMonitoring = YubiKeyHID.inputMonitoringGranted()
                    self.status = error.localizedDescription
                    self.busy = false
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

            GroupBox("YubiKey test") {
                HStack(spacing: 12) {
                    Picker("Slot", selection: $model.slot) {
                        Text("1").tag(1)
                        Text("2").tag(2)
                    }
                    .pickerStyle(.segmented)
                    .frame(width: 96)
                    .disabled(model.busy)

                    Button(model.busy ? "Waiting…" : "Test slot \(model.slot)") {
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

            Text("Mount, unmount, create and password UI is the next step.")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        .padding(18)
        .onAppear {
            model.requestInputMonitoringAtLaunch()
        }
    }
}
