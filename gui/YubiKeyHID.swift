// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import Foundation
import IOKit
import IOKit.hid

enum YubiKeyError: LocalizedError {
    case permissionDenied
    case noKey
    case multipleKeys
    case invalidSlot(Int)
    case invalidChallenge(Int)
    case timeout
    case keyBusy
    case crcMismatch
    case shortResponse
    case responseInterrupted
    case io(String)

    var errorDescription: String? {
        switch self {
        case .permissionDenied:
            return "macOS denied access to the YubiKey (Input Monitoring permission). Grant it to ykVera in System Settings > Privacy & Security > Input Monitoring, then restart the app."
        case .noKey:
            return "No YubiKey found. Enable its OTP interface and plug it in."
        case .multipleKeys:
            return "More than one YubiKey is connected; plug in only the one to use."
        case .invalidSlot(let slot):
            return "YubiKey slot must be 1 or 2, got \(slot)."
        case .invalidChallenge(let count):
            return "Challenge must be 1...64 bytes, got \(count)."
        case .timeout:
            return "Timed out waiting for the YubiKey (slot not configured for HMAC-SHA1 challenge-response, or no touch)."
        case .keyBusy:
            return "The YubiKey stayed busy."
        case .crcMismatch:
            return "YubiKey response CRC mismatch."
        case .shortResponse:
            return "Short response from the YubiKey."
        case .responseInterrupted:
            return "YubiKey response interrupted."
        case .io(let message):
            return message
        }
    }
}

/// What the dashboard indicator shows. More than one key counts as notFound,
/// as for the operations themselves.
enum YubiKeyPresence: Equatable {
    case noPermission
    case found
    case notFound
}

/// The macOS side of the YubiKey OTP HMAC-SHA1 challenge-response protocol.
/// This is a port of internal/yk/proto.go; the Go CLI keeps its own copy.
final class YubiKeyHID {
    private var manager: IOHIDManager?
    private var device: IOHIDDevice?

    private let reportSize = 8
    private let dataPerReport = 7
    private let payloadLength = 64
    private let frameLength = 70
    private let slotWriteFlag: UInt8 = 0x80
    private let respPendingFlag: UInt8 = 0x40
    private let respTimeoutWait: UInt8 = 0x20
    private let sequenceMask: UInt8 = 0x1f
    private let dummyReport: UInt8 = 0x8f
    private let cmdSlot1: UInt8 = 0x30
    private let cmdSlot2: UInt8 = 0x38
    private let hmacLength = 20
    private let crcOKResult: UInt16 = 0xf0b8
    private let writeTimeout: TimeInterval = 1.15
    private let responseTimeout: TimeInterval = 1.5
    private let touchTimeout: TimeInterval = 20.0

    static func inputMonitoringGranted() -> Bool {
        IOHIDCheckAccess(kIOHIDRequestTypeListenEvent) == kIOHIDAccessTypeGranted
    }

    /// Shows the system Input Monitoring prompt if the app is not authorized.
    static func requestInputMonitoring() {
        _ = IOHIDRequestAccess(kIOHIDRequestTypeListenEvent)
    }

    /// Lightweight presence check for the dashboard poll. It only enumerates
    /// the YubiKey's OTP HID interface; it does not open the device or send a
    /// challenge, so it cannot trigger a touch request. It never asks for
    /// Input Monitoring: without it the state is .noPermission.
    static func presence() -> YubiKeyPresence {
        guard inputMonitoringGranted() else { return .noPermission }
        return isPresent() ? .found : .notFound
    }

