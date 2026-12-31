// WorkBuddy Relay • original vector artwork. Coordinates run from the top left.
import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

let srgb = CGColorSpace(name: CGColorSpace.sRGB)!
func color(_ rgb: UInt32, _ alpha: CGFloat = 1) -> CGColor {
    CGColor(colorSpace: srgb, components: [
        CGFloat(rgb >> 16) / 255, CGFloat((rgb >> 8) & 255) / 255,
        CGFloat(rgb & 255) / 255, alpha
    ])!
}
func p(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: x, y: y) }

func context(_ edge: Int) -> CGContext {
    CGContext(data: nil, width: edge, height: edge, bitsPerComponent: 8, bytesPerRow: 0,
              space: srgb, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
}
func glyph(_ size: Int, mac: Bool) -> CGImage {
    let c = context(size)
    let scale = CGFloat(size) / 1024
    c.translateBy(x: 0, y: CGFloat(size))
    c.scaleBy(x: scale, y: -scale)
    // Windows shell supplies less icon padding than the Mac dock.
    let zoom: CGFloat = mac ? 1.0 : 1.14
    c.translateBy(x: 512, y: 512)
    c.scaleBy(x: zoom, y: zoom)
    c.translateBy(x: -512, y: -512)
    c.setLineJoin(.round)
    c.setLineCap(.round)

    func fill(_ path: CGPath, _ ink: CGColor) {
        c.addPath(path)
        c.setFillColor(ink)
        c.fillPath()
    }
    func stroke(_ path: CGPath, _ ink: CGColor, _ width: CGFloat) {
        c.addPath(path)
        c.setStrokeColor(ink)
        c.setLineWidth(width)
        c.strokePath()
    }
    func shadow(_ path: CGPath, _ ink: CGColor, _ dy: CGFloat, _ blur: CGFloat) {
        c.saveGState()
        c.setShadow(offset: CGSize(width: 0, height: -dy * scale * zoom),
                    blur: blur * scale * zoom, color: ink)
        fill(path, ink)
        c.restoreGState()
    }
    func clip(_ path: CGPath, _ body: () -> Void) {
        c.saveGState()
        c.addPath(path)
        c.clip()
        body()
        c.restoreGState()
    }
    func ramp(_ inks: [CGColor], _ start: CGPoint, _ end: CGPoint) {
        let g = CGGradient(colorsSpace: srgb, colors: inks as CFArray, locations: nil)!
        c.drawLinearGradient(g, start: start, end: end, options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
    }
    func glow(_ ink: UInt32, _ opacity: CGFloat, _ center: CGPoint, _ radius: CGFloat) {
        let g = CGGradient(colorsSpace: srgb, colors: [color(ink, opacity), color(ink, 0)] as CFArray,
                           locations: nil)!
        c.drawRadialGradient(g, startCenter: center, startRadius: 0,
                             endCenter: center, endRadius: radius, options: [])
    }

    let tile = CGMutablePath()
    tile.move(to: p(412, 100))
    tile.addLine(to: p(612, 100))
    tile.addCurve(to: p(924, 412), control1: p(851, 100), control2: p(924, 173))
    tile.addLine(to: p(924, 612))
    tile.addCurve(to: p(612, 924), control1: p(924, 851), control2: p(851, 924))
    tile.addLine(to: p(412, 924))
    tile.addCurve(to: p(100, 612), control1: p(173, 924), control2: p(100, 851))
    tile.addLine(to: p(100, 412))
    tile.addCurve(to: p(412, 100), control1: p(100, 173), control2: p(173, 100))
    tile.closeSubpath()
    shadow(tile, color(0x040923, 0.38), 16, 28)
    shadow(tile, color(0x040923, 0.22), 4, 6)
    clip(tile) {
        ramp([color(0x354995), color(0x20245b), color(0x0c1537)], p(202, 109), p(785, 850))
        glow(0x7563fe, 0.52, p(208, 72), 670)
        glow(0x059caa, 0.52, p(911, 845), 590)
        stroke(tile, color(0x9da3ff, 0.22), 9)
        let edge = tile.copy(strokingWithWidth: 12, lineCap: .round, lineJoin: .round, miterLimit: 1)
        clip(edge) { ramp([color(0xffffff, 0.48), color(0xffffff, 0)], p(510, 100), p(510, 440)) }
    }

    let upper = CGMutablePath()
    upper.move(to: p(369, 241))
    upper.addLine(to: p(483, 241))
    upper.addCurve(to: p(649, 392), control1: p(577, 241), control2: p(649, 300))
    upper.addCurve(to: p(483, 544), control1: p(649, 484), control2: p(577, 544))
    upper.addLine(to: p(378, 544))
    upper.addCurve(to: p(265, 584), control1: p(344, 566), control2: p(305, 584))
    upper.addCurve(to: p(254, 563), control1: p(253, 584), control2: p(247, 575))
    upper.addCurve(to: p(271, 507), control1: p(263, 546), control2: p(270, 525))
    upper.addCurve(to: p(207, 392), control1: p(230, 474), control2: p(207, 439))
    upper.addCurve(to: p(369, 241), control1: p(207, 303), control2: p(279, 241))
    upper.closeSubpath()
    shadow(upper, color(0x020824, 0.62), 19, 37)
    clip(upper) {
        ramp([color(0xffffff), color(0xf3faff), color(0xb9d3fc)], p(352, 252), p(480, 543))
        stroke(upper, color(0xffffff, 0.8), 7)
    }
    for x in [CGFloat(323), 399, 475] {
        let dot = CGPath(ellipseIn: CGRect(x: x - 24, y: 344, width: 48, height: 48), transform: nil)
        fill(dot, color(0x38468d))
    }

    let front = CGMutablePath()
    front.move(to: p(531, 427))
    front.addLine(to: p(645, 427))
    front.addCurve(to: p(815, 579), control1: p(742, 427), control2: p(815, 487))
    front.addCurve(to: p(747, 699), control1: p(815, 629), control2: p(790, 670))
    front.addCurve(to: p(771, 766), control1: p(751, 722), control2: p(758, 742))
    front.addCurve(to: p(758, 787), control1: p(777, 779), control2: p(771, 788))
    front.addCurve(to: p(630, 733), control1: p(709, 785), control2: p(665, 757))
    front.addLine(to: p(531, 733))
    front.addCurve(to: p(361, 579), control1: p(434, 733), control2: p(361, 674))
    front.addCurve(to: p(531, 427), control1: p(361, 487), control2: p(434, 427))
    front.closeSubpath()
    shadow(front, color(0x061039, 0.58), 22, 36)
    clip(front) {
        ramp([color(0x87ffed), color(0x34e6d1), color(0x00a8bc)], p(466, 426), p(691, 753))
        glow(0x74f6ff, 0.38, p(416, 662), 276)
        stroke(front, color(0xcefff8, 0.5), 8)
    }
    let arrow = CGMutablePath()
    arrow.move(to: p(480, 580))
    arrow.addLine(to: p(691, 580))
    arrow.move(to: p(615, 507))
    arrow.addLine(to: p(691, 580))
    arrow.addLine(to: p(615, 653))
    stroke(arrow, color(0x132655), 52)
    return c.makeImage()!
}
func png(_ source: CGImage, edge: Int) -> Data {
    let dc = context(edge)
    dc.interpolationQuality = .high
    dc.draw(source, in: CGRect(x: 0, y: 0, width: edge, height: edge))
    let data = NSMutableData()
    let destination = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(destination, dc.makeImage()!, nil)
    precondition(CGImageDestinationFinalize(destination))
    return data as Data
}
func url(_ path: String) -> URL { URL(fileURLWithPath: path) }
let mac = glyph(2048, mac: true)
let win = glyph(2048, mac: false)
try png(mac, edge: 512).write(to: url("preview.png"), options: .atomic)
for size in [16, 32, 128, 256, 512] {
    for density in [1, 2] {
        let suffix = density == 2 ? "@2x" : ""
        let path = "Relay.iconset/icon_\(size)x\(size)\(suffix).png"
        try png(mac, edge: size * density).write(to: url(path))
    }
}
let sizes = [16, 20, 24, 32, 40, 48, 64, 96, 128, 256]
var ico = Data()
func word(_ n: Int, _ bytes: Int = 2) {
    for i in 0..<bytes { ico.append(UInt8(truncatingIfNeeded: n >> (8 * i))) }
}
word(0); word(1); word(sizes.count)
var images = Data()
for size in sizes {
    let bytes = png(win, edge: size)
    word(size, 1); word(size, 1); word(0); word(1); word(32)
    word(bytes.count, 4); word(6 + sizes.count * 16 + images.count, 4)
    images.append(bytes)
}
ico.append(images)
try ico.write(to: url("Relay.ico"), options: .atomic)
