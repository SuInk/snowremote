import SwiftUI

/// Search, the same on every page that has it: a magnifier at the top right; tapped, the title gives
/// way to a field and 取消.
private struct PageSearch: ViewModifier {
    @Binding var query: String
    @Binding var searching: Bool
    let prompt: String
    @FocusState private var focused: Bool

    func body(content: Content) -> some View {
        content
            .toolbar(searching ? .hidden : .automatic, for: .navigationBar)
            .safeAreaInset(edge: .top, spacing: 0) { if searching { field } }
    }

    private var field: some View {
        HStack(spacing: 12) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass").foregroundStyle(Color.secondary)
                TextField(prompt, text: $query)
                    .focused($focused)
                    .submitLabel(.search)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                if !query.isEmpty {
                    Button { query = "" } label: { Image(systemName: "xmark.circle.fill") }
                        .foregroundStyle(Color.secondary)
                        .accessibilityLabel("清除")
                }
            }
            .padding(.horizontal, 12)
            .frame(height: 40)
            .background(Color(uiColor: .tertiarySystemFill), in: RoundedRectangle(cornerRadius: 11))
            Button("取消") {
                query = ""
                withAnimation(.snappy(duration: 0.2)) { searching = false }
            }
        }
        .padding(.horizontal, 16).padding(.vertical, 8)
        .background(Color(uiColor: .systemGroupedBackground))
        .onAppear { focused = true }
    }
}

extension View {
    func pageSearch(_ query: Binding<String>, _ searching: Binding<Bool>, prompt: String) -> some View {
        modifier(PageSearch(query: query, searching: searching, prompt: prompt))
    }
}

struct SearchButton: View {
    let label: String
    @Binding var searching: Bool

    var body: some View {
        Button { withAnimation(.snappy(duration: 0.2)) { searching = true } } label: { Image(systemName: "magnifyingglass") }
            .accessibilityLabel(label)
    }
}

struct SortButton: View {
    @Binding var sorting: Bool

    var body: some View {
        Button { withAnimation { sorting = true } } label: { Image(systemName: "checklist") }
            .accessibilityLabel("排序")
    }
}

/// 排序 on 窗口 and 终端: how to order, then the same things to drag when it's 手动.
struct SortPage: View {
    struct Group: Identifiable {
        struct Item: Identifiable {
            let id: String
            let name: String
            let icon: AnyView
        }
        let id: String // its place in ManualOrder
        let header: AnyView
        let items: [Item]
    }

    @Binding var sort: ListSort
    @Binding var orderRaw: String
    let groups: [Group]

    var body: some View {
        List {
            Section {
                Picker("排序方式", selection: $sort) {
                    ForEach(ListSort.allCases, id: \.self) { Text($0.label).tag($0) }
                }
                .pickerStyle(.segmented)
                .listRowInsets(EdgeInsets())
                .listRowBackground(Color.clear)
            }
            ForEach(groups) { g in
                Section {
                    ForEach(g.items) { item in
                        HStack(spacing: 12) {
                            item.icon.frame(width: 34, height: 34)
                            Text(item.name).lineLimit(1)
                        }
                    }
                    .onMove(perform: sort == .manual ? { from, to in
                        var ids = g.items.map(\.id)
                        ids.move(fromOffsets: from, toOffset: to)
                        ManualOrder.keep(&orderRaw, list: g.id, shown: ids)
                    } : nil)
                } header: {
                    g.header
                } footer: {
                    if sort == .manual, g.id == groups.last?.id { Text("按住右边的横线，上下拖动换位置。") }
                }
            }
        }
        .listStyle(.insetGrouped)
        .environment(\.editMode, .constant(.active))
    }
}

/// The bar of a page opened over another for one computer (会话, 电脑文件, 端口转发): back, and whose it is.
struct ComputerPageBar: ToolbarContent {
    let title: String
    let computer: String
    let back: () -> Void

    var body: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            Button(action: back) { Image(systemName: "chevron.left") }.accessibilityLabel("返回")
        }
        ToolbarItem(placement: .principal) {
            VStack(spacing: 0) {
                Text(title).font(.headline)
                if !computer.isEmpty { Text(computer).font(.caption).foregroundStyle(Color.secondary).lineLimit(1) }
            }
        }
    }
}

/// The part of a name a search found, marked.
func found(_ q: String, in s: String) -> AttributedString {
    var out = AttributedString(s)
    if !q.isEmpty, let r = out.range(of: q, options: .caseInsensitive) {
        out[r].foregroundColor = .accentColor
        out[r].inlinePresentationIntent = .stronglyEmphasized
    }
    return out
}
