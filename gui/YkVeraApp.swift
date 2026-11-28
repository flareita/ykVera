import SwiftUI
import AppKit

enum BuildInfo {
    static let version = "0.3.0-slot1"
}

@main
struct YkVeraApp: App {
    @StateObject private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            ContentView(model: model)
                .frame(minWidth: 600, minHeight: 700, alignment: .topLeading)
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
        VStack(alignment: .leading, spacing: 12) {
            header

            if !model.inputMonitoring || model.needsNetworkVolumes {
                permissionBanner
            }

            Text(model.status)
                .font(.system(size: 15))
                .foregroundStyle(.secondary)
                .lineLimit(5)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)

            actionGrid

            sectionHeader("Mounted volumes")
            mountedVolumes

            sectionHeader("Log")
            logView

            HStack {
                Spacer()
                Button("Quit") { NSApplication.shared.terminate(nil) }
            }
        }
        .font(.system(size: 15))
        .padding(18)
        .frame(minWidth: 600, minHeight: 700, alignment: .topLeading)
        .onAppear { model.onAppear() }
        .sheet(isPresented: $model.showMount) {
            MountView(model: model)
        }
        .sheet(isPresented: $model.showCreate) {
            CreateVolumeView(model: model)
        }
        .sheet(isPresented: $model.showChange) {
            ChangePasswordView(model: model)
        }
        .sheet(isPresented: $model.showPassword) {
            PasswordView(model: model)
        }
        .sheet(isPresented: $model.showPermissions) {
            PermissionsView(model: model)
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 8) {
                Image(systemName: "key.fill")
                    .font(.system(size: 22))
                Text("ykVera")
                    .font(.system(size: 28, weight: .bold))
            }
            Text("Build \(BuildInfo.version)")
                .font(.system(size: 15))
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var permissionBanner: some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(.orange)
            Text(model.inputMonitoring
                 ? "Network Volumes permission is needed by FUSE-T."
                 : "Input Monitoring permission is needed for the YubiKey.")
            Spacer()
            Button("Fix…") { model.openPermissions() }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.12))
        .cornerRadius(8)
    }

    private var actionGrid: some View {
        LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 8) {
            actionButton("Create…") { model.openCreate() }
            actionButton("Mount", prominent: true) { model.openMount() }
            actionButton("Show password…") { model.openShowPassword() }
            actionButton("Change password…") { model.openChangePassword() }
            actionButton("Refresh") { model.refresh() }
            actionButton("Permissions…") { model.openPermissions() }
        }
        .controlSize(.large)
        .disabled(model.busy)
    }

    private var mountedVolumes: some View {
        Group {
            if model.volumes.isEmpty {
                Text("None.")
                    .foregroundStyle(.secondary)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(model.volumes) { volume in
                            HStack(spacing: 8) {
                                Button {
                                    model.volumePath = volume.volume
                                } label: {
                                    Text(volume.volume)
                                        .font(.system(size: 14, design: .monospaced))
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                .buttonStyle(.plain)
                                if let points = volume.mountPoints, !points.isEmpty {
                                    Text(points.joined(separator: ", "))
                                        .font(.system(size: 14))
                                        .foregroundStyle(.secondary)
                                }
                                Spacer()
                                Button("Unmount") { model.unmount(volume) }
                                    .disabled(model.busy)
                            }
                            Divider()
                        }
                    }
                }
                .frame(maxHeight: 105)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var logView: some View {
        ScrollView {
            Text(model.logText.isEmpty ? "No messages." : model.logText)
                .font(.system(size: 13, design: .monospaced))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(8)
        }
        .frame(height: 150)
        .background(Color(nsColor: .textBackgroundColor))
        .cornerRadius(6)
    }

    private func sectionHeader(_ title: String) -> some View {
        Text(title)
            .font(.system(size: 17, weight: .semibold))
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private func actionButton(_ title: String, prominent: Bool = false, action: @escaping () -> Void) -> some View {
        if prominent {
            Button(title, action: action)
                .buttonStyle(.borderedProminent)
                .tint(.orange)
                .frame(maxWidth: .infinity)
        } else {
            Button(title, action: action)
                .frame(maxWidth: .infinity)
        }
    }
}

struct MountView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Mount volume")
                .font(.system(size: 24, weight: .bold))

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
            .horizontalRadioGroupLayout()
            .labelsHidden()

            HStack(spacing: 18) {
                fieldLabel("PIM")
                TextField("PIM", text: $model.pim)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 100)
                Toggle("Read-only", isOn: $model.readonly)
            }

            SecureField("Passphrase (optional)", text: $model.passphrase)
                .textFieldStyle(.roundedBorder)

            if model.needsNetworkVolumes {
                PermissionWarning(model: model)
            }

            if model.busy {
                progressSection
            }

            HStack {
                Spacer()
                Button("Cancel") { model.showMount = false }
                    .disabled(model.busy)
                Button("Mount") { model.mount() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy)
            }
        }
        .font(.system(size: 15))
        .padding(20)
        .frame(width: 540)
        .frame(maxHeight: 560, alignment: .topLeading)
    }

    private var progressSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let progress = model.progress {
                ProgressView(value: progress)
            } else {
                ProgressView().controlSize(.small)
            }
            Text(model.status)
                .font(.system(size: 14))
                .foregroundStyle(.secondary)
        }
    }

    private func fieldLabel(_ title: String) -> some View {
        Text(title)
            .font(.system(size: 14))
            .foregroundStyle(.secondary)
    }
}

