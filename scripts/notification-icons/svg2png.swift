// Draws an SVG as a square PNG with macOS's own renderer: swift svg2png.swift <in.svg> <out.png> <size>
import AppKit

let args = CommandLine.arguments
let size = Int(args[3])!
guard let svg = NSImage(contentsOfFile: args[1]),
      let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size, bitsPerSample: 8, samplesPerPixel: 4,
                                 hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)
else { fatalError("cannot read \(args[1])") }
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
svg.draw(in: NSRect(x: 0, y: 0, width: size, height: size))
NSGraphicsContext.current = nil
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: args[2]))
