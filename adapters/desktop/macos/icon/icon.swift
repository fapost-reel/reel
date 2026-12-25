// Draws the sign of Reel, as the page has it, into the iconset at the path given: make build turns it
// into the program's icon, so that no picture is kept in git.
import AppKit

let folder = URL(fileURLWithPath: CommandLine.arguments[1])
try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
for size in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        let side = size * scale
        let image = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: side, pixelsHigh: side, bitsPerSample: 8,
            samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: image)
        let context = NSGraphicsContext.current!.cgContext
        // The page draws in a square of 20 with its y downwards.
        context.translateBy(x: 0, y: CGFloat(side))
        context.scaleBy(x: CGFloat(side) / 20, y: -CGFloat(side) / 20)
        context.setFillColor(CGColor(red: 0.11, green: 0.11, blue: 0.13, alpha: 1))
        context.addPath(CGPath(roundedRect: CGRect(x: 0, y: 0, width: 20, height: 20), cornerWidth: 4.5, cornerHeight: 4.5, transform: nil))
        context.fillPath()
        context.translateBy(x: 3, y: 3)
        context.scaleBy(x: 0.7, y: 0.7)
        context.setStrokeColor(CGColor(red: 1, green: 1, blue: 1, alpha: 1))
        context.setFillColor(CGColor(red: 1, green: 1, blue: 1, alpha: 1))
        context.setLineWidth(1.6)
        context.move(to: CGPoint(x: 10, y: 18))
        context.addArc(center: CGPoint(x: 10, y: 10), radius: 8, startAngle: .pi / 2, endAngle: 2 * .pi, clockwise: false)
        context.addLine(to: CGPoint(x: 18, y: 18))
        context.closePath()
        context.strokePath()
        context.fillEllipse(in: CGRect(x: 7.6, y: 7.6, width: 4.8, height: 4.8))
        let name = scale == 1 ? "icon_\(size)x\(size).png" : "icon_\(size)x\(size)@2x.png"
        try image.representation(using: .png, properties: [:])!.write(to: folder.appendingPathComponent(name))
    }
}
