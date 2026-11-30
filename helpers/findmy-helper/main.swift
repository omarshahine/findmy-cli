import AppKit
import ApplicationServices
import CoreGraphics
import Foundation
import ScreenCaptureKit
import Vision

func die(_ msg: String, code: Int32 = 1) -> Never {
    FileHandle.standardError.write(Data((msg + "\n").utf8))
    exit(code)
}

func emit<T: Encodable>(_ value: T) {
    let enc = JSONEncoder()
    enc.outputFormatting = [.sortedKeys]
    guard let data = try? enc.encode(value) else { die("encode failed") }
    FileHandle.standardOutput.write(data)
    FileHandle.standardOutput.write(Data([0x0a]))
}

struct WindowInfo: Encodable {
    let pid: Int
    let windowID: Int
    let layer: Int
    let title: String
    let x: Int
    let y: Int
    let width: Int
    let height: Int
    let onScreen: Bool
}

func cmdWindow(_ args: [String]) {
    var owner: String?
    var i = 0
    while i < args.count {
        switch args[i] {
        case "--owner":
            i += 1
            owner = i < args.count ? args[i] : nil
        default: break
        }
        i += 1
    }
    guard let owner else { die("usage: findmy-helper window --owner <name>") }
    guard let arr = CGWindowListCopyWindowInfo([.optionAll], kCGNullWindowID) as? [[String: Any]] else { die("CGWindowListCopyWindowInfo failed") }
    var out: [WindowInfo] = []
    for w in arr {
        guard let name = w[kCGWindowOwnerName as String] as? String, name == owner else { continue }
        let layer = (w[kCGWindowLayer as String] as? Int) ?? 0
        let onScreen = (w[kCGWindowIsOnscreen as String] as? Bool) ?? false
        guard let bounds = w[kCGWindowBounds as String] as? [String: Any],
              let h = bounds["Height"] as? Int, let wd = bounds["Width"] as? Int,
              let x = bounds["X"] as? Int, let y = bounds["Y"] as? Int else { continue }
        out.append(WindowInfo(
            pid: (w[kCGWindowOwnerPID as String] as? Int) ?? 0,
            windowID: (w[kCGWindowNumber as String] as? Int) ?? 0,
            layer: layer,
            title: (w[kCGWindowName as String] as? String) ?? "",
            x: x, y: y, width: wd, height: h,
            onScreen: onScreen
        ))
    }
    emit(out)
}

struct TextLine: Encodable {
    let text: String
    let confidence: Double
    let x: Int
    let y: Int
    let width: Int
    let height: Int
}

func cmdOCR(_ args: [String]) {
    guard let path = args.first else { die("usage: findmy-helper ocr <image>") }
    let url = URL(fileURLWithPath: path)
    guard let img = NSImage(contentsOf: url),
          let cg = img.cgImage(forProposedRect: nil, context: nil, hints: nil) else { die("cannot load image: \(path)") }
    let req = VNRecognizeTextRequest()
    req.recognitionLevel = .accurate
    // Language correction mangles proper nouns ("Shahine" → "Sunshine"); names
    // come through cleaner with it off.
    req.usesLanguageCorrection = false
    let handler = VNImageRequestHandler(cgImage: cg)
    do { try handler.perform([req]) } catch { die("vision failed: \(error)") }
    let h = Double(cg.height), w = Double(cg.width)
    var out: [TextLine] = []
    for obs in (req.results ?? []) {
        guard let cand = obs.topCandidates(1).first else { continue }
        let bb = obs.boundingBox
        out.append(TextLine(
            text: cand.string,
            confidence: Double(cand.confidence),
            x: Int(bb.minX * w),
            y: Int((1.0 - bb.maxY) * h),
            width: Int(bb.width * w),
            height: Int(bb.height * h)
        ))
    }
    emit(out)
}

func cmdClick(_ args: [String]) {
    guard args.count >= 2, let x = Double(args[0]), let y = Double(args[1]) else {
        die("usage: findmy-helper click <x> <y>")
    }
    postClick(CGPoint(x: x, y: y))
    print("{\"ok\":true}")
}

private func postClick(_ pt: CGPoint) {
    let src = CGEventSource(stateID: .hidSystemState)
    let down = CGEvent(mouseEventSource: src, mouseType: .leftMouseDown, mouseCursorPosition: pt, mouseButton: .left)
    let up = CGEvent(mouseEventSource: src, mouseType: .leftMouseUp, mouseCursorPosition: pt, mouseButton: .left)
    down?.post(tap: .cghidEventTap)
    usleep(40_000)
    up?.post(tap: .cghidEventTap)
}

struct Permissions: Encodable {
    let screenRecording: Bool
    let accessibility: Bool
}

