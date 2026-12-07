// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import SwiftUI
import AppKit
import UniformTypeIdentifiers

enum BuildInfo {
    static let version = "1.1.0"
}

enum Brand {
    static let brown = Color(red: 0.61, green: 0.39, blue: 0.25)
    static let brownBorder = Color(red: 0.38, green: 0.23, blue: 0.13).opacity(0.7)
    static let orange = Color.orange
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    static var pendingOpenURL: URL?

    func applicationDidFinishLaunching(_ notification: Notification) {
        DispatchQueue.main.async {
            MenuLayout.apply()
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.4) {
            MenuLayout.apply()
        }
    }

    func application(_ application: NSApplication, open urls: [URL]) {
        guard let url = urls.first else { return }
        AppDelegate.pendingOpenURL = url
        NotificationCenter.default.post(name: .ykVeraOpenVolume, object: url)
        NSApplication.shared.activate(ignoringOtherApps: true)
    }
}

enum MenuLayout {
    static func showAbout() {
        let copyright = NSAttributedString(
            string: "© Flare 2026\n",
            attributes: [
                .font: NSFont.systemFont(ofSize: 11),
                .foregroundColor: NSColor.secondaryLabelColor,
            ]
        )
        let link = NSAttributedString(
            string: "https://www.flare.it",
            attributes: [
                .font: NSFont.systemFont(ofSize: 11),
                .link: URL(string: "https://www.flare.it")!,
                .foregroundColor: NSColor.linkColor,
            ]
        )
        let credits = NSMutableAttributedString(attributedString: copyright)
        credits.append(link)
        NSApplication.shared.orderFrontStandardAboutPanel(options: [
            .credits: credits,
        ])
    }

    static func apply() {
        guard let mainMenu = NSApplication.shared.mainMenu else { return }
        let aboutSelector = #selector(NSApplication.orderFrontStandardAboutPanel(_:))

        // About is declared in the Help command group below. Remove any stale
        // copy that AppKit may have left in the application menu.
        if let appMenu = mainMenu.items.first?.submenu {
            for item in appMenu.items where item.action == aboutSelector ||
                item.title.localizedCaseInsensitiveContains("about ykv") ||
                item.title.localizedCaseInsensitiveContains("informazioni su ykv") {
                appMenu.removeItem(item)
            }
        }

        // The default "ykVera Help" entry points at a help book we do not ship.
        if let help = mainMenu.items.first(where: {
            $0.title == "Help" || $0.title == "Aiuto"
        }), let helpMenu = help.submenu {
            for item in helpMenu.items where item.title.localizedCaseInsensitiveContains("ykvera") &&
                (item.title.localizedCaseInsensitiveContains("help") ||
                    item.title.localizedCaseInsensitiveContains("aiuto")) {
                helpMenu.removeItem(item)
            }
        }

        // The app has no sidebar/toolbar, so the View menu is just noise.
        for title in ["View", "Vista", "Visualizza"] {
            if let item = mainMenu.items.first(where: { $0.title == title }) {
                mainMenu.removeItem(item)
            }
        }
    }
}

@main
struct YkVeraApp: App {
    @StateObject private var model = AppModel()
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate

    var body: some Scene {
        WindowGroup {
            ContentView(model: model)
        }
        .windowResizability(.contentSize)
        .commands {
            CommandGroup(replacing: .newItem) {}
            CommandGroup(replacing: .appInfo) {}
            CommandGroup(replacing: .help) {
                Button("About ykVera") {
                    MenuLayout.showAbout()
                }
            }
            CommandGroup(after: .appInfo) {
                Button("Restart ykVera") { model.restartApp() }
                    .keyboardShortcut("r", modifiers: [.command, .shift])
            }
        }
    }
}

