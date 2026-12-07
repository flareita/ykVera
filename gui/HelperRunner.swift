// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import Foundation

struct GuiRequest: Encodable {
    var action: String
    var file: String?
    var slot: Int = 1
    var pim: Int = 0
    var passphrase: String?
    var readonly: Bool?
    var mountpoint: String?
    var force: Bool?
    var size: Int64?
    var cipher: String?
    var fs: String?
    var label: String?
    var quick: Bool?
    var noFormat: Bool?
    var newPassphrase: String?
    var removePassphrase: Bool?
    var newPIM: Int?
    /// Unlock with a typed VeraCrypt password instead of the YubiKey.
    var noYubiKey: Bool?
    var password: String?
    /// change-password: the new password is a typed VeraCrypt password.
    var newNoYubiKey: Bool?
    var newPassword: String?

    enum CodingKeys: String, CodingKey {
        case action, file, slot, pim, passphrase, readonly, mountpoint, force
        case size, cipher, fs, label, quick, password
        case noFormat = "no_format"
        case newPassphrase = "new_passphrase"
        case removePassphrase = "remove_passphrase"
        case newPIM = "new_pim"
        case noYubiKey = "no_yubikey"
        case newNoYubiKey = "new_no_yubikey"
        case newPassword = "new_password"
    }
}

struct GuiVolume: Decodable, Identifiable {
    let volume: String
    let pid: Int?
    let dev: String?
    let mountPoints: [String]?
    let readOnly: Bool?

    var id: String { volume }

    enum CodingKeys: String, CodingKey {
        case volume, pid, dev
        case mountPoints = "mount_points"
        case readOnly = "read_only"
    }
}

struct HelperEvent: Decodable {
    let event: String?
    let text: String?
    let done: Int64?
    let total: Int64?
    let slot: Int?
    let challenge: String?
    let ok: Bool?
    let error: String?
    let updated: Bool?
    let state: GuiVolume?
    let volumes: [GuiVolume]?
}

enum HelperError: LocalizedError {
    case helperMissing
    case launch(String)
    case exited(String)
    case noResponse

    var errorDescription: String? {
        switch self {
        case .helperMissing:
            return "The bundled ykvera-helper is missing from the app."
        case .launch(let message):
            return "Cannot start ykvera-helper: \(message)"
        case .exited(let message):
            return "ykvera-helper exited: \(message)"
        case .noResponse:
            return "ykvera-helper exited without a result."
        }
    }
}

/// Runs `ykvera-helper __gui`, writes one JSON request, reads NDJSON events and
/// answers HID challenge requests with the Swift YubiKey implementation.
final class HelperRunner {
    private let explicitHelperURL: URL?
    private let queue = DispatchQueue(label: "it.flare.ykvera.helper")
    private var process: Process?
    private var input: FileHandle?
    private var finished = false

    init(helperURL: URL? = nil) {
        self.explicitHelperURL = helperURL
    }

    func run(
        _ request: GuiRequest,
        onEvent: @escaping (HelperEvent) -> Void,
        onLog: @escaping (String) -> Void,
        onHIDStatus: @escaping (String) -> Void,
        completion: @escaping (Result<HelperEvent, Error>) -> Void
    ) {
        guard let helper = helperURL() else {
            completion(.failure(HelperError.helperMissing))
            return
        }

        let process = Process()
        process.executableURL = helper
        process.arguments = ["__gui"]

        let inputPipe = Pipe()
        let outputPipe = Pipe()
        let errorPipe = Pipe()
        process.standardInput = inputPipe
        process.standardOutput = outputPipe
        process.standardError = errorPipe
        self.process = process
        self.input = inputPipe.fileHandleForWriting

        do {
            try process.run()
        } catch {
            completion(.failure(HelperError.launch(error.localizedDescription)))
            return
        }

        guard let requestData = try? JSONEncoder().encode(request) else {
            completion(.failure(HelperError.launch("cannot encode the request")))
            return
        }
        queue.async {
            try? self.input?.write(contentsOf: requestData + Data([0x0a]))

            let errorQueue = DispatchQueue(label: "it.flare.ykvera.helper.stderr")
            errorQueue.async {
                Self.readLines(from: errorPipe.fileHandleForReading) { line in
                    onLog(line)
                }
            }
            self.readOutput(
                from: outputPipe.fileHandleForReading,
                process: process,
                onEvent: onEvent,
                onLog: onLog,
                onHIDStatus: onHIDStatus,
                completion: completion
            )
        }
    }

    private func helperURL() -> URL? {
        if let explicitHelperURL {
            return explicitHelperURL
        }
        if let url = Bundle.main.url(forAuxiliaryExecutable: "ykvera-helper") {
            return url
        }
        let fallback = Bundle.main.bundleURL
            .appendingPathComponent("Contents/MacOS/ykvera-helper")
        return FileManager.default.fileExists(atPath: fallback.path) ? fallback : nil
    }

