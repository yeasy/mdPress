import AppKit
import Carbon.HIToolbox
import SwiftUI

/// Command names match the shared editor's formatting actions.
enum MarkdownFormat: String, CaseIterable, Identifiable {
    case bold, italic, link, code, strike, h1, h2, h3, h4, h5, h6, list, ordered, quote

    var id: Self { self }
    var title: String {
        switch self {
        case .bold: words("Bold", "加粗")
        case .italic: words("Italic", "斜体")
        case .link: words("Insert Link", "插入链接")
        case .code: words("Inline Code", "行内代码")
        case .strike: words("Strikethrough", "删除线")
        case .list: words("Bulleted List", "无序列表")
        case .ordered: words("Numbered List", "有序列表")
        case .quote: words("Block Quote", "引用")
        case .h1, .h2, .h3, .h4, .h5, .h6:
            words("Heading \(rawValue.suffix(1))", "\(rawValue.suffix(1)) 级标题")
        }
    }

    var shortcut: KeyboardShortcut? {
        switch self {
        case .bold: KeyboardShortcut("b")
        case .italic: KeyboardShortcut("i")
        case .link: KeyboardShortcut("k")
        case .code: KeyboardShortcut("c", modifiers: [.command, .shift])
        case .strike: KeyboardShortcut("x", modifiers: [.command, .shift])
        case .h1, .h2, .h3, .h4, .h5, .h6:
            rawValue.last.map { KeyboardShortcut(KeyEquivalent($0), modifiers: [.command, .option]) }
        case .list, .ordered, .quote: nil
        }
    }
}

enum ReaderShortcut: String, CaseIterable, Identifiable {
    case newFile, open, newTab, quickOpen, find, print, save, markdownMode, focusReading, previousChapter, nextChapter

    var id: Self { self }

    private var character: Character? {
        switch self {
        case .open, .quickOpen: "o"
        case .newFile: "n"
        case .newTab: "t"
        case .find, .focusReading: "f"
        case .print: "p"
        case .save: "s"
        case .markdownMode: "e"
        case .previousChapter, .nextChapter: nil
        }
    }

    var key: KeyEquivalent {
        switch self {
        case .previousChapter: .leftArrow
        case .nextChapter: .rightArrow
        default: KeyEquivalent(character ?? " ")
        }
    }

    /// Quick Open is ⇧⌘O, as Open Quickly is in Xcode, so ⌘P stays Print.
    /// A bare arrow key moves the caret in a book that can be edited where it
    /// is read, so turning the page takes ⌥⌘.
    var modifiers: SwiftUI.EventModifiers {
        switch self {
        case .quickOpen: [.command, .shift]
        case .focusReading, .previousChapter, .nextChapter: [.command, .option]
        default: .command
        }
    }

    var keycap: String {
        switch self {
        case .previousChapter: "⌥⌘←"
        case .nextChapter: "⌥⌘→"
        case .focusReading: "⌥⌘F"
        default: (self == .quickOpen ? "⇧⌘" : "⌘") + String(character ?? " ").uppercased()
        }
    }

    var title: String {
        switch self {
        case .open: words("Open", "打开")
        case .newFile: words("New Markdown File", "新建 Markdown 文件")
        case .newTab: words("New Tab", "新建标签页")
        case .quickOpen: words("Quick Open", "快速打开")
        case .find: words("Find", "查找")
        case .print: words("Print", "打印")
        case .save: words("Save", "保存")
        case .markdownMode: words("Switch Markdown Mode", "切换 Markdown 模式")
        case .focusReading: words("Focus Reading", "专注阅读")
        case .previousChapter: words("Previous Chapter", "上一章")
        case .nextChapter: words("Next Chapter", "下一章")
        }
    }

    func hintTitle(showsMarkdownSource: Bool) -> String {
        guard self == .markdownMode else { return title }
        return showsMarkdownSource ? words("Preview", "预览") : words("Markdown Source", "Markdown 源码")
    }
}

struct ReaderCommandHold {
    enum Change: Equatable { case begin, cancel, none }

    private var commandIsDown = false
    private static let chordModifiers: NSEvent.ModifierFlags = [.command, .control, .option, .shift, .function]

    mutating func handle(_ event: NSEvent) -> Change {
        guard event.type == .flagsChanged else { return .cancel }
        let flags = event.modifierFlags
        let wasDown = commandIsDown
        commandIsDown = flags.contains(.command)
        guard flags.intersection(Self.chordModifiers) == .command else { return .cancel }
        let keyCode = Int(event.keyCode)
        let isCommandKey = keyCode == kVK_Command || keyCode == kVK_RightCommand
        return !wasDown && isCommandKey ? .begin : .none
    }
}

