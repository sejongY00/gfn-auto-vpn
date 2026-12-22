import AppKit
import CoreGraphics
import Foundation

let outPath = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : "icon_1024.png"
let size = 1024
let rect = CGRect(x: 0, y: 0, width: size, height: size)

let rep = NSBitmapImageRep(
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
)!

NSGraphicsContext.saveGraphicsState()
let ctx = NSGraphicsContext(bitmapImageRep: rep)!
NSGraphicsContext.current = ctx
let cg = ctx.cgContext

// Rounded squircle background
let inset: CGFloat = 64
let bgRect = rect.insetBy(dx: inset, dy: inset)
let bgPath = CGPath(roundedRect: bgRect, cornerWidth: 200, cornerHeight: 200, transform: nil)
cg.addPath(bgPath)
cg.clip()

let cs = CGColorSpaceCreateDeviceRGB()
let gradColors = [
    CGColor(red: 0.08, green: 0.11, blue: 0.15, alpha: 1.0),
    CGColor(red: 0.04, green: 0.05, blue: 0.07, alpha: 1.0),
] as CFArray
if let grad = CGGradient(colorsSpace: cs, colors: gradColors, locations: [0.0, 1.0]) {
    cg.drawLinearGradient(grad, start: CGPoint(x: 0, y: CGFloat(size)), end: CGPoint(x: CGFloat(size), y: 0), options: [])
}

// Subtle green ambient glow in center
let glowColors = [
    CGColor(red: 0.46, green: 0.73, blue: 0.0, alpha: 0.28),
    CGColor(red: 0.46, green: 0.73, blue: 0.0, alpha: 0.0),
] as CFArray
if let glow = CGGradient(colorsSpace: cs, colors: glowColors, locations: [0.0, 1.0]) {
    cg.drawRadialGradient(
        glow,
        startCenter: CGPoint(x: 512, y: 512),
        startRadius: 20,
        endCenter: CGPoint(x: 512, y: 512),
        endRadius: 390,
        options: []
    )
}

// Crisp subtle border
cg.resetClip()
cg.addPath(bgPath)
cg.setStrokeColor(CGColor(red: 0.46, green: 0.73, blue: 0.0, alpha: 0.55))
cg.setLineWidth(14)
cg.strokePath()

// Lightning bolt symbol
let bolt = CGMutablePath()
bolt.move(to: CGPoint(x: 560, y: 785))
bolt.addLine(to: CGPoint(x: 310, y: 495))
bolt.addLine(to: CGPoint(x: 490, y: 495))
bolt.addLine(to: CGPoint(x: 455, y: 240))
bolt.addLine(to: CGPoint(x: 715, y: 530))
bolt.addLine(to: CGPoint(x: 530, y: 530))
bolt.closeSubpath()

cg.addPath(bolt)
cg.setFillColor(CGColor(red: 0.50, green: 0.78, blue: 0.04, alpha: 1.0))
cg.fillPath()

NSGraphicsContext.restoreGraphicsState()

if let pngData = rep.representation(using: .png, properties: [:]) {
    try pngData.write(to: URL(fileURLWithPath: outPath))
}