struct ContentView: View {
    @ObservedObject var model: AppModel
    @Environment(\.scenePhase) private var scenePhase
    @State private var showLog = true
    @State private var isDropTarget = false

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            header
            if model.needsInputMonitoring || model.needsNetworkVolumes {
                permissionBanner
            }
            statusCard
            actionRow
            mountedCard
            logCard
            footer
        }
        .padding(20)
        .padding(.bottom, 6)
        .frame(width: 700, alignment: .topLeading)
        .background(Color(nsColor: .windowBackgroundColor))
        .background(WindowTopAnchor())
        .font(.system(size: 15))
        .onAppear { model.onAppear() }
        .onChange(of: scenePhase) { phase in
            if phase == .active {
                model.refreshQuietly()
            }
        }
        .onDrop(of: [UTType.fileURL], isTargeted: $isDropTarget) { providers in
            handleDrop(providers)
        }
        .overlay {
            if isDropTarget {
                dropOverlay
            }
        }
        .sheet(isPresented: $model.showMount) {
            MountView(model: model)
        }
        .sheet(isPresented: $model.showCreate) {
            CreateVolumeView(model: model)
        }
        .sheet(isPresented: $model.showChange) {
            ChangePasswordView(model: model)
        }
        .sheet(isPresented: $model.showPermissions) {
            PermissionsView(model: model)
        }
    }

    private func handleDrop(_ providers: [NSItemProvider]) -> Bool {
        guard let provider = providers.first(where: {
            $0.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier)
        }) else { return false }

        provider.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil) { item, _ in
            let url: URL?
            if let value = item as? URL {
                url = value
            } else if let value = item as? NSURL {
                url = value as URL
            } else if let data = item as? Data {
                url = URL(dataRepresentation: data, relativeTo: nil)
            } else {
                url = nil
            }
            guard let url else { return }
            DispatchQueue.main.async {
                model.openVolume(url)
            }
        }
        return true
    }

    private var dropOverlay: some View {
        RoundedRectangle(cornerRadius: 16, style: .continuous)
            .strokeBorder(Color.accentColor, style: StrokeStyle(lineWidth: 3, dash: [8, 6]))
            .background(Color.accentColor.opacity(0.06))
            .overlay {
                Text("Drop a volume to mount")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(.secondary)
            }
            .allowsHitTesting(false)
            .padding(8)
    }

    // MARK: Header

    private var header: some View {
        HStack(spacing: 12) {
            appIcon
            VStack(alignment: .leading, spacing: 2) {
                Text("ykVera")
                    .font(.system(size: 28, weight: .bold))
                HStack(spacing: 6) {
                    Circle()
                        .fill(yubiKeyColor)
                        .frame(width: 7, height: 7)
                    Text(yubiKeyText)
                        .font(.system(size: 14))
                        .foregroundStyle(.secondary)
                }
                .help(model.yubiKey == .noPermission
                      ? "ykVera asks for Input Monitoring the first time you use the YubiKey."
                      : "")
            }
            Spacer()
            Text("Build \(BuildInfo.version)")
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var yubiKeyColor: Color {
        switch model.yubiKey {
        case .found: return .green
        case .notFound: return .red
        case .noPermission: return .gray
        }
    }

    private var yubiKeyText: String {
        switch model.yubiKey {
        case .found: return "YubiKey found"
        case .notFound: return "YubiKey not found"
        case .noPermission: return "YubiKey: Input Monitoring not granted"
        }
    }

    @ViewBuilder
    private var appIcon: some View {
        if let icon = NSApplication.shared.applicationIconImage {
            Image(nsImage: icon)
                .resizable()
                .interpolation(.high)
                .frame(width: 48, height: 48)
        } else {
            Image(systemName: "key.fill")
                .font(.system(size: 28))
                .foregroundStyle(.orange)
                .frame(width: 48, height: 48)
        }
    }

    private var permissionBanner: some View {
        HStack(spacing: 10) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 18))
                .foregroundStyle(.orange)
            VStack(alignment: .leading, spacing: 2) {
                Text(model.needsInputMonitoring
                     ? "Input Monitoring permission needed"
                     : "Network Volumes permission needed")
                    .font(.system(size: 14, weight: .semibold))
                Text("Open Permissions to fix it.")
                    .font(.system(size: 13))
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Button("Fix…") { model.openPermissions() }
                .buttonStyle(.borderedProminent)
                .tint(.orange)
        }
        .padding(12)
        .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(Color.orange.opacity(0.12)))
        .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).stroke(Color.orange.opacity(0.25)))
    }

    private var statusCard: some View {
        HStack(spacing: 10) {
            Image(systemName: statusIcon)
                .font(.system(size: 16))
                .foregroundStyle(statusColor)
            Text(model.status)
                .font(.system(size: 14))
                .lineLimit(5)
                .textSelection(.enabled)
            Spacer()
        }
        .card()
    }

    private var statusIsError: Bool {
        let lower = model.status.lowercased()
        return lower.contains("error") || lower.contains("denied") || lower.contains("fail") ||
            lower.contains("not permitted") || lower.contains("nessun file") || lower.contains("wrong")
    }

    private var statusColor: Color {
        if model.needsInputMonitoring || model.needsNetworkVolumes { return .orange }
        return statusIsError ? .red : .secondary
    }

    private var statusIcon: String {
        if model.needsInputMonitoring || model.needsNetworkVolumes { return "exclamationmark.triangle.fill" }
        return statusIsError ? "xmark.octagon.fill" : "info.circle"
    }

    // MARK: Actions

    private var actionRow: some View {
        HStack(spacing: 8) {
            DashboardButton("Create…", systemImage: "plus.circle") { model.openCreate() }
            DashboardButton("Mount", systemImage: "externaldrive.badge.plus", prominent: true) { model.openMount() }
            DashboardButton("Change password…", systemImage: "key") { model.openChangePassword() }
            DashboardButton("Permissions…", systemImage: "lock.shield") { model.openPermissions() }
        }
        .disabled(model.busy)
    }

    // MARK: Mounted volumes

    private var mountedCard: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Label("Mounted volumes", systemImage: "externaldrive")
                    .font(.system(size: 16, weight: .semibold))
                Spacer()
                Text("\(model.volumes.count)")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
            }
            if model.volumes.isEmpty {
                Text("None.")
                    .font(.system(size: 14))
                    .foregroundStyle(.secondary)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(model.volumes) { volume in
                            VStack(alignment: .leading, spacing: 2) {
                                Button {
                                    model.volumePath = volume.volume
                                } label: {
                                    Text(volume.volume)
                                        .font(.system(size: 13, design: .monospaced))
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                }
                                .buttonStyle(.plain)
                                if let points = volume.mountPoints, !points.isEmpty {
                                    Text(points.joined(separator: ", "))
                                        .font(.system(size: 13))
                                        .foregroundStyle(.secondary)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                            }
                            .padding(.vertical, 4)
                            Divider()
                        }
                    }
                    .padding(.bottom, 4)
                }
                .frame(minHeight: 70, maxHeight: 160)
            }
            if !model.volumes.isEmpty {
                Text("Unmount from Finder or with `ykvera unmount`.")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                    .padding(.top, 2)
            }
        }
        .card()
    }

    // MARK: Log

    private var logCard: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                showLog.toggle()
            } label: {
                HStack {
                    Label("Log", systemImage: "text.alignleft")
                        .font(.system(size: 16, weight: .semibold))
                    Spacer()
                    Text(logLineCount)
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                    Image(systemName: showLog ? "chevron.down" : "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(.secondary)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if showLog {
                ScrollView {
                    Text(model.logText.isEmpty ? "No messages." : model.logText)
                        .font(.system(size: 13, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8)
                }
                .frame(height: logHeight)
                .background(Color(nsColor: .textBackgroundColor))
                .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            } else {
                // Keep the pane's height when collapsed: resizing the window
                // here is what made the dashboard slide towards the center.
                Text("Log hidden")
                    .font(.system(size: 13))
                    .foregroundStyle(.tertiary)
                    .frame(maxWidth: .infinity, minHeight: logHeight)
                    .background(Color(nsColor: .textBackgroundColor).opacity(0.35))
                    .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            }
        }
        .card()
    }

    private var logLineCount: String {
        let count = model.logText.split(separator: "\n").count
        return count == 0 ? "" : "\(count) lines"
    }

    // Fixed so new log lines scroll inside the pane instead of resizing the window.
    private let logHeight: CGFloat = 160

    private var footer: some View {
        HStack(spacing: 12) {
            Spacer()
            Button {
                model.refresh()
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 14, weight: .semibold))
            }
            .buttonStyle(.borderless)
            .help("Refresh mounted volumes")
            .disabled(model.busy)
            Button("Quit") { NSApplication.shared.terminate(nil) }
        }
    }

}