struct CreateVolumeView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Create volume")
                .font(.system(size: 24, weight: .bold))

            Form {
                HStack {
                    TextField("File", text: $model.createPath)
                    Button("Choose…") { model.chooseCreatePath() }
                }
                HStack {
                    TextField("Size", text: $model.createSize)
                        .frame(width: 90)
                    Picker("Unit", selection: $model.createUnit) {
                        Text("MB").tag("MB")
                        Text("GB").tag("GB")
                    }
                    .labelsHidden()
                    .frame(width: 90)
                    TextField("PIM", text: $model.pim)
                        .frame(width: 90)
                }
                HStack {
                    Text("YubiKey slot")
                    Picker("YubiKey slot", selection: $model.slot) {
                        Text("1").tag(1)
                        Text("2").tag(2)
                    }
                    .pickerStyle(.radioGroup)
                    .horizontalRadioGroupLayout()
                    .labelsHidden()
                }
                Picker("Filesystem", selection: $model.createFS) {
                    Text("exFAT").tag("exfat")
                    Text("HFS+").tag("hfs")
                    Text("APFS").tag("apfs")
                }
                Picker("Cipher", selection: $model.createCipher) {
                    Text("AES").tag("aes")
                    Text("Serpent").tag("serpent")
                    Text("Twofish").tag("twofish")
                }
                TextField("Label", text: $model.createLabel)
                Toggle("Quick format (skip encrypted-zero fill)", isOn: $model.createQuick)
                Toggle("Container only (no filesystem)", isOn: $model.createNoFormat)
                SecureField("Passphrase (optional)", text: $model.createPassphrase)
            }
            .font(.system(size: 15))

            Text("For a mountable raw volume use exFAT or HFS+. APFS raw containers may not mount.")
                .font(.system(size: 14))
                .foregroundStyle(.secondary)

            if model.needsNetworkVolumes {
                PermissionWarning(model: model)
            }

            if model.busy {
                if let progress = model.progress {
                    ProgressView(value: progress)
                } else {
                    ProgressView().controlSize(.small)
                }
                Text(model.status)
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
            }

            HStack {
                Spacer()
                Button("Cancel") { model.showCreate = false }
                    .disabled(model.busy)
                Button("Create") { model.createVolume() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy)
            }
        }
        .font(.system(size: 15))
        .padding(20)
        .frame(width: 620)
    }
}

