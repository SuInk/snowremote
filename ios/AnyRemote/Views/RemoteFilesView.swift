import SwiftUI
import UIKit
import UniformTypeIdentifiers

/// A folder of the computer, as the core lists it.
struct RemoteFolder: Decodable {
    var path: String
    var parent: String?
    var home: String?
    var entries: [RemoteFile]
}

struct RemoteFile: Decodable, Identifiable, Hashable {
    var name: String
    var dir: Bool
    var size: Int64
    var modTime: Int64
    var hidden: Bool
    var id: String { name }

    enum CodingKeys: String, CodingKey { case name, dir, size, modTime = "mod_time", hidden }

    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        dir = try c.decodeIfPresent(Bool.self, forKey: .dir) ?? false
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        modTime = try c.decodeIfPresent(Int64.self, forKey: .modTime) ?? 0
        hidden = try c.decodeIfPresent(Bool.self, forKey: .hidden) ?? false
    }

    var icon: String {
        if dir { return "folder.fill" }
        let t = UTType(filenameExtension: (name as NSString).pathExtension)
        if t?.conforms(to: .image) == true { return "photo" }
        if t?.conforms(to: .movie) == true { return "film" }
        if t?.conforms(to: .audio) == true { return "music.note" }
        if t?.conforms(to: .pdf) == true { return "doc.richtext" }
        if t?.conforms(to: .archive) == true { return "doc.zipper" }
        if t?.conforms(to: .sourceCode) == true || t?.conforms(to: .text) == true { return "doc.text" }
        return "doc"
    }
}

