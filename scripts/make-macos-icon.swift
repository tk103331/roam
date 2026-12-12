// Places the app icon in the 824px content square of a transparent
// 1024px canvas, as the macOS icon grid expects.
//
//   swift scripts/make-macos-icon.swift
import AppKit
import Foundation

let srcPath = "cmd/roam-app/assets/Icon.png"
let dstPath = "cmd/roam-app/assets/Icon-macos.png"

let src = NSBitmapImageRep(data: try Data(contentsOf: URL(fileURLWithPath: srcPath)))!
let w = src.pixelsWide, h = src.pixelsHigh

let out = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 1024, pixelsHigh: 1024,
    bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
    colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
out.size = NSSize(width: 1024, height: 1024)
let ctx = NSGraphicsContext(bitmapImageRep: out)!
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = ctx
ctx.cgContext.clear(CGRect(x: 0, y: 0, width: 1024, height: 1024))
let image = NSImage(size: NSSize(width: w, height: h))
image.addRepresentation(src)
image.draw(in: NSRect(x: 100, y: 100, width: 824, height: 824), from: .zero,
    operation: .sourceOver, fraction: 1, respectFlipped: false,
    hints: [.interpolation: NSImageInterpolation.high])
NSGraphicsContext.restoreGraphicsState()
try out.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: dstPath))
print("wrote \(dstPath)")