struct ChangePasswordView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Change password")
                .font(.system(size: 24, weight: .bold))

            Form {
                HStack {
                    TextField("Volume file", text: $model.volumePath)
                    Button("Choose…") { model.chooseVolume() }
                }
                HStack {
                    Text("YubiKey slot")
                    Picker("YubiKey slot", selection: $model.slot) {
                        Text("1").tag(1)
                        Text("2").tag(2)
                    }
                    .pickerStyle(.radioGroup)
                    .horizontalRadioGroupLayout()
                    .labelsHidden()
                    TextField("PIM", text: $model.pim)
                        .frame(width: 90)
                }
                SecureField("Current passphrase (if any)", text: $model.changeCurrentPassphrase)
                Picker("New passphrase", selection: $model.changeMode) {
                    ForEach(ChangeMode.allCases) { mode in
                        Text(mode.title).tag(mode)
                    }
                }
                .pickerStyle(.radioGroup)
                if model.changeMode == .setNew {
                    SecureField("New passphrase", text: $model.changeNewPassphrase)
                    SecureField("Repeat new passphrase", text: $model.changeConfirmPassphrase)
                }
                TextField("New PIM (empty = keep)", text: $model.changeNewPIM)
            }
            .font(.system(size: 15))

            Text("The current passphrase is kept unless you choose Set new or Remove.")
                .font(.system(size: 14))
                .foregroundStyle(.secondary)

            if model.needsNetworkVolumes {
                PermissionWarning(model: model)
            }

            if model.busy {
                ProgressView().controlSize(.small)
                Text(model.status)
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
            }

            HStack {
                Spacer()
                Button("Cancel") { model.showChange = false }
                    .disabled(model.busy)
                Button("Change") { model.changePassword() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy)
            }
        }
        .font(.system(size: 15))
        .padding(20)
        .frame(width: 580)
    }
}

struct PasswordView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(model.passwordReady ? "VeraCrypt password" : "Show password")
                .font(.system(size: 24, weight: .bold))

            if model.passwordReady {
                Text("Anyone with this password can open the volume.")
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
                ScrollView(.horizontal) {
                    Text(model.password)
                        .font(.system(size: 22, design: .monospaced))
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
                        model.passwordReady = false
                        model.showPassword = false
                    }
                    .keyboardShortcut(.defaultAction)
                }
            } else {
                Form {
                    HStack {
                        TextField("Volume file", text: $model.volumePath)
                        Button("Choose…") { model.chooseVolume() }
                    }
                    HStack {
                        Text("YubiKey slot")
                        Picker("YubiKey slot", selection: $model.slot) {
                            Text("1").tag(1)
                            Text("2").tag(2)
                        }
                        .pickerStyle(.radioGroup)
                        .horizontalRadioGroupLayout()
                        .labelsHidden()
                        TextField("PIM", text: $model.pim)
                            .frame(width: 90)
                    }
                    SecureField("Passphrase (optional)", text: $model.passphrase)
                }
                .font(.system(size: 15))

                if model.busy {
                    ProgressView().controlSize(.small)
                    Text(model.status)
                        .font(.system(size: 14))
                        .foregroundStyle(.secondary)
                }

                HStack {
                    Spacer()
                    Button("Cancel") { model.showPassword = false }
                        .disabled(model.busy)
                    Button("Show") { model.fetchPassword() }
                        .keyboardShortcut(.defaultAction)
                        .disabled(model.busy)
                }
            }
        }
        .font(.system(size: 15))
        .padding(20)
        .frame(width: 560)
    }
}

struct PermissionsView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Permissions")
                .font(.system(size: 24, weight: .bold))
            Text("macOS grants these per app and per user account. Restart ykVera after changing them.")
                .font(.system(size: 14))
                .foregroundStyle(.secondary)

            HStack(spacing: 8) {
                Image(systemName: model.inputMonitoring ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                    .foregroundStyle(model.inputMonitoring ? .green : .orange)
                Text("Input Monitoring: \(model.inputMonitoring ? "granted" : "not granted")")
                Spacer()
                Button("Open Settings") { model.openInputMonitoringSettings() }
                Button("Recheck") { model.recheckPermissions() }
                Button("Test YubiKey") { model.testPermissionsAndYubiKey() }
                    .disabled(model.busy)
            }

            HStack(spacing: 8) {
                Image(systemName: "folder.badge.questionmark")
                    .foregroundStyle(model.needsNetworkVolumes ? .orange : .secondary)
                Text("Network Volumes: \(model.needsNetworkVolumes ? "needed" : "checked on first mount/create")")
                Spacer()
                Button("Open Files and Folders Settings") { model.openFilesSettings() }
            }

            if model.busy {
                ProgressView().controlSize(.small)
            }
            Text(model.status)
                .font(.system(size: 14))
                .foregroundStyle(.secondary)

            HStack {
                Spacer()
                Button("Close") { model.showPermissions = false }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .font(.system(size: 15))
        .padding(20)
        .frame(width: 600)
    }
}

struct PermissionWarning: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("Network Volumes permission is required by FUSE-T.", systemImage: "exclamationmark.triangle.fill")
                .foregroundStyle(.orange)
            Button("Open Files and Folders Settings") { model.openFilesSettings() }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.12))
        .cornerRadius(8)
    }
}