/// 电脑文件: browse the connected computer's folders, take files to this phone (then save them to
/// Files or share them), and send files into the folder shown.
struct RemoteFilesView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var folder: RemoteFolder?
    @State private var loading = false
    @State private var error: String?
    @State private var showHidden = false
    @State private var query = ""
    @State private var searching = false
    @AppStorage("filesOrder") private var sort: FileSort = .time
    @State private var downloading: (id: String, name: String)?
    @State private var uploading: (id: String, name: String)?
    @State private var shared: URL?
    @State private var importing = false

    private let places = [("主目录", ""), ("桌面", "Desktop"), ("下载", "Downloads"), ("文稿", "Documents")]

    /// Whether the folder shown is one of the places.
    private func at(_ place: String) -> Bool {
        guard let crumbs = folder?.crumbs, crumbs.first?.name == "主目录" else { return false }
        return crumbs.dropFirst().map(\.name) == (place.isEmpty ? [] : [place])
    }

    var body: some View {
        NavigationStack {
            List {
                if !searching {
                    Section {
                        HStack(spacing: 8) {
                            ForEach(places, id: \.0) { p in
                                Button { load(p.1.isEmpty ? "~" : "~/" + p.1) } label: {
                                    Text(p.0)
                                        .font(.subheadline.weight(.medium))
                                        .lineLimit(1).minimumScaleFactor(0.7)
                                        .foregroundStyle(at(p.1) ? Color.white : Color.primary)
                                        .frame(maxWidth: .infinity, minHeight: 36)
                                        .background(at(p.1) ? Color.accentColor : Color(uiColor: .secondarySystemGroupedBackground), in: Capsule())
                                }
                                .buttonStyle(.bouncy)
                                .accessibilityAddTraits(at(p.1) ? .isSelected : [])
                            }
                        }
                        .listRowInsets(EdgeInsets())
                        .listRowBackground(Color.clear)
                    }
                }
                if let folder {
                    let shown = folder.shown(sort, hidden: showHidden, query: query)
                    Section {
                        if shown.isEmpty {
                            Text(query.isEmpty ? "空文件夹" : "这个文件夹里没有「\(query)」").foregroundStyle(.secondary)
                        }
                        ForEach(shown) { f in
                            Button { open(f, in: folder.path) } label: { row(f) }
                                .buttonStyle(.plain)
                                .disabled(downloading != nil && !f.dir)
                        }
                    } header: {
                        pathBar(folder)
                    }
                }
                if let error {
                    Section { Text(error).foregroundStyle(.red) }
                }
            }
            .listSectionSpacing(8)
            .contentMargins(.top, 8, for: .scrollContent)
            .overlay {
                if loading && folder == nil { ProgressView() }
            }
            .safeAreaInset(edge: .bottom) { transferBar }
            .navigationTitle("电脑文件")
            .navigationBarTitleDisplayMode(.inline)
            .pageSearch($query, $searching, prompt: "搜索这个文件夹")
            .toolbar {
                ComputerPageBar(title: "电脑文件", computer: model.connection.host.hostname) { dismiss() }
                ToolbarItemGroup(placement: .primaryAction) {
                    SearchButton(label: "搜索这个文件夹", searching: $searching)
                    Button { importing = true } label: { Image(systemName: "square.and.arrow.up") }
                        .accessibilityLabel("上传到这个文件夹")
                        .disabled(folder == nil || uploading != nil)
                    Menu {
                        Toggle("显示隐藏文件", isOn: $showHidden)
                        Button { if let p = folder?.path { load(p) } } label: { Label("刷新", systemImage: "arrow.clockwise") }
                    } label: { Image(systemName: "ellipsis") }
                        .accessibilityLabel("更多")
                }
            }
            .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { r in
                if case .success(let urls) = r { upload(urls) }
            }
            .sheet(item: Binding(get: { shared.map(SharedFile.init) }, set: { if $0 == nil { shared = nil } })) { s in
                ActivitySheet(url: s.url).ignoresSafeArea()
            }
        }
        .onAppear {
            guard folder == nil else { return }
            #if DEBUG
            if let p = ProcessInfo.processInfo.environment["ANYREMOTE_TEST_FILES"], p.hasPrefix("/") { load(p); return }
            #endif
            load("~")
        }
    }

    /// Where this folder is, each one above it a tap away, and the order at the right.
    private func pathBar(_ folder: RemoteFolder) -> some View {
        let crumbs = folder.crumbs
        return HStack(spacing: 8) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(Array(crumbs.enumerated()), id: \.offset) { i, c in
                        if i > 0 { Text("›").foregroundStyle(Color.secondary) }
                        if i == crumbs.count - 1 {
                            Text(c.name).foregroundStyle(Color.primary)
                        } else {
                            Button(c.name) { load(c.path) }
                        }
                    }
                }
                .frame(minHeight: 32)
            }
            .defaultScrollAnchor(.trailing, for: .initialOffset)
            .defaultScrollAnchor(.trailing, for: .sizeChanges)
            .defaultScrollAnchor(.leading, for: .alignment)
            Menu {
                Picker("排序", selection: $sort) {
                    ForEach(FileSort.allCases, id: \.self) { Text($0.rawValue).tag($0) }
                }
            } label: {
                HStack(spacing: 3) {
                    Text(sort.rawValue)
                    Image(systemName: "chevron.up.chevron.down").font(.caption2)
                }
                .frame(minHeight: 32)
            }
            .accessibilityLabel("排序：" + sort.rawValue)
        }
        .font(.subheadline)
        .textCase(nil)
    }

    private func row(_ f: RemoteFile) -> some View {
        HStack(spacing: 12) {
            Image(systemName: f.icon)
                .foregroundStyle(f.dir ? Color.accentColor : Color.secondary)
                .frame(width: 28)
            VStack(alignment: .leading, spacing: 2) {
                Text(f.name).foregroundStyle(f.hidden ? Color.secondary : Color.primary).lineLimit(1)
                Text(detail(f)).font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            if f.dir {
                Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(.tertiary)
            } else if downloading?.name == f.name {
                ProgressView()
            } else {
                Image(systemName: "arrow.down.circle").foregroundStyle(.tint)
            }
        }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
        .accessibilityLabel(f.dir ? "\(f.name)，文件夹" : "\(f.name)，\(detail(f))，下载")
    }

    @ViewBuilder
    private var transferBar: some View {
        let item = downloading ?? uploading
        if let item {
            let frac = model.transferProgress[item.id] ?? 0
            HStack(spacing: 12) {
                Image(systemName: downloading != nil ? "arrow.down.circle.fill" : "arrow.up.circle.fill").foregroundStyle(.tint)
                VStack(alignment: .leading, spacing: 4) {
                    Text((downloading != nil ? "正在下载 " : "正在上传 ") + item.name).font(.subheadline).lineLimit(1)
                    ProgressView(value: frac)
                }
                if downloading != nil {
                    Button("取消") { model.core?.cancelDownload(item.id) }
                }
            }
            .padding(12)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
            .padding(.horizontal, 16)
            .padding(.bottom, 8)
        }
    }

    private func detail(_ f: RemoteFile) -> String {
        let date = Date(timeIntervalSince1970: TimeInterval(f.modTime)).formatted(date: .abbreviated, time: .shortened)
        return f.dir ? date : ByteCountFormatter.string(fromByteCount: f.size, countStyle: .file) + " · " + date
    }

    private func load(_ path: String) {
        guard let core = model.core else { return }
        loading = true
        Task {
            let r: Result<RemoteFolder, Error> = await Task.detached {
                do {
                    var err: NSError?
                    let json = core.listDir(path, error: &err)
                    if let err { throw err }
                    return .success(try JSONDecoder().decode(RemoteFolder.self, from: Data(json.utf8)))
                } catch { return .failure(error) }
            }.value
            loading = false
            switch r {
            case .success(let f):
                if f.path != folder?.path { query = ""; searching = false }
                folder = f; error = nil
            case .failure(let e): error = e.localizedDescription
            }
        }
    }

    private func open(_ f: RemoteFile, in dir: String) {
        let path = (dir as NSString).appendingPathComponent(f.name)
        if f.dir { load(path); return }
        guard let core = model.core, downloading == nil else { return }
        let id = UUID().uuidString
        model.transferProgress[id] = 0
        downloading = (id, f.name)
        let localDir = FileManager.default.temporaryDirectory.appendingPathComponent("incoming/\(id)", isDirectory: true).path
        Task {
            let r: Result<URL, Error> = await Task.detached {
                var err: NSError?
                let saved = core.downloadFile(id, remotePath: path, localDir: localDir, error: &err)
                if let err { return .failure(err) }
                return .success(URL(fileURLWithPath: saved))
            }.value
            model.transferProgress[id] = nil
            downloading = nil
            switch r {
            case .success(let url): shared = url
            case .failure(let e): if e.localizedDescription != "已取消" { error = e.localizedDescription }
            }
        }
    }

    private func upload(_ urls: [URL]) {
        guard let core = model.core, let dir = folder?.path else { return }
        Task {
            for url in urls {
                let id = UUID().uuidString
                model.transferProgress[id] = 0
                uploading = (id, url.lastPathComponent)
                let r: String? = await Task.detached {
                    let scoped = url.startAccessingSecurityScopedResource()
                    defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                    var err: NSError?
                    _ = core.sendFile(to: id, path: url.path, name: url.lastPathComponent, dir: dir, error: &err)
                    return err?.localizedDescription
                }.value
                model.transferProgress[id] = nil
                uploading = nil
                if let r { error = r; break }
            }
            load(dir)
        }
    }
}

private struct SharedFile: Identifiable {
    let url: URL
    var id: String { url.path }
}

/// The system share sheet for a downloaded file: 存储到「文件」, AirDrop, open in an app.
struct ActivitySheet: UIViewControllerRepresentable {
    let url: URL
    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: [url], applicationActivities: nil)
    }
    func updateUIViewController(_ vc: UIActivityViewController, context: Context) {}
}
