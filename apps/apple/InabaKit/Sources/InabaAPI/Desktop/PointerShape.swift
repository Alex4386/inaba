import CoreGraphics
import Foundation

/// The remote pointer's shape over a picture of its screen: a desktop's own pointer image (DesktopCursor), and a
/// browser page's pointer as the CSS keyword it is (PageFrame.cursor). Written again here from the web's
/// web/src/lib/cursor.ts and BrowserPanel.tsx's SHAPES, as each is that panel's own; a change to one is made to the other.
public enum PointerShape {
    /// The smallest a pointer is drawn, in points along its longer side, as cursor.ts's CURSOR_MIN.
    public static let minimum: CGFloat = 16

    /// How big a desktop's pointer image of size pixels, its hot spot at hot, is drawn over a picture drawn at scale
    /// points to a display pixel, and where its hot spot falls in that: the size it is on the picture, but no smaller
    /// than minimum, as cursor.ts's cursorPlan.
    public static func drawn(image size: CGSize, hot: CGPoint, scale: CGFloat) -> (size: CGSize, hot: CGPoint) {
        let k = max(scale, minimum / max(size.width, size.height, 1))
        return (CGSize(width: size.width * k, height: size.height * k), CGPoint(x: hot.x * k, y: hot.y * k))
    }

    /// The SF Symbol standing for a page's pointer of a CSS keyword, the agent's mouse drawn in it, and whether it
    /// points with its middle rather than its top left; the arrow for a keyword not known.
    public static func symbol(_ keyword: String) -> (name: String, middle: Bool) {
        switch keyword {
        case "pointer": ("hand.point.up.left", false)
        case "help": ("questionmark.circle", true)
        case "progress": ("progress.indicator", true)
        case "wait": ("hourglass", true)
        case "text", "vertical-text": ("character.cursor.ibeam", true)
        case "crosshair": ("scope", true)
        case "cell": ("plus", true)
        case "move", "all-scroll": ("arrow.up.and.down.and.arrow.left.and.right", true)
        case "grab": ("hand.raised", true)
        case "grabbing": ("hand.raised.fill", true)
        case "not-allowed", "no-drop": ("nosign", true)
        case "copy": ("doc.on.doc", true)
        case "alias": ("link", true)
        case "context-menu": ("filemenu.and.cursorarrow", true)
        case "zoom-in": ("plus.magnifyingglass", true)
        case "zoom-out": ("minus.magnifyingglass", true)
        case "ew-resize", "e-resize", "w-resize", "col-resize": ("arrow.left.and.right", true)
        case "ns-resize", "n-resize", "s-resize", "row-resize": ("arrow.up.and.down", true)
        case "nwse-resize", "nw-resize", "se-resize": ("arrow.up.left.and.arrow.down.right", true)
        case "nesw-resize", "ne-resize", "sw-resize": ("arrow.up.right.and.arrow.down.left", true)
        default: ("cursorarrow", false)
        }
    }
}