// cmdPermissions reports whether this process holds the TCC grants needed to
// capture FindMy.app and synthesize clicks. CGPreflightScreenCaptureAccess()
// is unreliable for CLI binaries (TCC entries can be stale across rebuilds),
// so when it reports false we exercise the permission via SCShareableContent —
// the only definitive probe.
func cmdScroll(_ args: [String]) {
    guard args.count >= 3, let x = Double(args[0]), let y = Double(args[1]), let dy = Int32(args[2]) else {
        die("usage: findmy-helper scroll <x> <y> <dy> (dy: negative=down, positive=up)")
    }
    let pt = CGPoint(x: x, y: y)
    let src = CGEventSource(stateID: .hidSystemState)

    // Move the pointer first: scroll events go to whatever is under it.
    let move = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left)
    move?.post(tap: .cghidEventTap)
    usleep(100_000)

    // Catalyst apps ignore discrete scroll-wheel events, so send a phased
    // continuous gesture -- what a trackpad produces -- in several steps.
    let pixelDy = Double(dy) * 30.0
    let steps = 5
    let stepDy = pixelDy / Double(steps)

    for i in 0..<steps {
        let scroll = CGEvent(scrollWheelEvent2Source: src, units: .pixel, wheelCount: 1, wheel1: Int32(stepDy), wheel2: 0, wheel3: 0)
        // Phase: 1 = began, 2 = changed, 4 = ended.
        if i == 0 {
            scroll?.setIntegerValueField(.scrollWheelEventScrollPhase, value: 1)
        } else if i == steps - 1 {
            scroll?.setIntegerValueField(.scrollWheelEventScrollPhase, value: 4)
        } else {
            scroll?.setIntegerValueField(.scrollWheelEventScrollPhase, value: 2)
        }
        scroll?.setIntegerValueField(.scrollWheelEventIsContinuous, value: 1)
        scroll?.post(tap: .cghidEventTap)
        usleep(20_000)
    }
    print("{\"ok\":true}")
}

func cmdPermissions(_ args: [String]) {
    var screenRecording = CGPreflightScreenCaptureAccess()
    if !screenRecording {
        let sem = DispatchSemaphore(value: 0)
        SCShareableContent.getWithCompletionHandler { content, err in
            screenRecording = (content != nil && err == nil)
            sem.signal()
        }
        _ = sem.wait(timeout: .now() + 3.0)
    }
    let accessibility: Bool
    if #available(macOS 14.0, *) {
        accessibility = CGPreflightPostEventAccess()
    } else {
        accessibility = AXIsProcessTrusted()
    }
    emit(Permissions(screenRecording: screenRecording, accessibility: accessibility))
}

private func cardAttribute(_ element: AXUIElement, _ key: String) -> CFTypeRef? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, key as CFString, &value) == .success else { return nil }
    return value
}

private func cardRelatedElement(_ element: AXUIElement, _ key: String) -> AXUIElement? {
    guard let value = cardAttribute(element, key), CFGetTypeID(value) == AXUIElementGetTypeID() else { return nil }
    return (value as! AXUIElement)
}

private func cardFrame(_ element: AXUIElement) -> CGRect? {
    guard let position = cardAttribute(element, kAXPositionAttribute),
          let size = cardAttribute(element, kAXSizeAttribute),
          CFGetTypeID(position) == AXValueGetTypeID(), CFGetTypeID(size) == AXValueGetTypeID() else { return nil }
    var point = CGPoint.zero
    var dimensions = CGSize.zero
    guard AXValueGetValue(position as! AXValue, .cgPoint, &point),
          AXValueGetValue(size as! AXValue, .cgSize, &dimensions),
          dimensions.width > 0, dimensions.height > 0 else { return nil }
    return CGRect(origin: point, size: dimensions)
}

private func cardText(_ element: AXUIElement, _ key: String) -> String? {
    let value = cardAttribute(element, key)
    return (value as? String) ?? (value as? NSAttributedString)?.string
}

private let cardOpenerLabels: Set<String> = [
    "more", "more info", "more information", "more options", "info", "information",
    "show info", "show information", "show details", "ellipsis", "ellipsis.circle",
    "info.circle", "info.circle.fill", "infocircle", "…", "..."
]

private struct CardResult: Encodable {
    var available = false
    var opened = false
    var text: [String] = []
}

