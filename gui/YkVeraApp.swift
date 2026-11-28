import SwiftUI
import AppKit

enum BuildInfo {
    static let version = "0.2.3-slot1"
}

@main
struct YkVeraApp: App {
    @StateObject private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            ContentView(model: model)
                .frame(minWidth: 820, minHeight: 700, alignment: .topLeading)
        }
        .windowResizability(.contentSize)
        .commands {
            CommandGroup(replacing: .newItem) {}
        }
    }
}

struct ContentView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Image(systemName: "key.fill")
                Text("ykVera").font(.system(size: 28, weight: .bold))
                Spacer()
                Text("Build \(BuildInfo.version)")
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
            }

            permissions

            GroupBox {
                VStack(alignment: .leading, spacing: 8) {
                    HStack {
                        TextField("Path to a volume", text: $model.volumePath)
                            .textFieldStyle(.roundedBorder)
                        Button("Choose…") { model.chooseVolume() }
                    }
                    HStack(spacing: 18) {
                        Picker("YubiKey slot", selection: $model.slot) {
                            Text("1").tag(1)
                            Text("2").tag(2)
                        }
                        .pickerStyle(.radioGroup)
                        .horizontalRadioGroupLayout()

                        TextField("PIM", text: $model.pim)
                            .textFieldStyle(.roundedBorder)
                            .frame(width: 80)

                        Toggle("Read-only", isOn: $model.readonly)
                        Spacer()
                    }
                    SecureField("Passphrase (optional)", text: $model.passphrase)
                        .textFieldStyle(.roundedBorder)
                }
                .padding(6)
            } label: {
                Text("Volume").font(.system(size: 17, weight: .semibold))
            }

            HStack(spacing: 10) {
                Button("Create…") { model.openCreate() }
                Button("Mount") { model.mount() }
                    .buttonStyle(.borderedProminent)
                    .tint(.orange)
                    .keyboardShortcut(.defaultAction)
                Button("Unmount") { model.unmount() }
                Button("Show password") { model.showPasswordAction() }
                Button("Change password…") { model.openChangePassword() }
                Spacer()
                Button("Refresh") { model.refresh() }
            }
            .disabled(model.busy)

            if model.busy {
                if let progress = model.progress {
                    ProgressView(value: progress)
                } else {
                    ProgressView()
                        .controlSize(.small)
                }
            }

            Text(model.status)
                .font(.system(size: 17))
                .foregroundStyle(.secondary)
                .lineLimit(5)
                .textSelection(.enabled)

            GroupBox {
                if model.volumes.isEmpty {
                    Text("None.")
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(6)
                } else {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(model.volumes) { volume in
                            HStack {
                                Button {
                                    model.volumePath = volume.volume
                                } label: {
                                    Text(volume.volume)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                .buttonStyle(.plain)
                                if let points = volume.mountPoints, !points.isEmpty {
                                    Text("→ \(points.joined(separator: ", "))")
                                        .font(.system(size: 14))
                                        .foregroundStyle(.secondary)
                                }
                                Spacer()
                                Button("Unmount") { model.unmount(volume) }
                                    .disabled(model.busy)
                            }
                        }
                    }
                    .padding(6)
                }
            } label: {
                Text("Mounted volumes").font(.system(size: 17, weight: .semibold))
            }

            DisclosureGroup {
                ScrollView {
                    Text(model.logText.isEmpty ? "No messages." : model.logText)
                        .font(.system(size: 13, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(height: 110)
            } label: {
                Text("Log").font(.system(size: 17, weight: .semibold))
            }

            HStack {
                Spacer()
                Button("Quit") { NSApplication.shared.terminate(nil) }
            }
        }
        .font(.system(size: 16))
        .padding(18)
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

    private var permissions: some View {
        GroupBox {
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Image(systemName: model.inputMonitoring ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                        .foregroundStyle(model.inputMonitoring ? .green : .orange)
                    Text("Input Monitoring (YubiKey)")
                    Spacer()
                    Button("Open Settings") { model.openInputMonitoringSettings() }
                    Button("Recheck") { model.recheckPermissions() }
                    Button("Test slot 1") { model.testYubiKey() }
                        .disabled(model.busy)
                }
                HStack {
                    Image(systemName: "folder.badge.questionmark")
                        .foregroundStyle(model.needsNetworkVolumes ? .orange : .secondary)
                    Text(model.needsNetworkVolumes
                         ? "Network Volumes is required by FUSE-T; enable it for ykVera."
                         : "Files and Folders → Network Volumes (first mount/create)")
                    Spacer()
                    Button("Open Settings") { model.openFilesSettings() }
                }
                Text("Permissions are per app and per user account. Restart ykVera after changing them.")
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
            }
            .padding(6)
        } label: {
            Text("Permissions").font(.system(size: 17, weight: .semibold))
        }
    }
}

struct CreateVolumeView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Create volume").font(.system(size: 24, weight: .bold))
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
                Picker("Cipher", selection: $model.createCipher) {
                    Text("AES").tag("aes")
                    Text("Serpent").tag("serpent")
                    Text("Twofish").tag("twofish")
                }
                Picker("Filesystem", selection: $model.createFS) {
                    Text("exFAT").tag("exfat")
                    Text("HFS+").tag("hfs")
                    Text("APFS").tag("apfs")
                }
                TextField("Label", text: $model.createLabel)
                Toggle("Quick format (skip encrypted-zero fill)", isOn: $model.createQuick)
                Toggle("Container only (no filesystem)", isOn: $model.createNoFormat)
                SecureField("Passphrase (optional)", text: $model.createPassphrase)
                Text("For a mountable raw volume use exFAT or HFS+. APFS raw containers may not mount.")
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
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
                Button("Create") { model.createVolume() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy)
            }
        }
        .font(.system(size: 16))
        .padding(18)
        .frame(width: 620)
    }
}

struct ChangePasswordView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Change password").font(.system(size: 24, weight: .bold))
            Form {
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
            Text("The current passphrase is kept unless you choose Set new or Remove.")
                .font(.system(size: 14))
                .foregroundStyle(.secondary)
            if model.busy {
                ProgressView().controlSize(.small)
                Text(model.status)
                    .font(.system(size: 14))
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
        .font(.system(size: 16))
        .padding(18)
        .frame(width: 580)
    }
}

struct PasswordView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("VeraCrypt password").font(.system(size: 24, weight: .bold))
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
                    model.showPassword = false
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .font(.system(size: 16))
        .padding(18)
        .frame(width: 620)
    }
}
