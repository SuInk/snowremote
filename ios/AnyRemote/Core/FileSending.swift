import CoreTransferable
import PhotosUI
import Foundation
import Mobilecore
import SwiftUI
import UniformTypeIdentifiers

/// A file on its way to the computer, for the progress capsule.
struct Upload: Equatable {
    var name: String
    var sent: Int64 = 0
    var total: Int64 = 0
    var done = false
    var pasted = false
    var savedAs = ""
    var error: String?

    var fraction: Double { total > 0 ? Double(sent) / Double(total) : 0 }
}

/// A photo or video from the picker, copied out as a file (videos can be large: never whole in memory).
struct PickedFile: Transferable {
    let url: URL

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(importedContentType: .movie) { PickedFile(url: try copyOut($0.file)) }
        FileRepresentation(importedContentType: .image) { PickedFile(url: try copyOut($0.file)) }
        FileRepresentation(importedContentType: .item) { PickedFile(url: try copyOut($0.file)) }
    }

    static func copyOut(_ file: URL) throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("outgoing/\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let dst = dir.appendingPathComponent(file.lastPathComponent)
        try FileManager.default.copyItem(at: file, to: dst)
        return dst
    }
}

extension AppModel {
    /// Sends files to the connected computer, one after another. With window set, each is pasted
    /// into it (a picture lands in a chat box as a picture); otherwise it's only saved in the
    /// computer's ~/Downloads/AnyRemote. done gets the saved paths.
    func send(files: [URL], pasteInto window: UInt32?, done: (([String]) -> Void)? = nil) {
        guard let core, connection.phase == .connected else {
            alert = "先连接一台电脑，再发送文件"
            return
        }
        Task {
            var saved: [String] = []
            for url in files {
                let scoped = url.startAccessingSecurityScopedResource()
                defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                let id = UUID().uuidString
                currentUploadID = id
                upload = Upload(name: url.lastPathComponent)
                let result: Result<FileResult, Error> = await Task.detached {
                    do {
                        var err: NSError?
                        let json = core.sendFile(id, path: url.path, name: url.lastPathComponent,
                                                 windowID: Int64(window ?? 0), paste: window != nil, error: &err)
                        if let err { throw err }
                        return .success(try JSONDecoder().decode(FileResult.self, from: Data(json.utf8)))
                    } catch {
                        return .failure(error)
                    }
                }.value
                switch result {
                case .success(let r):
                    saved.append(r.path)
                    upload?.done = true
                    upload?.pasted = r.pasted
                    upload?.savedAs = r.path
                case .failure(let e):
                    upload?.error = e.localizedDescription
                }
                if url.path.hasPrefix(FileManager.default.temporaryDirectory.path) {
                    try? FileManager.default.removeItem(at: url.deletingLastPathComponent())
                }
                if upload?.error != nil { break }
            }
            done?(saved)
            let shown = upload
            try? await Task.sleep(for: .seconds(shown?.error == nil ? 2.5 : 5))
            if upload == shown { upload = nil }
        }
    }

    func noteUploadProgress(_ data: Data) {
        guard let p = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return }
        if let id = p["upload_id"] as? String,
           chat.progress(id, sent: (p["sent"] as? NSNumber)?.int64Value ?? 0, total: (p["total"] as? NSNumber)?.int64Value ?? 0) { return }
        if let id = p["upload_id"] as? String, transferProgress[id] != nil {
            let sent = (p["sent"] as? NSNumber)?.doubleValue ?? 0, total = (p["total"] as? NSNumber)?.doubleValue ?? 0
            transferProgress[id] = total > 0 ? sent / total : 0
            return
        }
        guard p["upload_id"] as? String == currentUploadID else { return }
        upload?.sent = (p["sent"] as? NSNumber)?.int64Value ?? 0
        upload?.total = (p["total"] as? NSNumber)?.int64Value ?? 0
    }
}

struct FileResult: Decodable {
    var ok: Bool
    var path: String
    var pasted: Bool

    enum CodingKeys: String, CodingKey { case ok, path, pasted }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        pasted = try c.decodeIfPresent(Bool.self, forKey: .pasted) ?? false
    }
}

/// The capsule showing a file on its way, and where it went.
struct UploadCapsule: View {
    let upload: Upload

