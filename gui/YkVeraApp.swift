import SwiftUI
import AppKit

enum BuildInfo {
    static let version = "0.2.0-slot1"
}

@main
struct YkVeraApp: App {
    @StateObject private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            ContentView(model: model)
                .frame(minWidth: 620, minHeight: 720)
        }
        .windowResizability(.contentMinSize)
        .commands {
            CommandGroup(replacing: .newItem) {}
        }
    }
}

struct ContentView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        // The ScrollView keeps the content anchored to the top instead of
        // centering a short VStack in a taller window.
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                header
                testButton
                permissionsSection
                Divider()
                volumeSection
                Divider()
                actionsSection
                if model.busy {
                    progressSection
                }
                Text(model.status)
                    .font(.system(size: 15))
                    .foregroundStyle(.secondary)
                    .lineLimit(6)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Divider()
                mountedSection
                Divider()
                logSection
                HStack {
                    Spacer()
                    Button("Quit") { NSApplication.shared.terminate(nil) }
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .topLeading)
        }
        .font(.system(size: 15))
        .onAppear { model.onAppear() }
        .sheet(isPresented: $model.showCreate) {
            CreateVolumeView(model: model)
        }
        .sheet(isPresented: $model.showChange) {
            ChangePasswordView(model: model)
        }
        .sheet(isPresented: $model.showPassword) {
            PasswordView(model: model)
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Image(systemName: "key.fill")
                    .font(.system(size: 22))
                Text("YkVera")
                    .font(.system(size: 28, weight: .bold))
            }
            Text("Build \(BuildInfo.version)")
                .font(.system(size: 13))
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var testButton: some View {
        Button {
            model.testPermissionsAndYubiKey()
        } label: {
            Label("Test permissions & YubiKey", systemImage: "checkmark.shield")
                .font(.system(size: 15, weight: .semibold))
                .frame(maxWidth: .infinity)
        }
        .buttonStyle(.borderedProminent)
        .controlSize(.large)
        .disabled(model.busy)
    }

    private var permissionsSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            sectionHeader("Permissions")
            HStack(spacing: 8) {
                Image(systemName: model.inputMonitoring ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                    .foregroundStyle(model.inputMonitoring ? .green : .orange)
                Text("Input Monitoring: \(model.inputMonitoring ? "granted" : "not granted")")
            }
            HStack(spacing: 8) {
                Button("Open Input Monitoring Settings") {
                    model.openInputMonitoringSettings()
                }
                Button("Recheck") {
                    model.recheckPermissions()
                }
            }
            HStack(spacing: 8) {
                Image(systemName: "folder.badge.questionmark")
                    .foregroundStyle(model.needsNetworkVolumes ? .orange : .secondary)
                Text("Network Volumes: \(model.needsNetworkVolumes ? "needed" : "checked on first mount/create")")
            }
            Button("Open Files and Folders Settings") {
                model.openFilesSettings()
            }
            Text("Permissions are per app and per user account. Restart YkVera after changing them.")
                .font(.system(size: 13))
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var volumeSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            sectionHeader("Volume")
            fieldLabel("Volume file")
            HStack {
                TextField("Path to a volume", text: $model.volumePath)
                    .textFieldStyle(.roundedBorder)
                Button("Choose…") { model.chooseVolume() }
            }
            fieldLabel("YubiKey slot")
            Picker("YubiKey slot", selection: $model.slot) {
                Text("1").tag(1)
                Text("2").tag(2)
            }
            .pickerStyle(.radioGroup)
            .labelsHidden()
            fieldLabel("PIM")
            TextField("PIM", text: $model.pim)
                .textFieldStyle(.roundedBorder)
                .frame(width: 120)
            Toggle("Mount read-only", isOn: $model.readonly)
            fieldLabel("Passphrase")
            SecureField("Optional", text: $model.passphrase)
                .textFieldStyle(.roundedBorder)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var actionsSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            sectionHeader("Actions")
            actionButton("Mount", prominent: true) { model.mount() }
            actionButton("Unmount") { model.unmount() }
            actionButton("Show password") { model.showPasswordAction() }
            actionButton("Change password…") { model.openChangePassword() }
            actionButton("Create…") { model.openCreate() }
            actionButton("Refresh") { model.refresh() }
        }
        .disabled(model.busy)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private var progressSection: some View {
        if let progress = model.progress {
            ProgressView(value: progress)
        } else {
            ProgressView()
                .controlSize(.small)
        }
    }

    private var mountedSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            sectionHeader("Mounted volumes")
            if model.volumes.isEmpty {
                Text("None.")
                    .foregroundStyle(.secondary)
            } else {
                ForEach(model.volumes) { volume in
                    VStack(alignment: .leading, spacing: 4) {
                        Button {
                            model.volumePath = volume.volume
                        } label: {
                            Text(volume.volume)
                                .font(.system(size: 14, design: .monospaced))
                                .lineLimit(1)
                                .truncationMode(.middle)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .buttonStyle(.plain)
                        HStack {
                            if let points = volume.mountPoints, !points.isEmpty {
                                Text(points.joined(separator: ", "))
                                    .font(.system(size: 13))
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            Button("Unmount") { model.unmount(volume) }
                                .disabled(model.busy)
                        }
                    }
                    .padding(.vertical, 4)
                    Divider()
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var logSection: some View {
        DisclosureGroup {
            ScrollView {
                Text(model.logText.isEmpty ? "No messages." : model.logText)
                    .font(.system(size: 12, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(height: 130)
        } label: {
            Text("Log")
                .font(.system(size: 17, weight: .semibold))
        }
    }

    private func sectionHeader(_ title: String) -> some View {
        Text(title)
            .font(.system(size: 17, weight: .semibold))
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func fieldLabel(_ title: String) -> some View {
        Text(title)
            .font(.system(size: 14))
            .foregroundStyle(.secondary)
    }

    @ViewBuilder
    private func actionButton(_ title: String, prominent: Bool = false, action: @escaping () -> Void) -> some View {
        if prominent {
            Button(title, action: action)
                .buttonStyle(.borderedProminent)
                .controlSize(.large)
                .frame(maxWidth: .infinity)
        } else {
            Button(title, action: action)
                .controlSize(.large)
                .frame(maxWidth: .infinity)
        }
    }
}

struct CreateVolumeView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text("Create volume")
                    .font(.system(size: 24, weight: .bold))

                fieldLabel("File")
                HStack {
                    TextField("File", text: $model.createPath)
                        .textFieldStyle(.roundedBorder)
                    Button("Choose…") { model.chooseCreatePath() }
                }

                fieldLabel("Size")
                HStack(spacing: 10) {
                    TextField("Size", text: $model.createSize)
                        .textFieldStyle(.roundedBorder)
                        .frame(width: 100)
                    Picker("Unit", selection: $model.createUnit) {
                        Text("MB").tag("MB")
                        Text("GB").tag("GB")
                    }
                    .labelsHidden()
                    .frame(width: 90)
                    fieldLabel("PIM")
                    TextField("PIM", text: $model.pim)
                        .textFieldStyle(.roundedBorder)
                        .frame(width: 90)
                }

                fieldLabel("Cipher")
                Picker("Cipher", selection: $model.createCipher) {
                    Text("AES").tag("aes")
                    Text("Serpent").tag("serpent")
                    Text("Twofish").tag("twofish")
                }
                .labelsHidden()

                fieldLabel("Filesystem")
                Picker("Filesystem", selection: $model.createFS) {
                    Text("APFS").tag("apfs")
                    Text("HFS+").tag("hfs")
                    Text("exFAT").tag("exfat")
                }
                .labelsHidden()

                fieldLabel("Label")
                TextField("Label", text: $model.createLabel)
                    .textFieldStyle(.roundedBorder)

                Toggle("Quick format (skip encrypted-zero fill)", isOn: $model.createQuick)
                Toggle("Container only (no filesystem)", isOn: $model.createNoFormat)

                fieldLabel("Passphrase")
                SecureField("Optional", text: $model.createPassphrase)
                    .textFieldStyle(.roundedBorder)

                if model.busy {
                    if let progress = model.progress {
                        ProgressView(value: progress)
                    } else {
                        ProgressView()
                            .controlSize(.small)
                    }
                    Text(model.status)
                        .font(.system(size: 13))
                        .foregroundStyle(.secondary)
                }

                HStack {
                    Spacer()
                    Button("Cancel") { model.showCreate = false }
                    Button("Create") { model.createVolume() }
                        .keyboardShortcut(.defaultAction)
                        .disabled(model.busy)
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .topLeading)
        }
        .font(.system(size: 15))
        .frame(width: 560, height: 560)
    }

    private func fieldLabel(_ title: String) -> some View {
        Text(title)
            .font(.system(size: 14))
            .foregroundStyle(.secondary)
    }
}

struct ChangePasswordView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text("Change password")
                    .font(.system(size: 24, weight: .bold))

                fieldLabel("Current passphrase (if any)")
                SecureField("Current passphrase", text: $model.changeCurrentPassphrase)
                    .textFieldStyle(.roundedBorder)

                fieldLabel("New passphrase")
                Picker("New passphrase", selection: $model.changeMode) {
                    ForEach(ChangeMode.allCases) { mode in
                        Text(mode.title).tag(mode)
                    }
                }
                .pickerStyle(.radioGroup)
                .labelsHidden()

                if model.changeMode == .setNew {
                    SecureField("New passphrase", text: $model.changeNewPassphrase)
                        .textFieldStyle(.roundedBorder)
                    SecureField("Repeat new passphrase", text: $model.changeConfirmPassphrase)
                        .textFieldStyle(.roundedBorder)
                }

                fieldLabel("New PIM (empty = keep)")
                TextField("New PIM", text: $model.changeNewPIM)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 140)

                Text("The current passphrase is kept unless you choose Set new or Remove.")
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)

                if model.busy {
                    ProgressView()
                        .controlSize(.small)
                    Text(model.status)
                        .font(.system(size: 13))
                        .foregroundStyle(.secondary)
                }

                HStack {
                    Spacer()
                    Button("Cancel") { model.showChange = false }
                    Button("Change") { model.changePassword() }
                        .keyboardShortcut(.defaultAction)
                        .disabled(model.busy)
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .topLeading)
        }
        .font(.system(size: 15))
        .frame(width: 520, height: 480)
    }

    private func fieldLabel(_ title: String) -> some View {
        Text(title)
            .font(.system(size: 14))
            .foregroundStyle(.secondary)
    }
}

struct PasswordView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("VeraCrypt password")
                .font(.system(size: 24, weight: .bold))
            Text("Anyone with this password can open the volume.")
                .font(.system(size: 13))
                .foregroundStyle(.secondary)
            ScrollView(.horizontal) {
                Text(model.password)
                    .font(.system(size: 20, design: .monospaced))
                    .textSelection(.enabled)
                    .padding(8)
            }
            .frame(height: 54)
            .background(Color(nsColor: .textBackgroundColor))
            .cornerRadius(6)
            HStack {
                Button("Copy") { model.copyPassword() }
                Spacer()
                Button("Close") {
                    model.password = ""
                    model.showPassword = false
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 560)
    }
}
