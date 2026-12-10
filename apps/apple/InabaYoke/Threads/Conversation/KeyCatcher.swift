import GameController
import UIKit

/// Where the keyboard types for a screen shown from the host (the thread's browser, its desktop, a device), as the
/// web's catcher (web/src/modules/browser/ime.ts): typing reaches the screen as text, not keys, so an input method
/// composes here, on this device, and the screen takes the result. What the field holds is compared with what the
/// screen was given, so a keyboard that edits what it typed (the Korean one, joining jamo into a syllable, or a
/// correction) reaches it as Backspaces and the new text.
final class KeyCatcher: UITextField, UITextFieldDelegate {
    enum Typed {
        case text(String)
        /// What an input method is composing, for a screen that shows it; empty when it ends.
        case composition(String)
        /// Backspace or Enter.
        case key(String)
    }

    var send: (Typed) -> Void = { _ in }
    /// A hardware keyboard's press (true) or release, offered first to the screen: true when it took it, else it
    /// types into the field. Not offered while an input method composes, whose keys are its own.
    var press: (UIKey, Bool) -> Bool = { _, _ in false }
    /// The text the screen was given from the field, and the composition it shows.
    private var given = ""
    private var composing = ""

    override init(frame: CGRect) {
        super.init(frame: frame)
        (autocorrectionType, autocapitalizationType, spellCheckingType) = (.no, .none, .no)
        (smartQuotesType, smartDashesType, smartInsertDeleteType) = (.no, .no, .no)
        (textColor, tintColor, backgroundColor) = (.clear, .clear, .clear)
        accessibilityLabel = String(localized: "Typing into the page")
        // iPhone's keyboard has no key of its own to put it away.
        let bar = UIToolbar()
        bar.items = [.flexibleSpace(),
                     UIBarButtonItem(title: String(localized: "Paste"), image: UIImage(systemName: "doc.on.clipboard"),
                                     primaryAction: UIAction { [weak self] _ in self?.paste(nil) }),
                     UIBarButtonItem(title: String(localized: "Hide Keyboard"), image: UIImage(systemName: "keyboard.chevron.compact.down"),
                                     primaryAction: UIAction { [weak self] _ in self?.resignFirstResponder() })]
        bar.sizeToFit()
        inputAccessoryView = bar
        delegate = self
        addTarget(self, action: #selector(changed), for: .editingChanged)
        for name in [NSNotification.Name.GCKeyboardDidConnect, .GCKeyboardDidDisconnect] {
            NotificationCenter.default.addObserver(self, selector: #selector(keyboardsChanged), name: name, object: nil)
        }
    }

    required init?(coder: NSCoder) { fatalError() }

    /// The row over the keyboard, shown only when no hardware keyboard is attached, which has its keys, and ⌘V.
    private var row: UIView?
    override var inputAccessoryView: UIView? {
        get { GCKeyboard.coalesced == nil ? row : nil }
        set { row = newValue }
    }

    @objc private func keyboardsChanged() {
        if isFirstResponder { reloadInputViews() }
    }

    /// A tap is a new focus on the screen, maybe another field: what this one was composing ends, and the field starts
    /// over, so text typed for one never carries into the next, as the web's field empties after every input.
    func reset() {
        if !composing.isEmpty { send(.composition("")) }
        // Set, not unmarkText(), which would commit the marked text and send it.
        (text, given, composing) = ("", "", "")
    }

    @objc private func changed() {
        let all = (text ?? "") as NSString
        var committed = all as String
        var marked = ""
        if let range = markedTextRange {
            let start = offset(from: beginningOfDocument, to: range.start)
            let end = offset(from: beginningOfDocument, to: range.end)
            marked = all.substring(with: NSRange(location: start, length: end - start))
            committed = all.substring(to: start) + all.substring(from: end)
        }
        let same = zip(given, committed).prefix { $0 == $1 }.count
        let removed = given.count - same
        let added = String(committed.dropFirst(same))
        if removed > 0 {
            if !composing.isEmpty { send(.composition("")); composing = "" }
            for _ in 0..<removed { send(.key("Backspace")) }
        }
        // Text also ends the composition shown.
        if !added.isEmpty { send(.text(added)); composing = "" }
        if marked != composing { send(.composition(marked)); composing = marked }
        given = committed
    }

    /// Enter is the one acting key that also types, which is what submits a form. The field starts over after it.
    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        send(.key("Enter"))
        (text, given, composing) = ("", "", "")
        return false
    }

    /// With nothing left in the field, Backspace goes on to the screen's own text.
    override func deleteBackward() {
        if (text ?? "").isEmpty { send(.key("Backspace")) } else { super.deleteBackward() }
    }

    /// This device's clipboard, as text, as the web's paste.
    override func paste(_ sender: Any?) {
        if let s = UIPasteboard.general.string, !s.isEmpty { send(.text(s)) }
    }

    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        action == #selector(paste(_:)) ? UIPasteboard.general.hasStrings : super.canPerformAction(action, withSender: sender)
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        let rest = presses.filter { p in markedTextRange != nil || !(p.key.map { press($0, true) } ?? false) }
        if !rest.isEmpty { super.pressesBegan(rest, with: event) }
    }