    private static func readLines(from handle: FileHandle, onLine: @escaping (String) -> Void) {
        var buffer = Data()
        while true {
            let data = handle.availableData
            if data.isEmpty {
                break
            }
            buffer.append(data)
            while let index = buffer.firstIndex(of: 0x0a) {
                // Copy before mutating, and remove by range: Data keeps a
                // non-zero startIndex after removeFirst, so index+1 is not a
                // count once the first line has been removed.
                let line = buffer.subdata(in: buffer.startIndex..<index)
                buffer.removeSubrange(buffer.startIndex...index)
                if let text = String(data: line, encoding: .utf8)?
                    .trimmingCharacters(in: .whitespacesAndNewlines),
                   !text.isEmpty {
                    onLine(text)
                }
            }
        }
        if let text = String(data: buffer, encoding: .utf8)?
            .trimmingCharacters(in: .whitespacesAndNewlines),
           !text.isEmpty {
            onLine(text)
        }
    }

    private func readOutput(
        from handle: FileHandle,
        process: Process,
        onEvent: @escaping (HelperEvent) -> Void,
        onLog: @escaping (String) -> Void,
        onHIDStatus: @escaping (String) -> Void,
        completion: @escaping (Result<HelperEvent, Error>) -> Void
    ) {
        var buffer = Data()
        var lastError = ""
        while true {
            let data = handle.availableData
            if data.isEmpty {
                break
            }
            buffer.append(data)
            while let index = buffer.firstIndex(of: 0x0a) {
                let line = buffer.subdata(in: buffer.startIndex..<index)
                buffer.removeSubrange(buffer.startIndex...index)
                handleLine(
                    line,
                    process: process,
                    onEvent: onEvent,
                    onLog: onLog,
                    onHIDStatus: onHIDStatus,
                    lastError: &lastError,
                    completion: completion
                )
            }
        }
        if !buffer.isEmpty {
            handleLine(
                buffer,
                process: process,
                onEvent: onEvent,
                onLog: onLog,
                onHIDStatus: onHIDStatus,
                lastError: &lastError,
                completion: completion
            )
        }
        finishIfNeeded(
            process: process,
            result: .failure(HelperError.exited(lastError.isEmpty ? "no result" : lastError)),
            completion: completion
        )
    }

    private func handleLine(
        _ line: Data,
        process: Process,
        onEvent: @escaping (HelperEvent) -> Void,
        onLog: @escaping (String) -> Void,
        onHIDStatus: @escaping (String) -> Void,
        lastError: inout String,
        completion: @escaping (Result<HelperEvent, Error>) -> Void
    ) {
        guard !line.isEmpty,
              let event = try? JSONDecoder().decode(HelperEvent.self, from: line) else {
            if let text = String(data: line, encoding: .utf8) {
                onLog(text)
            }
            return
        }

        if event.event == "hid" {
            answerHID(event, onHIDStatus: onHIDStatus, lastError: &lastError)
            return
        }
        if event.event == "progress" || event.event == "status" {
            onEvent(event)
            return
        }
        if event.ok != nil {
            if let error = event.error {
                lastError = error
            }
            finishIfNeeded(process: process, result: .success(event), completion: completion)
            return
        }
        onEvent(event)
    }

    private func answerHID(
        _ event: HelperEvent,
        onHIDStatus: @escaping (String) -> Void,
        lastError: inout String
    ) {
        guard let slot = event.slot,
              let encoded = event.challenge,
              let challenge = Data(base64Encoded: encoded) else {
            writeHIDError("invalid HID request from ykvera-helper")
            return
        }
        do {
            let message = "Touch your YubiKey (slot \(slot))..."
            onHIDStatus(message)
            let hid = YubiKeyHID()
            let response = try hid.challengeResponse(slot: slot, challenge: [UInt8](challenge)) {
                onHIDStatus(message)
            }
            writeJSON(["hid_response": Data(response).base64EncodedString()])
        } catch {
            lastError = error.localizedDescription
            writeHIDError(error.localizedDescription)
        }
    }

    private func writeHIDError(_ message: String) {
        writeJSON(["hid_error": message])
    }

    private func writeJSON(_ object: [String: String]) {
        guard let data = try? JSONSerialization.data(withJSONObject: object) else {
            return
        }
        try? input?.write(contentsOf: data + Data([0x0a]))
    }

    private func finishIfNeeded(
        process: Process,
        result: Result<HelperEvent, Error>,
        completion: @escaping (Result<HelperEvent, Error>) -> Void
    ) {
        guard !finished else { return }
        finished = true
        input?.closeFile()
        input = nil
        process.waitUntilExit()
        completion(result)
    }
}