// Use both the focused window and point hits. Catalyst can expose the popover
// as a separate subtree, and an AX hit can land on a control next to the label.
private func scanDeviceCard(pid: pid_t, region: CGRect, open: Bool) -> CardResult {
    guard AXIsProcessTrusted(),
          let foreground = NSWorkspace.shared.frontmostApplication,
          foreground.processIdentifier == pid, foreground.bundleIdentifier == "com.apple.findmy" else {
        return CardResult()
    }
    let app = AXUIElementCreateApplication(pid)
    guard AXUIElementSetMessagingTimeout(app, 0.15) == .success else { return CardResult() }
    let deadline = ProcessInfo.processInfo.systemUptime + 2
    var queue: [AXUIElement] = []
    var anchors = Set<AXUIElement>()
    for y in [0.2, 0.5, 0.8] {
        for x in [0.2, 0.5, 0.8] {
            var hit: AXUIElement?
            let px = Float(region.minX + x * region.width)
            let py = Float(region.minY + y * region.height)
            guard AXUIElementCopyElementAtPosition(app, px, py, &hit) == .success else { continue }
            for _ in 0..<10 {
                var owner: pid_t = 0
                guard let element = hit, AXUIElementGetPid(element, &owner) == .success,
                      owner == pid, !CFEqual(element, app), anchors.insert(element).inserted else { break }
                queue.append(element)
                hit = cardRelatedElement(element, kAXParentAttribute)
            }
        }
    }
    if let window = cardRelatedElement(app, kAXFocusedWindowAttribute) {
        queue.append(window)
    }
    var result = CardResult(available: true)
    var visited = Set<AXUIElement>()
    var seenText = Set<String>()
    var buttons: [AXUIElement] = []
    var cursor = 0
    while cursor < queue.count {
        guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else { return CardResult() }
        if visited.count >= 180 || ProcessInfo.processInfo.systemUptime >= deadline {
            // An incomplete search cannot establish that a control is unique.
            if open { return result }
            break
        }
        let element = queue[cursor]
        cursor += 1
        var owner: pid_t = 0
        guard AXUIElementGetPid(element, &owner) == .success, owner == pid,
              visited.insert(element).inserted else { continue }
        let frame = cardFrame(element)
        if let frame, !region.intersects(frame) { continue }
        if let frame, region.contains(frame) {
            if open {
                if cardText(element, kAXRoleAttribute) == (kAXButtonRole as String) {
                    let keys = [kAXTitleAttribute, kAXDescriptionAttribute, kAXHelpAttribute, kAXIdentifierAttribute]
                    if keys.contains(where: {
                        guard let text = cardText(element, $0) else { return false }
                        return cardOpenerLabels.contains(text.trimmingCharacters(in: .whitespacesAndNewlines).lowercased())
                    }) {
                        var actions: CFArray?
                        if AXUIElementCopyActionNames(element, &actions) == .success,
                           (actions as? [String])?.contains(kAXPressAction as String) == true {
                            buttons.append(element)
                        }
                    }
                }
            } else if frame.minX <= region.minX + 34 {
                for key in [kAXDescriptionAttribute, kAXValueAttribute, kAXTitleAttribute] {
                    if let text = cardText(element, key), !text.isEmpty, seenText.insert(text).inserted {
                        result.text.append(text)
                    }
                }
            }
        }
        var children: CFArray?
        let childrenError = AXUIElementCopyAttributeValues(element, kAXChildrenAttribute as CFString, 0, 81, &children)
        if childrenError == .success, let elements = children as? [AXUIElement] {
            if open, elements.count > 80 { return result }
            queue.append(contentsOf: elements.prefix(80))
        } else if open, childrenError != .attributeUnsupported, childrenError != .noValue {
            return result
        }
    }
    if open, buttons.count == 1, NSWorkspace.shared.frontmostApplication?.processIdentifier == pid {
        result.opened = AXUIElementPerformAction(buttons[0], kAXPressAction as CFString) == .success
    }
    return result
}

func cmdDeviceCard(_ args: [String]) {
    guard args.count == 6, ["read", "open", "click-info"].contains(args[0]), let pid = Int32(args[1]), pid > 0,
          let x = Double(args[2]), let y = Double(args[3]),
          let width = Double(args[4]), let height = Double(args[5]),
          x.isFinite, y.isFinite, width > 0, width <= 600, height > 0, height <= 350 else {
        die("usage: findmy-helper device-card {read|open|click-info} <pid> <x> <y> <width> <height>")
    }
    if args[0] == "click-info" {
        guard width <= 2, height <= 2, CGPreflightPostEventAccess() || AXIsProcessTrusted(),
              let foreground = NSWorkspace.shared.frontmostApplication,
              foreground.processIdentifier == pid, foreground.bundleIdentifier == "com.apple.findmy" else {
            emit(CardResult())
            return
        }
        postClick(CGPoint(x: x, y: y))
        emit(CardResult(available: true, opened: true))
        return
    }
    let region = CGRect(x: x, y: y, width: width, height: height)
    emit(scanDeviceCard(pid: pid, region: region, open: args[0] == "open"))
}

let args = Array(CommandLine.arguments.dropFirst())
guard let sub = args.first else {
    die("usage: findmy-helper {window|ocr|click|scroll|permissions|device-card} ...")
}
let rest = Array(args.dropFirst())
switch sub {
case "window": cmdWindow(rest)
case "ocr": cmdOCR(rest)
case "click": cmdClick(rest)
case "scroll": cmdScroll(rest)
case "permissions": cmdPermissions(rest)
case "device-card": cmdDeviceCard(rest)
default: die("unknown subcommand: \(sub)")
}
