import PhotosUI
import SwiftUI

/// What a computer's ⋯ opens.
enum ComputerPlace { case desktop, windows, terminals, newTerminal, photos, files, chat, browse, forwards }

/// What is in a computer's ⋯, in order. Connected or not it is the same list, so that a thing is always
/// found in its place: not connected, picking one connects first. The Android app's is the same
/// (ComputerMenu.kt).
enum ComputerMenuItem: Equatable {
    case reconnect, desktop, windows, terminals, send, chat, browse, forwards, power, wake, edit, group, disconnect, delete

    /// live: connected, or on the way. failed: the last try to connect. gui: it has a screen.
    static func sections(live: Bool, failed: Bool, gui: Bool, power: Bool, wakes: Bool, saved: Bool) -> [[ComputerMenuItem]] {
        var use: [ComputerMenuItem] = gui ? [.desktop, .windows, .terminals] : [.terminals]
        use += [.send, .chat, .browse, .forwards]
        // One place for its power: what it can do while on, waking it while off.
        if live, power { use.append(.power) } else if !live, wakes { use.append(.wake) }
        return [failed && !live ? [.reconnect] : [], use, [.edit, .group],
                live ? [.disconnect] : saved ? [.delete] : []].filter { !$0.isEmpty }
    }
}

/// 传文件 from a computer's ⋯: the phone's photos or files, picked over the page shown.
struct SendPicker: ViewModifier {
    @EnvironmentObject private var model: AppModel
    /// Nothing else covers the page.
    let when: Bool
    @State private var photos: [PhotosPickerItem] = []

    private func picking(_ p: ComputerPlace) -> Binding<Bool> {
        Binding(get: { when && model.sending == p }, set: { if !$0, model.sending == p { model.sending = nil } })
    }

    func body(content: Content) -> some View {
        content
            .photosPicker(isPresented: picking(.photos), selection: $photos, maxSelectionCount: 10, matching: .any(of: [.images, .videos]))
            .fileImporter(isPresented: picking(.files), allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                if case .success(let urls) = result { model.send(files: urls, pasteInto: nil) }
            }
            .onChange(of: photos) { _, items in
                guard !items.isEmpty else { return }
                photos = []
                Task {
                    var urls: [URL] = []
                    for item in items {
                        if let f = try? await item.loadTransferable(type: PickedFile.self) { urls.append(f.url) }
                    }
                    model.send(files: urls, pasteInto: nil)
                }
            }
    }
}
