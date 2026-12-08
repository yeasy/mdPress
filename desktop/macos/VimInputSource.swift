import AppKit
import Carbon

/// Keeps the keyboard's input source in step with Vim mode in the Markdown
/// editor. In Normal and Visual mode a letter is a command, so an input
/// method such as Pinyin would catch it as the start of a word: the editor
/// switches to the last ASCII keyboard while it has the keyboard in those
/// modes, and puts the input method back for Insert mode, when it loses the
/// keyboard, and when the app is no longer frontmost.
@MainActor
final class VimInputSource {
    static let shared = VimInputSource()

    private weak var owner: AnyObject?
    private var wantsASCII = false
    private var restore: TISInputSource?
    private var observers: [NSObjectProtocol] = []

    private init() {
        let center = NotificationCenter.default
        observers = [
            center.addObserver(forName: NSApplication.didResignActiveNotification, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.putBack() }
            },
            center.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.apply() }
            },
        ]
    }

    /// `commands` is whether `owner`'s editor has the keyboard in a mode
    /// where letters are commands. Another editor's report is ignored unless
    /// it takes the keyboard, so one losing focus after the next gains it
    /// leaves the next editor's choice in place.
    func update(_ owner: AnyObject, commands: Bool) {
        if commands {
            self.owner = owner
            wantsASCII = true
            apply()
        } else if self.owner == nil || self.owner === owner {
            self.owner = nil
            wantsASCII = false
            putBack()
        }
    }

    func release(_ owner: AnyObject) {
        if self.owner === owner { update(owner, commands: false) }
    }

    private func apply() {
        guard wantsASCII, owner != nil, NSApp.isActive, restore == nil,
              let current = TISCopyCurrentKeyboardInputSource()?.takeRetainedValue(),
              !Self.isASCIICapable(current),
              let ascii = TISCopyCurrentASCIICapableKeyboardInputSource()?.takeRetainedValue(),
              TISSelectInputSource(ascii) == noErr else { return }
        restore = current
    }

    private func putBack() {
        guard let previous = restore else { return }
        restore = nil
        TISSelectInputSource(previous)
    }

    private static func isASCIICapable(_ source: TISInputSource) -> Bool {
        guard let value = TISGetInputSourceProperty(source, kTISPropertyInputSourceIsASCIICapable) else { return false }
        return CFBooleanGetValue(Unmanaged<CFBoolean>.fromOpaque(value).takeUnretainedValue())
    }
}
