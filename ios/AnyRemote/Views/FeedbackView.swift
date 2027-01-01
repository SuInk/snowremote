import SwiftUI
import PhotosUI
import UniformTypeIdentifiers

private struct FeedbackAttachment: Identifiable, Sendable {
    let id = UUID()
    let name: String
    let data: Data

    nonisolated static func read(_ url: URL, remaining: Int) throws -> FeedbackAttachment {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        guard try url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
            throw CocoaError(.fileReadUnknown)
        }
        let file = try FileHandle(forReadingFrom: url)
        defer { try? file.close() }
        let data = try file.read(upToCount: remaining + 1) ?? Data()
        guard !data.isEmpty else { throw CocoaError(.fileReadUnknown) }
        guard data.count <= remaining else { throw CocoaError(.fileReadTooLarge) }
        return FeedbackAttachment(name: url.lastPathComponent, data: data)
    }
}

/// A 反馈 that couldn't be sent, kept until it can: no network is when connecting fails, too.
struct FeedbackDraft: Codable, Equatable {
    var category: Int
    var message: String
    var contact: String
    var report: String

    private static let key = "feedbackDraft"

    static func load(from d: UserDefaults = .standard) -> FeedbackDraft? {
        d.data(forKey: key).flatMap { try? JSONDecoder().decode(FeedbackDraft.self, from: $0) }
    }

    static func save(_ draft: FeedbackDraft?, to d: UserDefaults = .standard) {
        if let draft, let data = try? JSONEncoder().encode(draft) { d.set(data, forKey: key) } else { d.removeObject(forKey: key) }
    }
}

/// The small way out under a connection that failed or never comes up.
struct FeedbackLink: View {
    let text: String
    let color: Color
    let action: () -> Void

    init(_ text: String = "仍有问题？反馈给我们", color: Color = .secondary, action: @escaping () -> Void) {
        self.text = text
        self.color = color
        self.action = action
    }

    var body: some View {
        Button(action: action) { Text(text).font(.footnote).frame(minHeight: 44).contentShape(Rectangle()) }
            .buttonStyle(.plain)
            .foregroundStyle(color)
    }
}

extension View {
    /// Open feedback with optional connection diagnostics.
    func connectFeedback(_ shown: Binding<Bool>) -> some View {
        modifier(ConnectFeedback(shown: shown))
    }
}

private struct ConnectFeedback: ViewModifier {
    @EnvironmentObject private var model: AppModel
    @Binding var shown: Bool

    func body(content: Content) -> some View {
        content.sheet(isPresented: $shown) {
            NavigationStack {
                FeedbackView(report: model.connectReport)
                    .toolbar { ToolbarItem(placement: .cancellationAction) { Button("取消") { shown = false } } }
            }
        }
    }
}