    override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        let rest = presses.filter { p in markedTextRange != nil || !(p.key.map { press($0, false) } ?? false) }
        if !rest.isEmpty { super.pressesEnded(rest, with: event) }
    }

    override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        pressesEnded(presses, with: event)
    }
}

/// The keys a touch keyboard lacks, in a row over it, as the terminal has: Escape, Tab, the arrows and the like, and
/// for a desktop the modifiers, held for the next key or tap, then let go. Ends with the catcher's Paste and Hide
/// Keyboard.
final class KeyRow: UIInputView {
    struct Key {
        let name: String
        let title: String?
        let image: String?
        let label: String?
    }

    private static func cap(_ name: String, _ title: String? = nil) -> Key { Key(name: name, title: title ?? name, image: nil, label: nil) }
    private static func arrow(_ name: String, _ image: String, _ label: String) -> Key { Key(name: name, title: nil, image: image, label: label) }

    /// A desktop's: as DesktopKey names them.
    static let desktopKeys: [Key] = [
        KeyRow.cap("Escape", "Esc"), KeyRow.cap("Tab"),
        KeyRow.arrow("ArrowLeft", "arrow.left", String(localized: "Left Arrow")), KeyRow.arrow("ArrowUp", "arrow.up", String(localized: "Up Arrow")),
        KeyRow.arrow("ArrowDown", "arrow.down", String(localized: "Down Arrow")), KeyRow.arrow("ArrowRight", "arrow.right", String(localized: "Right Arrow")),
        KeyRow.cap("Home"), KeyRow.cap("End"), KeyRow.cap("PageUp", "PgUp"), KeyRow.cap("PageDown", "PgDn"), KeyRow.cap("Delete", "Del"),
    ] + (1...12).map { KeyRow.cap("F\($0)") }

    /// A device's: what its stream sends as keys.
    static let deviceKeys: [Key] = Array(desktopKeys[0..<11])

    /// A hardware keyboard's acting keys, by the names a desktop and a device take them by; Backspace and Enter are
    /// left to the catcher's field, which keeps in step with them.
    static let hidNames: [UIKeyboardHIDUsage: String] = {
        var names: [UIKeyboardHIDUsage: String] = [
            .keyboardTab: "Tab", .keyboardEscape: "Escape", .keyboardPageUp: "PageUp", .keyboardPageDown: "PageDown", .keyboardEnd: "End",
            .keyboardHome: "Home", .keyboardLeftArrow: "ArrowLeft", .keyboardUpArrow: "ArrowUp", .keyboardRightArrow: "ArrowRight",
            .keyboardDownArrow: "ArrowDown", .keyboardDeleteForward: "Delete",
        ]
        let f: [UIKeyboardHIDUsage] = [.keyboardF1, .keyboardF2, .keyboardF3, .keyboardF4, .keyboardF5, .keyboardF6, .keyboardF7, .keyboardF8,
                                       .keyboardF9, .keyboardF10, .keyboardF11, .keyboardF12]
        for (i, usage) in f.enumerated() { names[usage] = "F\(i + 1)" }
        return names
    }()