// MARK: - Main button style

struct DashboardButton: View {
    let title: String
    let systemImage: String
    let prominent: Bool
    let action: () -> Void

    init(_ title: String, systemImage: String, prominent: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.systemImage = systemImage
        self.prominent = prominent
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                Image(systemName: systemImage)
                    .frame(width: 18)
                Text(title)
                    .lineLimit(1)
                    .minimumScaleFactor(0.9)
                Spacer(minLength: 0)
            }
            .font(.system(size: 15, weight: .medium))
        }
        .buttonStyle(DashboardButtonStyle(prominent: prominent))
    }
}

struct DashboardButtonStyle: ButtonStyle {
    let prominent: Bool
    @Environment(\.isEnabled) private var isEnabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .padding(.horizontal, 12)
            .frame(maxWidth: .infinity, minHeight: 38, alignment: .leading)
            .background(
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .fill(background)
                    .shadow(
                        color: Color.black.opacity(isEnabled ? (prominent ? 0.18 : 0.12) : 0),
                        radius: prominent ? 2 : 1.5,
                        x: 0,
                        y: 1
                    )
            )
            .overlay(
                RoundedRectangle(cornerRadius: 9, style: .continuous)
                    .stroke(border, lineWidth: 1)
            )
            .foregroundStyle(isEnabled ? Color.white : Color.secondary)
            .contentShape(RoundedRectangle(cornerRadius: 9, style: .continuous))
            .opacity(isEnabled ? (configuration.isPressed ? 0.78 : 1) : 0.65)
            .scaleEffect(configuration.isPressed && isEnabled ? 0.99 : 1)
    }

    private var background: Color {
        guard isEnabled else { return Color(nsColor: .quaternaryLabelColor).opacity(0.18) }
        return prominent ? Brand.orange : Brand.brown
    }

    private var border: Color {
        guard isEnabled else { return Color.primary.opacity(0.10) }
        return prominent ? Brand.orange.opacity(0.75) : Brand.brownBorder
    }
}