struct FeedbackView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var category = 0
    @State private var message = ""
    @State private var contact = ""
    @State private var attachments: [FeedbackAttachment] = []
    @State private var pickingFiles = false
    @State private var photos: [PhotosPickerItem] = []
    @State private var reading = false
    @State private var sending = false
    @State private var sent = false
    @State private var errorText: String?
    /// How the connection went, when it is about one ("" otherwise), and whether it goes along.
    @State private var report = ""
    @State private var withReport = false
    @State private var draft: FeedbackDraft?
    @State private var ownsDraft = false
    private let aboutConnection: Bool

    init(report: String? = nil) {
        _report = State(initialValue: report ?? "")
        aboutConnection = report != nil
    }

    /// What is sent: the person's words, then how the connection went.
    nonisolated static func text(_ message: String, report: String) -> String {
        report.isEmpty ? message : message + "\n\n—— 诊断日志 ——\n" + report
    }

    /// Whoever comes from a connection that failed isn't held up for an address: the report says what happened.
    private var contactOptional: Bool { model.signedIn || aboutConnection || !report.isEmpty }

    /// Whether the contact will do: signed out, an answer has nowhere to go but an email address.
    nonisolated static func contactOK(_ contact: String, signedIn: Bool) -> Bool {
        signedIn || contact.trimmingCharacters(in: .whitespacesAndNewlines)
            .range(of: #"^[^\s@]+@[^\s@]+\.[^\s@]+$"#, options: .regularExpression) != nil
    }

    private let categories = ["问题反馈", "功能建议", "其他"]
    private let categoryKeys = ["bug", "feature", "other"]

    var body: some View {
        Form {
            Section {
                if let saved = draft, message.isEmpty, contact.isEmpty, !sending {
                    Button(say("恢复草稿", "Restore draft")) {
                        category = min(max(saved.category, 0), 2)
                        message = saved.message
                        contact = saved.contact
                        report = saved.report
                        withReport = false
                        ownsDraft = true
                        draft = nil
                    }
                }
                Picker("类型", selection: $category) {
                    ForEach(0..<categories.count, id: \.self) { i in
                        Text(categories[i]).tag(i)
                    }
                }
                ZStack(alignment: .topLeading) {
                    if message.isEmpty {
                        Text("请描述你的反馈…")
                            .foregroundStyle(Color(.placeholderText))
                            .padding(.top, 8)
                            .padding(.leading, 4)
                    }
                    TextEditor(text: $message)
                        .frame(minHeight: 120)
                        .scrollContentBackground(.hidden)
                }
            } header: {
                Text("反馈内容")
            }

            attachmentSection

            Section {
                TextField(contactOptional ? "邮箱或其他联系方式" : "我们会回复到这个邮箱", text: $contact)
                    .keyboardType(.emailAddress)
                    .textContentType(.emailAddress)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
            } header: {
                Text(contactOptional ? "联系方式（选填）" : "邮箱（必填）")
            } footer: {
                Text("会附带版本、平台和设备 ID（登录后还有账号 ID）")
            }

            Section {
                Toggle(say("提交诊断日志", "Include diagnostic logs"), isOn: $withReport)
                    .disabled(sending)
            }

            Section {
                Button {
                    submit()
                } label: {
                    HStack {
                        Spacer()
                        if sending {
                            ProgressView()
                                .controlSize(.small)
                        } else {
                            Text("提交反馈")
                        }
                        Spacer()
                    }
                }
                .disabled(message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || sending || reading)
            }

            if let url = URL(string: "https://github.com/SuInk/snowremote/issues/new") {
                Link(say("在 GitHub 提交公开 Issue", "Open a public issue on GitHub"), destination: url)
            }
        }
        .disabled(sending || reading)
        .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.data], allowsMultipleSelection: true) { result in
            switch result {
            case .success(let urls): addFiles(urls, [])
            case .failure(let error): errorText = error.localizedDescription
            }
        }
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            addFiles([], items)
        }
        .navigationTitle("反馈")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            if !aboutConnection && !ownsDraft { draft = FeedbackDraft.load() }
        }
        .sheet(isPresented: $sent, onDismiss: { if aboutConnection { dismiss() } }) { NoticeSheet(title: "感谢你的反馈！回复可在本机消息中心查看。") }
        // A panel, not a line in the form: the keyboard would cover it.
        .noticeSheet("提交失败", text: $errorText)
    }

    private var attachmentSection: some View {
        Section {
            ForEach(attachments) { file in
                HStack {
                    Text(file.name).lineLimit(2).truncationMode(.middle)
                    Spacer()
                    Text("\((file.data.count + 1023) / 1024) KB").font(.caption).foregroundStyle(.secondary)
                    Button(say("移除", "Remove")) { attachments.removeAll { $0.id == file.id } }
                        .buttonStyle(.borderless)
                }
            }
            if reading {
                ProgressView()
            } else if attachments.count < 5 {
                PhotosPicker(selection: $photos, maxSelectionCount: 5 - attachments.count, matching: .images) {
                    Label(say("添加图片", "Add images"), systemImage: "photo")
                }
                Button { pickingFiles = true } label: {
                    Label(say("添加文件", "Add files"), systemImage: "paperclip")
                }
            }
        } footer: {
            Text(say("最多 5 个附件，共 10 MB，请先隐去敏感信息。草稿不保存附件。",
                     "Up to 5 files, 10 MB total. Remove sensitive information first. Drafts exclude files."))
        }
    }

    private func addFiles(_ urls: [URL], _ items: [PhotosPickerItem]) {
        guard !reading, !sending else { return }
        guard attachments.count + urls.count + items.count <= 5 else {
            errorText = say("最多 5 个附件", "Choose up to 5 files.")
            return
        }
        reading = true
        Task {
            defer { reading = false }
            do {
                let used = attachments.reduce(0) { $0 + $1.data.count }
                let files = try await Task.detached {
                    var remaining = 10 * 1024 * 1024 - used
                    var files: [FeedbackAttachment] = []
                    func append(_ url: URL) throws {
                        let file = try FeedbackAttachment.read(url, remaining: remaining)
                        remaining -= file.data.count
                        files.append(file)
                    }
                    for url in urls { try append(url) }
                    for item in items {
                        guard let file = try await item.loadTransferable(type: PickedFile.self) else {
                            throw CocoaError(.fileReadUnknown)
                        }
                        defer { try? FileManager.default.removeItem(at: file.url.deletingLastPathComponent()) }
                        try append(file.url)
                    }
                    return files
                }.value
                attachments += files
            } catch CocoaError.fileReadTooLarge {
                errorText = say("附件合计不能超过 10 MB", "Files must total 10 MB or less.")
            } catch {
                errorText = say("无法读取附件，请选择非空文件", "Couldn’t read the attachment. Choose a non-empty file.")
            }
        }
    }

    private func submit() {
        let trimmed = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        guard Self.contactOK(contact, signedIn: contactOptional) else {
            errorText = "请输入有效的邮箱地址，以便接收回复"
            return
        }
        sending = true
        errorText = nil

        guard let inbox = AnnouncementsModel.token(model, create: true) else {
            sending = false
            errorText = "无法保存回复凭证，请稍后重试"
            return
        }
        let trail = withReport ? (report.isEmpty ? model.connectReport : report) : ""
        let logs = withReport ? "iOS \(UIDevice.current.systemVersion)\n" + trail : ""
        let submitted = FeedbackDraft(category: category, message: trimmed, contact: contact, report: trail)
        var body: [String: Any] = [
            "inbox_token": inbox,
            "category": categoryKeys[category],
            "message": Self.text(trimmed, report: logs),
            "contact": contact.trimmingCharacters(in: .whitespacesAndNewlines),
            "platform": "ios",
            "version": MeView.version,
            "device_id": model.deviceID,
            "account_id": model.signedIn ? (model.account?.accountID ?? "") : "",
        ]
        if !attachments.isEmpty {
            body["attachments"] = attachments.map { ["name": $0.name, "data": $0.data.base64EncodedString()] }
        }
        let path = attachments.isEmpty ? "/v1/feedback" : "/v1/feedback/attachments"
        guard let url = URL(string: AppModel.accountService + path),
              let json = try? JSONSerialization.data(withJSONObject: body, options: .withoutEscapingSlashes) else {
            sending = false
            errorText = "请求失败"
            return
        }
        var req = URLRequest(url: url, timeoutInterval: 20)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = json

        Task {
            do {
                let (data, resp) = try await URLSession.shared.data(for: req)
                await MainActor.run {
                    sending = false
                    if let http = resp as? HTTPURLResponse, http.statusCode == 200 {
                        attachments = []
                        sent = true
                        message = ""
                        contact = ""
                        category = 0
                        report = ""
                        withReport = false
                        if ownsDraft { FeedbackDraft.save(nil) }
                        ownsDraft = false
                    } else {
                        struct Refusal: Decodable { var error: String }
                        errorText = (try? JSONDecoder().decode(Refusal.self, from: data))?.error ?? "提交失败，请稍后再试"
                    }
                }
            } catch {
                await MainActor.run {
                    sending = false
                    FeedbackDraft.save(submitted)
                    draft = nil
                    ownsDraft = true
                    errorText = "当前无网络连接。反馈已保存为本机草稿，网络恢复后可在「设置 › 反馈」中点击「恢复草稿」重新提交。"
                    if !attachments.isEmpty { errorText? += say("恢复草稿后请重新选择附件。", " Reattach files after restoring the draft.") }
                }
            }
        }
    }
}

#if DEBUG
extension FeedbackView {
    // Test the file picker boundary without exposing attachment storage to other views.
    nonisolated static func readAttachment(_ url: URL, remaining: Int) throws -> (name: String, data: Data) {
        let file = try FeedbackAttachment.read(url, remaining: remaining)
        return (file.name, file.data)
    }
}
#endif
