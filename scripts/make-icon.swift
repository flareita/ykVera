// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import AppKit
import Foundation

// Draws the ykVera app icon: an orange rounded square with a white "yK".
// Run from the repository root:
//   swift scripts/make-icon.swift
// It writes dist/icon-1024.png and gui/AppIcon.icns.

let size = 1024
guard let rep = NSBitmapImageRep(
    bitmapDataPlanes: nil,
    pixelsWide: size,
    pixelsHigh: size,
    bitsPerSample: 8,
    samplesPerPixel: 4,
    hasAlpha: true,
    isPlanar: false,
    colorSpaceName: .deviceRGB,
    bytesPerRow: 0,
    bitsPerPixel: 0
) else {
    fatalError("cannot create the bitmap")
}
guard let context = NSGraphicsContext(bitmapImageRep: rep) else {
    fatalError("cannot create the graphics context")
}
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = context

NSColor.clear.setFill()
NSRect(x: 0, y: 0, width: size, height: size).fill()

// macOS icon grid: a rounded square inset from the canvas.
let tile = NSRect(x: 100, y: 100, width: 824, height: 824)
let shape = NSBezierPath(roundedRect: tile, xRadius: 185, yRadius: 185)

let gradient = NSGradient(colors: [
    NSColor(calibratedRed: 1.00, green: 0.66, blue: 0.10, alpha: 1),
    NSColor(calibratedRed: 0.94, green: 0.36, blue: 0.02, alpha: 1),
])!
gradient.draw(in: shape, angle: -90)

NSColor.white.withAlphaComponent(0.22).setStroke()
shape.lineWidth = 8
shape.stroke()

// A soft shadow under the white letters.
let shadow = NSShadow()
shadow.shadowColor = NSColor.black.withAlphaComponent(0.22)
shadow.shadowBlurRadius = 22
shadow.shadowOffset = NSSize(width: 0, height: -10)
shadow.set()

let font = NSFont.systemFont(ofSize: 430, weight: .bold)
let attributes: [NSAttributedString.Key: Any] = [
    .font: font,
    .foregroundColor: NSColor.white,
]
let text = "yK" as NSString
let textSize = text.size(withAttributes: attributes)
let textRect = NSRect(
    x: (CGFloat(size) - textSize.width) / 2,
    y: (CGFloat(size) - textSize.height) / 2 - 8,
    width: textSize.width,
    height: textSize.height
)
text.draw(in: textRect, withAttributes: attributes)

NSGraphicsContext.restoreGraphicsState()

guard let png = rep.representation(using: .png, properties: [:]) else {
    fatalError("cannot encode the PNG")
}
let root = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
let dist = root.appendingPathComponent("dist")
try FileManager.default.createDirectory(at: dist, withIntermediateDirectories: true)
let pngURL = dist.appendingPathComponent("icon-1024.png")
try png.write(to: pngURL)

let iconset = dist.appendingPathComponent("AppIcon.iconset")
try? FileManager.default.removeItem(at: iconset)
try FileManager.default.createDirectory(at: iconset, withIntermediateDirectories: true)

let sizes: [(String, Int)] = [
    ("icon_16x16.png", 16),
    ("icon_16x16@2x.png", 32),
    ("icon_32x32.png", 32),
    ("icon_32x32@2x.png", 64),
    ("icon_128x128.png", 128),
    ("icon_128x128@2x.png", 256),
    ("icon_256x256.png", 256),
    ("icon_256x256@2x.png", 512),
    ("icon_512x512.png", 512),
    ("icon_512x512@2x.png", 1024),
]

for (name, pixels) in sizes {
    let destination = iconset.appendingPathComponent(name)
    let process = Process()
    process.executableURL = URL(fileURLWithPath: "/usr/bin/sips")
    process.arguments = ["-z", "\(pixels)", "\(pixels)", pngURL.path, "--out", destination.path]
    process.standardOutput = FileHandle.nullDevice
    process.standardError = FileHandle.nullDevice
    try process.run()
    process.waitUntilExit()
    if process.terminationStatus != 0 {
        fatalError("sips failed for \(name)")
    }
}

print("wrote \(pngURL.path)")
print("iconset: \(iconset.path)")