// MARK: - Cards

struct CardModifier: ViewModifier {
    func body(content: Content) -> some View {
        content
            .padding(12)
            .background(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(Color(nsColor: .controlBackgroundColor))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .stroke(Color.primary.opacity(0.08), lineWidth: 1)
            )
    }
}

extension View {
    func card() -> some View {
        modifier(CardModifier())
    }
}

// MARK: - Input fields

struct InputFieldModifier: ViewModifier {
    private static let fill = Color(nsColor: NSColor(name: NSColor.Name("ykveraInputField")) { appearance in
        let isDark = appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        return NSColor(calibratedWhite: isDark ? 0.32 : 0.86, alpha: 1)
    })

    func body(content: Content) -> some View {
        content
            .textFieldStyle(.plain)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .fill(Self.fill)
            )
            .overlay(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .strokeBorder(Color.primary.opacity(0.20), lineWidth: 1)
            )
    }
}

extension View {
    func inputFieldBackground() -> some View {
        modifier(InputFieldModifier())
    }
}

struct PasswordField: View {
    @Binding var text: String
    @State private var revealed = false

    var body: some View {
        HStack(spacing: 6) {
            Group {
                if revealed {
                    TextField("", text: $text)
                } else {
                    SecureField("", text: $text)
                }
            }
            .textFieldStyle(.plain)

            Button {
                revealed.toggle()
            } label: {
                Image(systemName: revealed ? "eye.slash" : "eye")
                    .foregroundStyle(.secondary)
                    .frame(width: 18)
            }
            .buttonStyle(.borderless)
            .help(revealed ? "Hide passphrase" : "Show passphrase")
        }
        .inputFieldBackground()
        .frame(maxWidth: .infinity)
    }
}

// MARK: - Sheets

struct SheetHeader: View {
    let icon: String
    let title: String

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: icon)
                .font(.system(size: 22))
                .foregroundStyle(.orange)
            Text(title)
                .font(.system(size: 24, weight: .bold))
            Spacer()
        }
    }
}

struct ProgressStatus: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let progress = model.progress {
                ProgressView(value: progress)
            } else {
                ProgressView()
                    .controlSize(.small)
            }
            Text(model.status)
                .font(.system(size: 14))
                .foregroundStyle(.secondary)
        }
    }
}

struct OperationStatus: View {
    @ObservedObject var model: AppModel

    var body: some View {
        if model.busy {
            ProgressStatus(model: model)
        } else if let error = model.errorMessage {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundStyle(.orange)
                Text(error)
                    .font(.system(size: 14))
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
            }
            .padding(10)
            .background(Color.orange.opacity(0.12))
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
    }
}

