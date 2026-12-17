import AppKit
import ApplicationServices
import CoreGraphics
import Foundation

struct WindowRecord: Codable {
    let windowNumber: Int
    let name: String
    let ownerName: String
    let layer: Int
    let onscreen: Bool
    let alpha: Double
    let x: Double
    let y: Double
    let width: Double
    let height: Double
}

struct AXNode: Codable {
    let role: String
    let title: String
    let description: String
    let childCount: Int
}

struct ProbeOutput: Codable {
    let pid: Int32
    let screenWidth: Double
    let screenHeight: Double
    let axTrusted: Bool
    let windows: [WindowRecord]
    let axNodes: [AXNode]
    let fullscreenOnscreenCount: Int
    let liveBarDetected: Bool
}

func attrString(_ el: AXUIElement, _ attr: String) -> String {
    var val: CFTypeRef?
    let err = AXUIElementCopyAttributeValue(el, attr as CFString, &val)
    if err == .success, let s = val as? String {
        return s
    }
    return ""
}

func walkAX(_ el: AXUIElement, depth: Int, maxDepth: Int, out: inout [AXNode]) {
    if depth > maxDepth || out.count >= 80 { return }
    let role = attrString(el, kAXRoleAttribute)
    let title = attrString(el, kAXTitleAttribute)
    let desc = attrString(el, kAXDescriptionAttribute)
    var childrenVal: CFTypeRef?
    var children: [AXUIElement] = []
    if AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &childrenVal) == .success,
       let arr = childrenVal as? [AXUIElement] {
        children = arr
    }
    if !role.isEmpty {
        out.append(AXNode(role: role, title: title, description: desc, childCount: children.count))
    }
    for c in children.prefix(32) {
        walkAX(c, depth: depth + 1, maxDepth: maxDepth, out: &out)
    }
}

var targetPID: Int32 = 0
var args = CommandLine.arguments.dropFirst()
while let arg = args.first {
    args = args.dropFirst()
    if arg == "--pid", let next = args.first, let p = Int32(next) {
        targetPID = p
        args = args.dropFirst()
    }
}

if targetPID <= 0 {
    fputs("Usage: ax_probe --pid <PID>\n", stderr)
    exit(2)
}

let mainBounds = CGDisplayBounds(CGMainDisplayID())
let screenW = Double(mainBounds.width)
let screenH = Double(mainBounds.height)

var winRecords: [WindowRecord] = []
if let infoList = CGWindowListCopyWindowInfo([.optionAll], kCGNullWindowID) as? [[String: Any]] {
    for info in infoList {
        guard let ownerPID = info[kCGWindowOwnerPID as String] as? Int32, ownerPID == targetPID else {
            continue
        }
        let num = info[kCGWindowNumber as String] as? Int ?? 0
        let name = info[kCGWindowName as String] as? String ?? ""
        let owner = info[kCGWindowOwnerName as String] as? String ?? ""
        let layer = info[kCGWindowLayer as String] as? Int ?? 0
        let onscreen = (info[kCGWindowIsOnscreen as String] as? Bool) ?? ((info[kCGWindowIsOnscreen as String] as? Int ?? 0) != 0)
        let alpha = info[kCGWindowAlpha as String] as? Double ?? 1.0
        var rect = CGRect.zero
        if let bDict = info[kCGWindowBounds as String] as? NSDictionary {
            CGRectMakeWithDictionaryRepresentation(bDict, &rect)
        }
        winRecords.append(
            WindowRecord(
                windowNumber: num,
                name: name,
                ownerName: owner,
                layer: layer,
                onscreen: onscreen,
                alpha: alpha,
                x: Double(rect.origin.x),
                y: Double(rect.origin.y),
                width: Double(rect.size.width),
                height: Double(rect.size.height)
            )
        )
    }
}

let fullscreenOnscreen = winRecords.filter {
    $0.onscreen && $0.width >= screenW * 0.9 && $0.height >= screenH * 0.9
}.count

let liveBarDetected = winRecords.contains {
    $0.onscreen && $0.width >= 200 && $0.width <= 900 && $0.height >= 40 && $0.height <= 260 && $0.y <= 160
}

let axTrusted = AXIsProcessTrusted()
var axNodes: [AXNode] = []
if axTrusted {
    let appEl = AXUIElementCreateApplication(targetPID)
    var winsVal: CFTypeRef?
    if AXUIElementCopyAttributeValue(appEl, kAXWindowsAttribute as CFString, &winsVal) == .success,
       let wins = winsVal as? [AXUIElement] {
        for w in wins {
            walkAX(w, depth: 0, maxDepth: 4, out: &axNodes)
        }
    }
}

let out = ProbeOutput(
    pid: targetPID,
    screenWidth: screenW,
    screenHeight: screenH,
    axTrusted: axTrusted,
    windows: winRecords,
    axNodes: axNodes,
    fullscreenOnscreenCount: fullscreenOnscreen,
    liveBarDetected: liveBarDetected
)

let enc = JSONEncoder()
enc.outputFormatting = [.prettyPrinted, .sortedKeys]
if let data = try? enc.encode(out), let str = String(data: data, encoding: .utf8) {
    print(str)
}
