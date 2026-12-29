import AppKit
import SwiftUI

/// Lets the readers in a window translate, and says how that goes.
struct ReaderTranslationLayer: ViewModifier {
    @ObservedObject var translation: ReaderTranslation

    func body(content: Content) -> some View {
        content
            .environment(\.readerTranslation, translation)
            .modifier(SystemTranslationHost(translator: translation.system))
            .overlay(alignment: .bottom) { ReaderTranslationNotice(translation: translation) }
    }
}

private struct ReaderTranslationNotice: View {
    @ObservedObject var translation: ReaderTranslation
    @State private var showsSettings = false
    /// The language notice goes by itself.
    @State private var saidSame = false

    var body: some View {
        Group {
            switch translation.status {
            case .working(let done, let total) where translation.isWaiting:
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(done == 0 ? words("Translating…", "正在翻译…")
                         : words("Translating… \(done) of \(total)", "正在翻译… \(done)/\(total)")).monospacedDigit()
                }
                .accessibilityElement(children: .combine)
                .modifier(Plate())
                .allowsHitTesting(false)
            case .same where !saidSame:
                let language = TranslationLanguage.title(translation.language)
                Label(translation.isFixed ? words("This page is already in \(language).", "本页已是\(language)。")
                      : words("This chapter is already in \(language).", "本章已是\(language)。"), systemImage: "checkmark")
                    .modifier(Plate())
                    .allowsHitTesting(false)
                    .task {
                        try? await Task.sleep(for: .seconds(2.5))
                        if !Task.isCancelled { saidSame = true }
                    }
            case .failed(let message, let needsSetup):
                HStack(spacing: 10) {
                    Label(message, systemImage: "exclamationmark.circle").fixedSize(horizontal: false, vertical: true)
                    if needsSetup {
                        Button(words("Set Up AI…", "设置 AI…")) { showsSettings = true }
                    }
                    Button(words("Try Again", "重试"), action: translation.retry)
                    Button { translation.setMode(.original) } label: { Image(systemName: "xmark") }
                        .buttonStyle(.borderless)
                        .accessibilityLabel(words("Dismiss", "关闭提示"))
                }
                .controlSize(.small)
                .frame(maxWidth: 560)
                .modifier(Plate())
            default:
                EmptyView()
            }
        }
        .animation(ReaderLook.slow, value: translation.status)
        .onChange(of: translation.status) { status in if status != .same { saidSame = false } }
        .sheet(isPresented: $showsSettings, onDismiss: translation.retry) { AISettingsSheet() }
    }

    private struct Plate: ViewModifier {
        func body(content: Content) -> some View {
            content
                .font(.callout)
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: ReaderLook.cornerLarge))
                .overlay { RoundedRectangle(cornerRadius: ReaderLook.cornerLarge).strokeBorder(.primary.opacity(0.12)) }
                .padding(14)
                .transition(.opacity)
        }
    }
}

extension ReaderTranslation {
    var againTitle: String {
        isFixed ? words("Translate This Page Again", "重新翻译本页") : words("Translate This Chapter Again", "重新翻译本章")
    }
}

extension ReaderTranslation.Choice {
    @MainActor var title: String {
        switch self {
        case .automatic: words("Automatic", "自动")
        case .system: words("System Translation (on this Mac)", "系统翻译（在本机完成）")
        case .model:
            (try? AIConfiguration.configured()).map { words("AI Model (\($0.model))", "AI 模型（\($0.model)）") }
                ?? words("AI Model", "AI 模型")
        }
    }

    @MainActor static var offered: [Self] { SystemTranslator.isAvailable ? allCases : [.model] }
}

/// The same choices in the View menu.
struct ReaderTranslationCommands: View {
    @ObservedObject var translation: ReaderTranslation

    var body: some View {
        Button(translation.mode == .original ? words("Translate", "翻译") : words("Show Original", "显示原文"),
               action: translation.toggle)
            .keyboardShortcut("t", modifiers: [.command, .control])
            .disabled(!translation.hasPage)
        Menu(words("Translation", "翻译选项")) {
            Picker(words("Show", "显示"), selection: Binding(get: { translation.mode }, set: translation.setMode)) {
                ForEach(translation.modes, id: \.self) { Text($0.title).tag($0) }
            }
            .pickerStyle(.inline)
            Picker(words("Translate Into", "译为"), selection: Binding(get: { translation.language }, set: translation.setLanguage)) {
                ForEach(TranslationLanguage.all, id: \.self) { Text(TranslationLanguage.title($0)).tag($0) }
            }
            Picker(words("Translate With", "翻译引擎"), selection: Binding(get: { translation.choice }, set: translation.setChoice)) {
                ForEach(ReaderTranslation.Choice.offered, id: \.self) { Text($0.title).tag($0) }
            }
            Divider()
            Button(translation.againTitle, action: translation.translateAgain)
                .disabled(translation.mode == .original)
            Button(words("Remove This Book’s Translations", "清除本书译文"), action: translation.clear)
                .disabled(!translation.canClear)
        }
        .disabled(!translation.hasPage)
    }
}

/// And under the button in the toolbar.
@MainActor
enum ReaderTranslationMenu {
    static func show(for translation: ReaderTranslation) {
        guard let window = NSApp.keyWindow ?? NSApp.mainWindow, let view = window.contentView else { return }
        let point = view.convert(window.convertPoint(fromScreen: NSEvent.mouseLocation), from: nil)
        menu(for: translation).popUp(positioning: nil, at: point, in: view)
    }

    static func menu(for translation: ReaderTranslation) -> NSMenu {
        let menu = NSMenu()
        menu.autoenablesItems = false
        func item(_ title: String, isOn: Bool = false, isEnabled: Bool = true, _ run: @escaping () -> Void) -> NSMenuItem {
            let item = ReaderBookSwitcher.action(title, run: run)
            item.state = isOn ? .on : .off
            item.isEnabled = isEnabled
            return item
        }
        func submenu(_ title: String, _ items: [NSMenuItem]) -> NSMenuItem {
            let parent = NSMenuItem(title: title, action: nil, keyEquivalent: "")
            let menu = NSMenu()
            menu.autoenablesItems = false
            items.forEach(menu.addItem)
            parent.submenu = menu
            return parent
        }
        for mode in translation.modes {
            menu.addItem(item(mode.title, isOn: translation.mode == mode) { translation.setMode(mode) })
        }
        menu.addItem(.separator())
        menu.addItem(submenu(words("Translate Into", "译为") + "  " + TranslationLanguage.title(translation.language), TranslationLanguage.all.map { language in
            item(TranslationLanguage.title(language), isOn: translation.language == language) { translation.setLanguage(language) }
        }))
        menu.addItem(submenu(words("Translate With", "翻译引擎"), ReaderTranslation.Choice.offered.map { choice in
            item(choice.title, isOn: translation.choice == choice) { translation.setChoice(choice) }
        }))
        menu.addItem(.separator())
        menu.addItem(item(translation.againTitle, isEnabled: translation.mode != .original) {
            translation.translateAgain()
        })
        menu.addItem(item(words("Remove This Book’s Translations", "清除本书译文"), isEnabled: translation.canClear) { translation.clear() })
        return menu
    }
}