struct MountView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            SheetHeader(icon: "externaldrive.badge.plus", title: "Mount volume")

            Form {
                Section {
                    LabeledContent("File") {
                        HStack(spacing: 8) {
                            TextField("", text: $model.volumePath).inputFieldBackground()
                            Button("Choose…") { model.chooseVolume() }
                        }
                    }
                    Toggle("Use VeraCrypt password (no YubiKey)", isOn: $model.mountWithoutYubiKey)
                    if model.mountWithoutYubiKey {
                        LabeledContent("VeraCrypt password") {
                            PasswordField(text: $model.veraPassword)
                        }
                    } else {
                        Picker("YubiKey slot", selection: $model.slot) {
                            Text("Slot 1").tag(1)
                            Text("Slot 2").tag(2)
                        }
                        .pickerStyle(.radioGroup)
                        .horizontalRadioGroupLayout()
                    }
                    LabeledContent("PIM") {
                        TextField("", text: $model.pim).inputFieldBackground()
                    }
                    if !model.mountWithoutYubiKey {
                        LabeledContent("Passphrase (optional)") {
                            SecureField("", text: $model.passphrase).inputFieldBackground()
                        }
                    }
                    Toggle("Read-only", isOn: $model.readonly)
                } footer: {
                    if model.mountWithoutYubiKey {
                        Text("For stock VeraCrypt volumes, or to recover a ykVera volume with the password from “ykvera show-password”. The volume is not changed.")
                            .font(.system(size: 13))
                            .foregroundStyle(.secondary)
                    }
                }
                if model.needsNetworkVolumes {
                    Section {
                        PermissionWarning(model: model)
                    }
                }
            }
            .formStyle(.grouped)

            if model.selectedVolumeIsMounted {
                Label("This volume is already mounted. Unmount it or choose another one.", systemImage: "lock.fill")
                    .font(.system(size: 14))
                    .foregroundStyle(.orange)
            }

            OperationStatus(model: model)

            HStack {
                Spacer()
                Button("Cancel") { model.showMount = false }
                    .disabled(model.busy)
                Button("Mount") { model.mount() }
                    .buttonStyle(.borderedProminent)
                    .tint(.orange)
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy || model.volumePath.isEmpty || model.selectedVolumeIsMounted ||
                              (model.mountWithoutYubiKey && model.veraPassword.isEmpty))
            }
        }
        .font(.system(size: 15))
        .padding(20)
        .frame(width: 540)
        .onDisappear { model.resetMountWithoutYubiKey() }
    }
}