    private var modifierButtons: [(name: String, button: UIButton)] = []

    /// - parameter modifiers: whether Control, Alt, Meta and Shift are offered, held for the next key.
    init(catcher: KeyCatcher, modifiers: Bool, keys: [Key], press: @escaping (String) -> Void) {
        super.init(frame: CGRect(x: 0, y: 0, width: 0, height: 48), inputViewStyle: .keyboard)
        autoresizingMask = .flexibleWidth
        let row = UIStackView()
        (row.axis, row.spacing, row.alignment) = (.horizontal, 6, .center)
        if modifiers {
            for (name, title) in [("Control", "Ctrl"), ("Alt", "Alt"), ("Meta", "Meta"), ("Shift", "Shift")] {
                let b = UIButton(configuration: .gray())
                b.changesSelectionAsPrimaryAction = true
                b.configurationUpdateHandler = { b in
                    var c: UIButton.Configuration = b.isSelected ? .filled() : .gray()
                    (c.title, c.buttonSize) = (title, .small)
                    b.configuration = c
                }
                b.accessibilityLabel = name
                modifierButtons.append((name, b))
                row.addArrangedSubview(b)
            }
        }
        for key in keys {
            var c = UIButton.Configuration.gray()
            (c.title, c.buttonSize) = (key.title, .small)
            c.image = key.image.flatMap { UIImage(systemName: $0) }
            let b = UIButton(configuration: c, primaryAction: UIAction { _ in press(key.name) })
            if let label = key.label { b.accessibilityLabel = label }
            row.addArrangedSubview(b)
        }
        let scroller = UIScrollView()
        scroller.showsHorizontalScrollIndicator = false
        row.translatesAutoresizingMaskIntoConstraints = false
        scroller.addSubview(row)
        // The catcher's own Paste and Hide Keyboard, as its bar has them.
        let ends: [(label: String, image: String, run: () -> Void)] = [
            (String(localized: "Paste"), "doc.on.clipboard", { [weak catcher] in catcher?.paste(nil) }),
            (String(localized: "Hide Keyboard"), "keyboard.chevron.compact.down", { [weak catcher] in _ = catcher?.resignFirstResponder() }),
        ]
        let line = UIStackView(arrangedSubviews: [scroller as UIView] + ends.map { end -> UIView in
            var c = UIButton.Configuration.plain()
            c.image = UIImage(systemName: end.image)
            let b = UIButton(configuration: c, primaryAction: UIAction { _ in end.run() })
            b.accessibilityLabel = end.label
            b.setContentHuggingPriority(.required, for: .horizontal)
            b.setContentCompressionResistancePriority(.required, for: .horizontal)
            return b
        })
        line.translatesAutoresizingMaskIntoConstraints = false
        addSubview(line)
        NSLayoutConstraint.activate([
            line.leadingAnchor.constraint(equalTo: safeAreaLayoutGuide.leadingAnchor, constant: 8),
            line.trailingAnchor.constraint(equalTo: safeAreaLayoutGuide.trailingAnchor),
            line.topAnchor.constraint(equalTo: topAnchor),
            line.bottomAnchor.constraint(equalTo: bottomAnchor),
            row.leadingAnchor.constraint(equalTo: scroller.contentLayoutGuide.leadingAnchor),
            row.trailingAnchor.constraint(equalTo: scroller.contentLayoutGuide.trailingAnchor),
            row.topAnchor.constraint(equalTo: scroller.contentLayoutGuide.topAnchor),
            row.bottomAnchor.constraint(equalTo: scroller.contentLayoutGuide.bottomAnchor),
            row.heightAnchor.constraint(equalTo: scroller.frameLayoutGuide.heightAnchor),
        ])
    }

    required init?(coder: NSCoder) { fatalError() }

    /// The modifiers held, which the next key or tap goes with; they are let go as it goes.
    func release() -> [String] {
        let held = modifierButtons.filter { $0.button.isSelected }.map(\.name)
        for m in modifierButtons { m.button.isSelected = false }
        return held
    }
}