    var body: some View {
        HStack(spacing: 10) {
            if let error = upload.error {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                Text("\(upload.name) 没发出去：\(error)").lineLimit(2)
            } else if upload.done {
                Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
                Text(upload.pasted ? "已发到电脑并粘贴" : "已存到电脑的 下载/AnyRemote").lineLimit(1)
            } else {
                ProgressView(value: upload.fraction).progressViewStyle(.circular).controlSize(.small)
                Text("正在发送 \(upload.name)  \(Int(upload.fraction * 100))%").lineLimit(1)
            }
        }
        .font(.footnote.weight(.medium))
        .padding(.horizontal, 14).padding(.vertical, 10)
        .background(.ultraThinMaterial, in: Capsule())
        .padding(.horizontal, 20)
        .transition(.move(edge: .top).combined(with: .opacity))
    }
}

/// Presents photo/video and file pickers controlled by external bindings, passing picked URLs to `onPick`.
struct AttachPicker: ViewModifier {
    @Binding var photos: Bool
    @Binding var files: Bool
    let onPick: ([URL]) -> Void
    @State private var pickedPhotos: [PhotosPickerItem] = []

    func body(content: Content) -> some View {
        content
            .photosPicker(isPresented: $photos, selection: $pickedPhotos, maxSelectionCount: 10, matching: .any(of: [.images, .videos]))
            .fileImporter(isPresented: $files, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                if case .success(let urls) = result { onPick(urls) }
            }
            .onChange(of: pickedPhotos) { _, items in
                guard !items.isEmpty else { return }
                pickedPhotos = []
                Task {
                    var urls: [URL] = []
                    for item in items {
                        if let f = try? await item.loadTransferable(type: PickedFile.self) { urls.append(f.url) }
                    }
                    onPick(urls)
                }
            }
    }
}

/// The + button: a photo or a file from the phone, handed to onPick (to send it to the computer).
struct AttachMenu: View {
    var symbol = "plus"
    var barName: String? // in the row under a remote screen (BarIcon)
    var tile: AnyView? // shown in place of the round button
    let onPick: ([URL]) -> Void
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingPhotos = false
    @State private var pickingFiles = false

    var body: some View {
        Menu {
            Button { pickingPhotos = true } label: { Label("照片或视频", systemImage: "photo.on.rectangle") }
            Button { pickingFiles = true } label: { Label("文件", systemImage: "doc") }
        } label: {
            if let tile { tile } else { if let barName { BarIcon(symbol: symbol, name: barName) } else { Image(systemName: symbol).font(.system(size: 16, weight: .semibold)).frame(width: 36, height: 36) } }
        }
        .glassButtonStyle()
        .buttonBorderShape(.circle)
        .accessibilityLabel("发送照片或文件到电脑")
        .photosPicker(isPresented: $pickingPhotos, selection: $photos, maxSelectionCount: 10, matching: .any(of: [.images, .videos]))
        .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result { onPick(urls) }
        }
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            Task {
                var urls: [URL] = []
                for item in items {
                    if let f = try? await item.loadTransferable(type: PickedFile.self) { urls.append(f.url) }
                }
                onPick(urls)
            }
        }
    }
}

/// Files shared to AnyRemote from another app: which computer window they go into, or just saved.
struct IncomingFilesView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let files: [URL]
    @State private var target: UInt32 = 0

    private var windows: [(AppEntry, WindowInfo)] {
        let apps = (model.snapshot?.apps ?? []).sorted { $0.isAICoding && !$1.isAICoding }
        return apps.flatMap { app in app.windows.map { (app, $0) } }
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("要发送的文件") {
                    ForEach(files, id: \.self) { Label($0.lastPathComponent, systemImage: "doc") }
                }
                if model.connection.phase == .connected {
                    Section {
                        Picker("发到", selection: $target) {
                            Text("只存到电脑的 下载/AnyRemote").tag(UInt32(0))
                            ForEach(windows, id: \.1.windowID) { app, w in
                                Text(w.title.isEmpty || w.title == app.name ? "粘贴到 \(app.name)" : "粘贴到 \(app.name) · \(w.title)")
                                    .tag(w.windowID)
                            }
                        }
                        .pickerStyle(.inline)
                        .labelsHidden()
                    } header: {
                        Text("发到 \(model.connection.host.hostname)")
                    }
                } else {
                    Section {
                        Text("还没有连接电脑。先在「电脑」里连上一台，再从其他 App 分享过来。").foregroundStyle(Color.secondary)
                    }
                }
            }
            .navigationTitle("发送到电脑")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("发送") {
                        model.send(files: files, pasteInto: target == 0 ? nil : target)
                        dismiss()
                    }
                    .disabled(model.connection.phase != .connected)
                }
            }
        }
    }
}