struct CreateVolumeView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            SheetHeader(icon: "plus.circle", title: "Create volume")

            Form {
                Section {
                    LabeledContent("File") {
                        HStack(spacing: 8) {
                            TextField("", text: $model.createPath).inputFieldBackground()
                            Button("Choose…") { model.chooseCreatePath() }
                        }
                    }
                    HStack(spacing: 8) {
                        Text("Size")
                        TextField("", text: $model.createSize).inputFieldBackground()
                            .frame(width: 80)
                        Picker("Unit", selection: $model.createUnit) {
                            Text("MB").tag("MB")
                            Text("GB").tag("GB")
                        }
                        .labelsHidden()
                        .frame(width: 80)
                        Text("PIM")
                            .padding(.leading, 8)
                        TextField("", text: $model.pim).inputFieldBackground()
                            .frame(width: 110)
                    }
                    Picker("YubiKey slot", selection: $model.slot) {
                        Text("Slot 1").tag(1)
                        Text("Slot 2").tag(2)
                    }
                    .pickerStyle(.radioGroup)
                    .horizontalRadioGroupLayout()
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
                    LabeledContent("Label") {
                        TextField("", text: $model.createLabel).inputFieldBackground()
                    }
                    Toggle("Quick format (skip encrypted-zero fill)", isOn: $model.createQuick)
                    Toggle("Container only (no filesystem)", isOn: $model.createNoFormat)
                    LabeledContent("Passphrase (optional)") {
                        PasswordField(text: $model.createPassphrase)
                    }
                    LabeledContent("Repeat passphrase") {
                        PasswordField(text: $model.createPassphraseConfirm)
                    }
                    if !model.createPassphrase.isEmpty || !model.createPassphraseConfirm.isEmpty {
                        if !model.createPassphrasesMatch {
                            Text("Passphrases do not match.")
                                .font(.system(size: 13))
                                .foregroundStyle(.red)
                        }
                    }
                }
                if model.needsNetworkVolumes {
                    Section {
                        PermissionWarning(model: model)
                    }
                }
            }
            .formStyle(.grouped)

            Text("For a mountable raw volume use exFAT or HFS+. APFS raw containers may not mount.")
                .font(.system(size: 14))
                .foregroundStyle(.secondary)

            if model.createPathExists && !model.busy {
                Label("That file already exists. Choose another name.", systemImage: "exclamationmark.triangle.fill")
                    .font(.system(size: 14))
                    .foregroundStyle(.orange)
            }

            OperationStatus(model: model)

            HStack {
                Spacer()
                Button("Cancel") { model.showCreate = false }
                    .disabled(model.busy)
                Button("Create") { model.createVolume() }
                    .buttonStyle(.borderedProminent)
                    .tint(.orange)
                    .keyboardShortcut(.defaultAction)
                    .disabled(model.busy || model.createPath.isEmpty || model.createPathExists || !model.createPassphrasesMatch)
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
        VStack(alignment: .leading, spacing: 14) {
            SheetHeader(icon: "key", title: "Change password")

            Form {
                Section {
                    LabeledContent("Volume file") {
                        HStack(spacing: 8) {
                            TextField("", text: $model.volumePath).inputFieldBackground()
                            Button("Choose…") { model.chooseVolume() }
                        }
                    }
                    if model.changeCurrentUsesYubiKey || model.changeNewUsesYubiKey {
                        Picker("YubiKey slot", selection: $model.slot) {
                            Text("Slot 1").tag(1)
                            Text("Slot 2").tag(2)
                        }
                        .pickerStyle(.radioGroup)
                        .horizontalRadioGroupLayout()
                    }
                    LabeledContent("PIM") {
                        TextField("", text: $model.pim).inputFieldBackground()
                    }
                }
                Section("Current access") {
                    Picker("Unlocked with", selection: $model.changeCurrentUsesYubiKey) {
                        Text("YubiKey").tag(true)
                        Text("VeraCrypt password").tag(false)
                    }
                    .pickerStyle(.radioGroup)
                    .horizontalRadioGroupLayout()
                    if model.changeCurrentUsesYubiKey {
                        LabeledContent("Current passphrase (if any)") {
                            SecureField("", text: $model.changeCurrentPassphrase).inputFieldBackground()
                        }
                    } else {
                        LabeledContent("Current VeraCrypt password") {
                            PasswordField(text: $model.changeCurrentPassword)
                        }
                    }
                }
                Section("New access") {
                    Picker("Unlock with", selection: $model.changeNewUsesYubiKey) {
                        Text("YubiKey").tag(true)
                        Text("VeraCrypt password").tag(false)
                    }
                    .pickerStyle(.radioGroup)
                    .horizontalRadioGroupLayout()
                    .disabled(model.selectedVolumeIsMounted)
                    if model.changeNewUsesYubiKey {
                        Picker("New passphrase", selection: $model.changeMode) {
                            ForEach(newPassphraseModes) { mode in
                                Text(newPassphraseTitle(mode)).tag(mode)
                            }
                        }
                        .pickerStyle(.radioGroup)
                        .disabled(model.selectedVolumeIsMounted)
                        if model.changeMode == .setNew {
                            LabeledContent("New passphrase") {
                                SecureField("", text: $model.changeNewPassphrase).inputFieldBackground()
                            }
                            LabeledContent("Repeat new passphrase") {
                                SecureField("", text: $model.changeConfirmPassphrase).inputFieldBackground()
                            }
                        }
                    } else {
                        LabeledContent("New VeraCrypt password") {
                            PasswordField(text: $model.changeNewPassword)
                        }
                        LabeledContent("Repeat new password") {
                            PasswordField(text: $model.changeNewPasswordConfirm)
                        }
                        if !model.changeNewPassword.isEmpty, let problem = model.changeNewPasswordProblem {
                            Text(problem)
                                .font(.system(size: 13))
                                .foregroundStyle(.red)
                        } else if model.changeNewPasswordIsWeak {
                            Text("Shorter than \(AppModel.weakPasswordLength) characters: VeraCrypt considers this password weak.")
                                .font(.system(size: 13))
                                .foregroundStyle(.orange)
                        }
                        if model.changeReleasesYubiKey {
                            Toggle("I understand: the volume will no longer need the YubiKey. Anyone with this password can open it.",
                                   isOn: $model.changeReleaseConfirmed)
                        }
                    }
                    LabeledContent("New PIM (empty = keep)") {
                        TextField("", text: $model.changeNewPIM).inputFieldBackground()
                    }
                }
                if model.needsNetworkVolumes {
                    Section {
                        PermissionWarning(model: model)
                    }
                }
            }
            .formStyle(.grouped)

            Text(changeFootnote)
                .font(.system(size: 14))
                .foregroundStyle(.secondary)

            if model.selectedVolumeIsMounted {
                Label("Unmount the volume before changing its password or removing the passphrase.", systemImage: "lock.fill")
                    .font(.system(size: 14))
                    .foregroundStyle(.orange)
            }

            OperationStatus(model: model)

            HStack {
                Spacer()
                Button("Cancel") { model.showChange = false }
                    .disabled(model.busy)
                Button("Change") { model.changePassword() }
                    .buttonStyle(.borderedProminent)
                    .tint(.orange)
                    .keyboardShortcut(.defaultAction)
                    .disabled(!model.canChangePassword)
            }
        }
        .font(.system(size: 15))
        .padding(20)
        .frame(width: 620)
        .onDisappear { model.clearChangePasswords() }
    }

    /// A volume adopted from a VeraCrypt password has no passphrase to keep
    /// or remove: offer None (stored as .keep) or Set new.
    private var newPassphraseModes: [ChangeMode] {
        model.changeCurrentUsesYubiKey ? ChangeMode.allCases : [.keep, .setNew]
    }

    private func newPassphraseTitle(_ mode: ChangeMode) -> String {
        if !model.changeCurrentUsesYubiKey && mode == .keep { return "None" }
        return mode.title
    }

    private var changeFootnote: String {
        switch (model.changeCurrentUsesYubiKey, model.changeNewUsesYubiKey) {
        case (true, true):
            return "The current passphrase is kept unless you choose Set new or Remove."
        case (false, true):
            return "Adopt: the volume will need the YubiKey, and its VeraCrypt password will no longer open it."
        case (true, false):
            return "Release: the volume will open with the VeraCrypt password alone, in ykVera or stock VeraCrypt."
        case (false, false):
            return "Changes the VeraCrypt password. The YubiKey is not used."
        }
    }
}

