import SwiftUI

struct FeedbackView: View {
    @EnvironmentObject private var model: AppModel
    @State private var category = 0
    @State private var message = ""
    @State private var contact = ""
    @State private var sending = false
    @State private var sent = false
    @State private var errorText: String?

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

            Section {
                TextField(model.signedIn ? "邮箱或其他联系方式" : "我们会回复到这个邮箱", text: $contact)
                    .keyboardType(.emailAddress)
                    .textContentType(.emailAddress)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
            } header: {
                Text(model.signedIn ? "联系方式（选填）" : "邮箱（必填）")
            } footer: {
                Text("方便我们回复你。反馈会附带版本、平台和设备 ID（登录后还有账号 ID），帮助我们定位问题。")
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
                .disabled(message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || sending)
            }
        }
        .navigationTitle("反馈")
        .navigationBarTitleDisplayMode(.inline)
        .alert("感谢你的反馈！", isPresented: $sent) {
            Button("好的") {}
        }
        // An alert, not a line in the form: the keyboard would cover it.
        .alert("没有提交成功", isPresented: Binding(get: { errorText != nil }, set: { if !$0 { errorText = nil } })) {
            Button("好的") {}
        } message: {
            Text(errorText ?? "")
        }
    }

    private func submit() {
        let trimmed = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        guard Self.contactOK(contact, signedIn: model.signedIn) else {
            errorText = "请填写正确的邮箱，方便我们回复你"
            return
        }
        sending = true
        errorText = nil

        let body: [String: String] = [
            "category": categoryKeys[category],
            "message": trimmed,
            "contact": contact.trimmingCharacters(in: .whitespacesAndNewlines),
            "platform": "ios",
            "version": MeView.version,
            "device_id": model.deviceID,
            "account_id": model.signedIn ? (model.account?.accountID ?? "") : "",
        ]
        guard let url = URL(string: AppModel.accountService + "/v1/feedback"),
              let json = try? JSONSerialization.data(withJSONObject: body) else {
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
                        sent = true
                        message = ""
                        contact = ""
                        category = 0
                    } else {
                        struct Refusal: Decodable { var error: String }
                        errorText = (try? JSONDecoder().decode(Refusal.self, from: data))?.error ?? "提交失败，请稍后再试"
                    }
                }
            } catch {
                await MainActor.run {
                    sending = false
                    errorText = "网络错误，请检查连接"
                }
            }
        }
    }
}