@MainActor
final class ReaderShortcutHints: ObservableObject {
    @Published private(set) var visibleWindow: ObjectIdentifier?
    private var hold = ReaderCommandHold()
    private var reveal: Task<Void, Never>?
    private var monitor: Monitor?

    init() {
        monitor = Monitor(onEvent: { [weak self] event in self?.handle(event) }, onFocusLoss: { [weak self] in
            self?.hold = ReaderCommandHold()
            self?.hide()
        })
    }

    private func handle(_ event: NSEvent) {
        switch hold.handle(event) {
        case .cancel:
            hide()
        case .none:
            break
        case .begin:
            guard let window = NSApp.keyWindow, canShow(in: window) else { return }
            reveal = Task { [weak self, weak window] in
                try? await Task.sleep(for: .milliseconds(500))
                guard !Task.isCancelled, let self, let window, self.canShow(in: window) else { return }
                self.visibleWindow = ObjectIdentifier(window)
            }
        }
    }

    private func canShow(in window: NSWindow) -> Bool {
        NSApp.isActive && NSApp.keyWindow === window && NSApp.modalWindow == nil && window.attachedSheet == nil &&
            (window.firstResponder as? NSTextInputClient)?.hasMarkedText() != true
    }

    private func hide() {
        reveal?.cancel()
        reveal = nil
        if visibleWindow != nil { visibleWindow = nil }
    }

    private final class Monitor {
        private let events: Any?
        private let notifications: [NSObjectProtocol]

        @MainActor
        init(onEvent: @escaping @MainActor (NSEvent) -> Void, onFocusLoss: @escaping @MainActor () -> Void) {
            events = NSEvent.addLocalMonitorForEvents(matching: [.flagsChanged, .keyDown, .leftMouseDown,
                                                                .rightMouseDown, .otherMouseDown, .scrollWheel]) { event in
                onEvent(event)
                return event
            }
            notifications = [NSWindow.didResignKeyNotification, NSApplication.didResignActiveNotification].map { name in
                NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { _ in
                    MainActor.assumeIsolated { onFocusLoss() }
                }
            }
        }

        deinit {
            if let events { NSEvent.removeMonitor(events) }
            notifications.forEach(NotificationCenter.default.removeObserver)
        }
    }
}

struct ReaderShortcutOverlay: View {
    @ObservedObject var hints: ReaderShortcutHints
    let window: ObjectIdentifier?
    let shortcuts: [ReaderShortcut]
    let showsMarkdownSource: Bool

    var body: some View {
        if let window, hints.visibleWindow == window, !shortcuts.isEmpty {
            ReaderShortcutStrip(shortcuts: shortcuts, showsMarkdownSource: showsMarkdownSource)
                .padding(10)
        }
    }
}

struct ReaderShortcutStrip: View {
    let shortcuts: [ReaderShortcut]
    let showsMarkdownSource: Bool

    var body: some View {
        HStack(spacing: 13) {
            ForEach(shortcuts) { shortcut in
                HStack(spacing: 5) {
                    Text(shortcut.hintTitle(showsMarkdownSource: showsMarkdownSource))
                    ReaderShortcutKeycap(shortcut: shortcut)
                }
            }
        }
        .font(.caption.weight(.medium))
        .fixedSize()
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: ReaderLook.cornerMedium))
        .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerMedium).strokeBorder(.primary.opacity(0.12)) }
        .shadow(color: .black.opacity(0.14), radius: 7, y: 2)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

struct ReaderShortcutHelp: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 11) {
            Text(words("Hold ⌘ in a document window to see the shortcuts available there.",
                       "在文档窗口长按 ⌘，即可查看当前可用的快捷键。"))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Divider()
            ForEach(ReaderShortcut.allCases) { shortcut in
                HStack {
                    Text(shortcut.title)
                    Spacer()
                    ReaderShortcutKeycap(shortcut: shortcut)
                }
                .accessibilityElement(children: .combine)
            }
        }
        .padding(22)
        .frame(width: 350)
    }
}

private struct ReaderShortcutKeycap: View {
    let shortcut: ReaderShortcut

    var body: some View {
        Text(shortcut.keycap)
            .font(.system(.caption, design: .monospaced).weight(.semibold))
            .foregroundStyle(.secondary)
            .padding(.horizontal, 5)
            .padding(.vertical, 2)
            .background(.primary.opacity(0.09), in: RoundedRectangle(cornerRadius: ReaderLook.cornerSmall))
    }
}