struct PermissionsView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            SheetHeader(icon: "lock.shield", title: "Permissions")
            Text("macOS grants these per app and per user account. Restart ykVera after changing them.")
                .font(.system(size: 14))
                .foregroundStyle(.secondary)

            Form {
                Section("Input Monitoring") {
                    HStack(spacing: 8) {
                        Image(systemName: model.inputMonitoring ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                            .foregroundStyle(model.inputMonitoring ? .green : .orange)
                        Text(model.inputMonitoring ? "Granted" : "Not granted")
                        Spacer()
                        Button("Open Settings") { model.openInputMonitoringSettings() }
                        Button("Recheck") { model.recheckPermissions() }
                    }
                    Button("Test YubiKey slot 1") { model.testPermissionsAndYubiKey() }
                        .disabled(model.busy)
                    Text("Needed to talk to the YubiKey over HID. ykVera asks for it the first time you use the YubiKey; mounting with a VeraCrypt password does not need it.")
                        .font(.system(size: 13))
                        .foregroundStyle(.secondary)
                }
                Section("Network Volumes") {
                    HStack(spacing: 8) {
                        Image(systemName: "folder.badge.questionmark")
                            .foregroundStyle(model.needsNetworkVolumes ? .orange : .secondary)
                        Text(model.needsNetworkVolumes ? "Needed by FUSE-T" : "Checked on first mount/create")
                        Spacer()
                        Button("Open Files and Folders Settings") { model.openFilesSettings() }
                    }
                    Text("FUSE-T exposes the decrypted image as a network volume.")
                        .font(.system(size: 13))
                        .foregroundStyle(.secondary)
                }
            }
            .formStyle(.grouped)

            if model.busy {
                ProgressView().controlSize(.small)
            }
            Text(model.status)
                .font(.system(size: 14))
                .foregroundStyle(.secondary)
                .lineLimit(4)

            HStack {
                Spacer()
                Button("Close") { model.showPermissions = false }
                    .buttonStyle(.borderedProminent)
                    .tint(.orange)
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
        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
    }
}

