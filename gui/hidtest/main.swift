// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import Foundation

// Development harness for YubiKeyHID.swift. It is not part of the app bundle.
//
//   yk-hidtest [slot] [challenge-hex]
//
// With no challenge it uses 64 zero bytes, which is enough to verify that the
// frame, touch wait and response CRC work.

func hexBytes(_ text: String) -> [UInt8]? {
    let clean = text.filter { !$0.isWhitespace }
    guard !clean.isEmpty, clean.count % 2 == 0 else {
        return nil
    }
    var result: [UInt8] = []
    var index = clean.startIndex
    while index < clean.endIndex {
        let next = clean.index(index, offsetBy: 2)
        guard let byte = UInt8(clean[index..<next], radix: 16) else {
            return nil
        }
        result.append(byte)
        index = next
    }
    return result
}

func hexString(_ bytes: [UInt8]) -> String {
    bytes.map { String(format: "%02x", $0) }.joined()
}

let arguments = CommandLine.arguments
let slot = arguments.count > 1 ? (Int(arguments[1]) ?? 2) : 2
let challenge: [UInt8]
if arguments.count > 2 {
    guard let parsed = hexBytes(arguments[2]) else {
        FileHandle.standardError.write(Data("invalid challenge hex\n".utf8))
        exit(2)
    }
    challenge = parsed
} else {
    challenge = [UInt8](repeating: 0, count: 64)
}

print("input monitoring: \(YubiKeyHID.inputMonitoringGranted() ? "granted" : "not granted")")
if !YubiKeyHID.inputMonitoringGranted() {
    YubiKeyHID.requestInputMonitoring()
}

let hid = YubiKeyHID()
do {
    let response = try hid.challengeResponse(slot: slot, challenge: challenge) {
        FileHandle.standardError.write(Data("Touch your YubiKey.\n".utf8))
    }
    print(hexString(response))
} catch {
    FileHandle.standardError.write(Data("error: \(error.localizedDescription)\n".utf8))
    exit(1)
}
