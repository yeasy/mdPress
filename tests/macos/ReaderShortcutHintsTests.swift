import AppKit
import Carbon.HIToolbox

@main
struct ReaderShortcutHintsTests {
    static func main() {
        var hold = ReaderCommandHold()
        precondition(hold.handle(flags(.command, key: kVK_Command)) == .begin)
        precondition(hold.handle(flags(.command, key: kVK_RightCommand)) == .none,
                     "Changes to another Command key must not restart a hold")
        let find = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: .command,
                                    timestamp: 0, windowNumber: 0, context: nil, characters: "f",
                                    charactersIgnoringModifiers: "f", isARepeat: false, keyCode: UInt16(kVK_ANSI_F))!
        precondition(hold.handle(find) == .cancel, "Using a shortcut clears its hints")
        precondition(hold.handle(flags([.command, .shift], key: kVK_Shift)) == .cancel)
        precondition(hold.handle(flags(.command, key: kVK_Shift)) == .none,
                     "Releasing the other modifier must not turn a chord into a hold")
        precondition(hold.handle(flags([], key: kVK_Command)) == .cancel)
        precondition(hold.handle(flags([.command, .capsLock], key: kVK_Command)) == .begin)
        precondition(hold.handle(flags(.capsLock, key: kVK_Command)) == .cancel)

        precondition(hold.handle(flags([.command, .option], key: kVK_Command)) == .cancel)
        precondition(hold.handle(flags(.command, key: kVK_Option)) == .none)
        precondition(hold.handle(flags([], key: kVK_Command)) == .cancel)

        var newWindow = ReaderCommandHold()
        precondition(newWindow.handle(flags(.command, key: kVK_Shift)) == .none,
                     "Switching windows with Command already down must not reveal hints")
        precondition(newWindow.handle(flags([], key: kVK_Command)) == .cancel)
        precondition(newWindow.handle(flags(.command, key: kVK_Command)) == .begin)
        print("Reader shortcut hints passed")
    }

    private static func flags(_ modifiers: NSEvent.ModifierFlags, key: Int) -> NSEvent {
        NSEvent.keyEvent(with: .flagsChanged, location: .zero, modifierFlags: modifiers,
                         timestamp: 0, windowNumber: 0, context: nil, characters: "",
                         charactersIgnoringModifiers: "", isARepeat: false, keyCode: UInt16(key))!
    }
}