// MARK: - Window anchoring

/// Keeps the top edge of the window fixed when SwiftUI resizes it because the
/// Log disclosure opens or closes. Without this, AppKit keeps the bottom edge
/// and the dashboard appears to slide down.
struct WindowTopAnchor: NSViewRepresentable {
    final class Coordinator {
        private weak var window: NSWindow?
        private var lastTop: CGFloat = 0
        private var adjusting = false
        private var resizeObserver: NSObjectProtocol?
        private var moveObserver: NSObjectProtocol?
        private var moveWorkItem: DispatchWorkItem?
        private var correctionWorkItem: DispatchWorkItem?

        func attach(to window: NSWindow?) {
            guard let window, self.window !== window else { return }
            detach()
            self.window = window
            lastTop = window.frame.maxY
            resizeObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didResizeNotification,
                object: window,
                queue: .main
            ) { [weak self] note in
                self?.windowDidResize(note)
            }
            moveObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.didMoveNotification,
                object: window,
                queue: .main
            ) { [weak self] note in
                self?.windowDidMove(note)
            }
        }

        private func detach() {
            moveWorkItem?.cancel()
            moveWorkItem = nil
            correctionWorkItem?.cancel()
            correctionWorkItem = nil
            if let resizeObserver {
                NotificationCenter.default.removeObserver(resizeObserver)
            }
            if let moveObserver {
                NotificationCenter.default.removeObserver(moveObserver)
            }
            resizeObserver = nil
            moveObserver = nil
            window = nil
        }

        private func windowDidResize(_ note: Notification) {
            guard !adjusting, let window = note.object as? NSWindow else { return }
            // A content-size change can post didMove before didResize. Ignore
            // that move: lastTop must still be the pre-resize top.
            moveWorkItem?.cancel()
            moveWorkItem = nil
            guard !window.styleMask.contains(.fullScreen) else {
                lastTop = window.frame.maxY
                return
            }
            let top = window.frame.maxY
            guard abs(top - lastTop) > 0.5 else {
                lastTop = top
                return
            }
            adjusting = true
            var frame = window.frame
            frame.origin.y += lastTop - top
            window.setFrame(frame, display: true)
            adjusting = false
            lastTop = window.frame.maxY
            correctAfterAnimation(top: lastTop)
        }

        /// AppKit may recenter a content-sized window after the resize
        /// animation. Run once more after it settles, still keeping the top.
        private func correctAfterAnimation(top: CGFloat) {
            correctionWorkItem?.cancel()
            let item = DispatchWorkItem { [weak self] in
                guard let self, !self.adjusting, let window = self.window else { return }
                let current = window.frame.maxY
                guard abs(current - top) > 0.5 else { return }
                self.adjusting = true
                var frame = window.frame
                frame.origin.y += top - current
                window.setFrame(frame, display: true)
                self.adjusting = false
                self.lastTop = window.frame.maxY
            }
            correctionWorkItem = item
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.25, execute: item)
        }

        private func windowDidMove(_ note: Notification) {
            guard !adjusting, let window = note.object as? NSWindow else { return }
            // A user move must update the anchor. Debounce it so a resize that
            // posts didMove + didResize in that order is not mistaken for a
            // move and does not defeat the top anchor.
            moveWorkItem?.cancel()
            let top = window.frame.maxY
            let item = DispatchWorkItem { [weak self] in
                guard let self, !self.adjusting else { return }
                self.lastTop = top
            }
            moveWorkItem = item
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.15, execute: item)
        }

        deinit {
            detach()
        }
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeNSView(context: Context) -> NSView {
        let view = NSView(frame: .zero)
        let coordinator = context.coordinator
        DispatchQueue.main.async {
            if let window = view.window {
                coordinator.attach(to: window)
            } else {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) {
                    coordinator.attach(to: view.window)
                }
            }
        }
        return view
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        let coordinator = context.coordinator
        DispatchQueue.main.async {
            coordinator.attach(to: nsView.window)
        }
    }
}