    static func isPresent() -> Bool {
        guard inputMonitoringGranted() else { return false }

        let mgr = IOHIDManagerCreate(kCFAllocatorDefault, IOOptionBits(kIOHIDOptionsTypeNone))
        let matching: [String: Any] = [kIOHIDVendorIDKey as String: 0x1050]
        IOHIDManagerSetDeviceMatching(mgr, matching as CFDictionary)
        guard let runLoop = CFRunLoopGetCurrent() else {
            IOHIDManagerClose(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
            return false
        }
        IOHIDManagerScheduleWithRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
        let openResult = IOHIDManagerOpen(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
        if openResult != kIOReturnSuccess {
            IOHIDManagerUnscheduleFromRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
            IOHIDManagerClose(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
            return false
        }
        CFRunLoopRunInMode(CFRunLoopMode.defaultMode, 0.1, true)

        var count = 0
        if let set = IOHIDManagerCopyDevices(mgr) {
            let devices = (set as NSSet).allObjects as? [IOHIDDevice] ?? []
            for dev in devices {
                let page = (IOHIDDeviceGetProperty(dev, kIOHIDPrimaryUsagePageKey as CFString) as? NSNumber)?.intValue
                let usage = (IOHIDDeviceGetProperty(dev, kIOHIDPrimaryUsageKey as CFString) as? NSNumber)?.intValue
                if page == 0x01 && usage == 0x06 {
                    count += 1
                }
            }
        }

        IOHIDManagerUnscheduleFromRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
        IOHIDManagerClose(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
        return count == 1
    }

    deinit {
        close()
    }

    func close() {
        if let device {
            IOHIDDeviceClose(device, IOOptionBits(kIOHIDOptionsTypeNone))
            self.device = nil
        }
        if let manager {
            if let runLoop = CFRunLoopGetCurrent() {
                IOHIDManagerUnscheduleFromRunLoop(manager, runLoop, CFRunLoopMode.defaultMode.rawValue)
            }
            IOHIDManagerClose(manager, IOOptionBits(kIOHIDOptionsTypeNone))
            self.manager = nil
        }
    }

    private func ioMessage(_ code: IOReturn) -> String {
        if let text = mach_error_string(code) {
            return String(cString: text)
        }
        return String(format: "IOReturn 0x%08x", code)
    }

    private func mapIOError(_ code: IOReturn) -> YubiKeyError {
        if code == kIOReturnNotPermitted {
            return .permissionDenied
        }
        return .io("YubiKey HID error: \(ioMessage(code))")
    }

    private func open() throws {
        if device != nil {
            return
        }
        let mgr = IOHIDManagerCreate(kCFAllocatorDefault, IOOptionBits(kIOHIDOptionsTypeNone))
        let matching: [String: Any] = [kIOHIDVendorIDKey as String: 0x1050]
        IOHIDManagerSetDeviceMatching(mgr, matching as CFDictionary)
        guard let runLoop = CFRunLoopGetCurrent() else {
            throw YubiKeyError.io("Cannot get the current run loop.")
        }
        IOHIDManagerScheduleWithRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
        let openResult = IOHIDManagerOpen(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
        if openResult != kIOReturnSuccess {
            IOHIDManagerUnscheduleFromRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
            throw mapIOError(openResult)
        }
        CFRunLoopRunInMode(CFRunLoopMode.defaultMode, 0.1, true)

        guard let set = IOHIDManagerCopyDevices(mgr) else {
            IOHIDManagerUnscheduleFromRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
            IOHIDManagerClose(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
            throw YubiKeyError.noKey
        }
        let devices = (set as NSSet).allObjects as! [IOHIDDevice]
        var matches: [IOHIDDevice] = []
        for dev in devices {
            let page = (IOHIDDeviceGetProperty(dev, kIOHIDPrimaryUsagePageKey as CFString) as? NSNumber)?.intValue
            let usage = (IOHIDDeviceGetProperty(dev, kIOHIDPrimaryUsageKey as CFString) as? NSNumber)?.intValue
            if page == 0x01 && usage == 0x06 {
                matches.append(dev)
            }
        }
        if matches.isEmpty {
            IOHIDManagerUnscheduleFromRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
            IOHIDManagerClose(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
            throw YubiKeyError.noKey
        }
        if matches.count > 1 {
            IOHIDManagerUnscheduleFromRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
            IOHIDManagerClose(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
            throw YubiKeyError.multipleKeys
        }

        let dev = matches[0]
        let deviceResult = IOHIDDeviceOpen(dev, IOOptionBits(kIOHIDOptionsTypeNone))
        if deviceResult != kIOReturnSuccess {
            IOHIDManagerUnscheduleFromRunLoop(mgr, runLoop, CFRunLoopMode.defaultMode.rawValue)
            IOHIDManagerClose(mgr, IOOptionBits(kIOHIDOptionsTypeNone))
            throw mapIOError(deviceResult)
        }
        self.manager = mgr
        self.device = dev
    }

    private func getFeature() throws -> [UInt8] {
        guard let device else {
            throw YubiKeyError.io("The YubiKey is not open.")
        }
        var report = [UInt8](repeating: 0, count: reportSize)
        var length = CFIndex(reportSize)
        let result = report.withUnsafeMutableBufferPointer { buffer in
            IOHIDDeviceGetReport(device, kIOHIDReportTypeFeature, 0, buffer.baseAddress!, &length)
        }
        if result != kIOReturnSuccess {
            throw mapIOError(result)
        }
        if length < CFIndex(reportSize) {
            throw YubiKeyError.io("Short feature report (\(length) bytes).")
        }
        return report
    }

    private func setFeature(_ report: [UInt8]) throws {
        guard let device else {
            throw YubiKeyError.io("The YubiKey is not open.")
        }
        let result = report.withUnsafeBufferPointer { buffer in
            IOHIDDeviceSetReport(device, kIOHIDReportTypeFeature, 0, buffer.baseAddress!, CFIndex(report.count))
        }
        if result != kIOReturnSuccess {
            throw mapIOError(result)
        }
    }

    private func waitWritable() throws {
        let deadline = Date().addingTimeInterval(writeTimeout)
        while true {
            let report = try getFeature()
            if report[7] & slotWriteFlag == 0 {
                return
            }
            if Date() > deadline {
                throw YubiKeyError.keyBusy
            }
            Thread.sleep(forTimeInterval: 0.01)
        }
    }

    private func writeFrame(_ frame: [UInt8]) throws {
        var sequence: UInt8 = 0
        var offset = 0
        while offset < frameLength {
            let chunk = Array(frame[offset..<(offset + dataPerReport)])
            let last = offset + dataPerReport >= frameLength
            if sequence != 0 && !last && chunk.allSatisfy({ $0 == 0 }) {
                sequence += 1
                offset += dataPerReport
                continue
            }
            var report = [UInt8](repeating: 0, count: reportSize)
            for (index, byte) in chunk.enumerated() {
                report[index] = byte
            }
            report[7] = slotWriteFlag | sequence
            try waitWritable()
            try setFeature(report)
            sequence += 1
            offset += dataPerReport
        }
    }

    private func readResponse(want: Int, onTouch: @escaping () -> Void) throws -> [UInt8] {
        let start = Date()
        var deadline = start.addingTimeInterval(responseTimeout)
        var touched = false
        var buffer: [UInt8] = []
        while true {
            let report = try getFeature()
            let status = report[7]
            if status & respPendingFlag != 0 {
                if !buffer.isEmpty && status & sequenceMask == 0 {
                    throw YubiKeyError.shortResponse
                }
                buffer.append(contentsOf: report[0..<dataPerReport])
                if buffer.count >= want {
                    try? setFeature([0, 0, 0, 0, 0, 0, 0, dummyReport])
                    return Array(buffer[0..<want])
                }
                continue
            }
            if !buffer.isEmpty {
                throw YubiKeyError.responseInterrupted
            }
            if status & respTimeoutWait != 0 && !touched {
                touched = true
                deadline = start.addingTimeInterval(touchTimeout)
                onTouch()
            }
            if Date() > deadline {
                try? setFeature([0, 0, 0, 0, 0, 0, 0, dummyReport])
                throw YubiKeyError.timeout
            }
            Thread.sleep(forTimeInterval: 0.02)
        }
    }

    private func crc16(_ bytes: [UInt8]) -> UInt16 {
        var crc: UInt16 = 0xffff
        for byte in bytes {
            crc ^= UInt16(byte)
            for _ in 0..<8 {
                let bit = crc & 1
                crc >>= 1
                if bit != 0 {
                    crc ^= 0x8408
                }
            }
        }
        return crc
    }

    /// Sends a challenge to slot 1 or 2 and returns the 20-byte HMAC-SHA1
    /// response. onTouch is called once if the key waits for a touch.
    func challengeResponse(slot: Int, challenge: [UInt8], onTouch: @escaping () -> Void) throws -> [UInt8] {
        guard slot == 1 || slot == 2 else {
            throw YubiKeyError.invalidSlot(slot)
        }
        guard !challenge.isEmpty && challenge.count <= payloadLength else {
            throw YubiKeyError.invalidChallenge(challenge.count)
        }

        try open()
        defer { close() }

        var frame = [UInt8](repeating: 0, count: frameLength)
        for (index, byte) in challenge.enumerated() {
            frame[index] = byte
        }
        frame[payloadLength] = slot == 1 ? cmdSlot1 : cmdSlot2
        let crc = crc16(Array(frame[0..<payloadLength]))
        frame[payloadLength + 1] = UInt8(crc & 0xff)
        frame[payloadLength + 2] = UInt8(crc >> 8)

        try writeFrame(frame)
        let response = try readResponse(want: hmacLength + 2, onTouch: onTouch)
        guard crc16(response) == crcOKResult else {
            throw YubiKeyError.crcMismatch
        }
        return Array(response[0..<hmacLength])
    }
}
