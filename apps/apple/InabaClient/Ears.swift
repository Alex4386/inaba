import AppKit
import SwiftUI

/// inaba's mark, the web's rabbit ears (web/src/components/logo.tsx), as a template image: the menu bar
/// tints it as it does its own symbols.
enum Ears {
    /// Outlined as the web draws it; filled, it says the host is connected.
    static func image(filled: Bool, size: CGFloat = 18) -> NSImage {
        let img = NSImage(size: NSSize(width: size, height: size), flipped: true) { _ in
            // The mark's own 24-unit box.
            let t = NSAffineTransform()
            t.scale(by: size / 24)
            t.concat()
            NSColor.black.set()
            for (cx, angle) in [(8.0, -10.0), (16.0, 10.0)] {
                let ear = NSBezierPath(ovalIn: NSRect(x: -2.8, y: -7.5, width: 5.6, height: 15))
                let r = NSAffineTransform()
                r.translateX(by: cx, yBy: 10)
                r.rotate(byDegrees: angle)
                ear.transform(using: r as AffineTransform)
                if filled { ear.fill() } else { ear.lineWidth = 2; ear.stroke() }
            }
            // The head: the top half of an ellipse 14 wide and 9 high, resting on y 21.5.
            let head = NSBezierPath()
            head.appendArc(withCenter: .zero, radius: 1, startAngle: 180, endAngle: 360, clockwise: false)
            let s = NSAffineTransform()
            s.translateX(by: 12, yBy: 21.5)
            s.scaleX(by: 7, yBy: 4.5)
            head.transform(using: s as AffineTransform)
            head.lineWidth = 2
            head.lineCapStyle = .round
            head.stroke()
            return true
        }
        img.isTemplate = true
        return img
    }
}

extension Ears {
    /// The rabbit with the banner's face, as the app's windows show it (the menu bar keeps the ears alone, as small as
    /// it draws them): outlined as the web's mark (web/src/components/logo.tsx); filled, it says the host is connected,
    /// its face cut out of it.
    static func face(filled: Bool, size: CGFloat) -> NSImage {
        let img = NSImage(size: NSSize(width: size, height: size), flipped: true) { _ in
            let t = NSAffineTransform()
            t.scale(by: size / 24)
            t.concat()
            NSColor.black.set()
            let oval = { (cx: CGFloat, cy: CGFloat, rx: CGFloat, ry: CGFloat, angle: CGFloat) -> NSBezierPath in
                let p = NSBezierPath(ovalIn: NSRect(x: -rx, y: -ry, width: rx * 2, height: ry * 2))
                let r = NSAffineTransform()
                r.translateX(by: cx, yBy: cy)
                r.rotate(byDegrees: angle)
                p.transform(using: r as AffineTransform)
                return p
            }
            for p in [oval(8.7, 6.8, 2.6, 5.3, -10), oval(15.3, 6.8, 2.6, 5.3, 10), oval(12, 16.6, 7.6, 5.4, 0)] {
                if filled { p.fill() } else { p.lineWidth = 2; p.stroke() }
            }
            let nose = NSBezierPath()
            nose.move(to: NSPoint(x: 11.4, y: 18.4))
            nose.line(to: NSPoint(x: 12.6, y: 18.4))
            nose.line(to: NSPoint(x: 12, y: 19.1))
            nose.close()
            nose.lineWidth = 0.6
            nose.lineJoinStyle = .round
            // Filled, the face is cut out of the head; outlined, it is drawn in.
            if filled { NSGraphicsContext.current?.compositingOperation = .destinationOut }
            for p in [oval(9.4, 16.4, 0.6, 0.85, 0), oval(14.6, 16.4, 0.6, 0.85, 0), nose] { p.fill() }
            nose.stroke()
            return true
        }
        img.isTemplate = true
        return img
    }
}

extension Image {
    static func ears(filled: Bool, size: CGFloat = 18) -> Image {
        Image(nsImage: Ears.image(filled: filled, size: size)).renderingMode(.template)
    }

    static func rabbit(filled: Bool, size: CGFloat) -> Image {
        Image(nsImage: Ears.face(filled: filled, size: size)).renderingMode(.template)
    }
}
