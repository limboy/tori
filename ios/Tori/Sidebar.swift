import SwiftUI
import ToriKit

struct Sidebar: View {
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @Binding var selection: FeedSource?
    @Binding var showSettings: Bool
    @AppStorage("collapsedTagIDs") private var collapsedRaw = ""
    @State private var deletingTag: Tag?

    private struct VisibleTag: Identifiable {
        let node: TagNode
        let parent: String
        let siblingIDs: [String]
        let siblingIndex: Int
        var id: String { node.id }
    }

    private var collapsed: Set<String> {
        Set(collapsedRaw.split(separator: "\n").map(String.init))
    }

    private func setCollapsed(_ next: Set<String>) {
        collapsedRaw = next.sorted().joined(separator: "\n")
    }

    private func toggleCollapsed(_ id: String) {
        var next = collapsed
        if next.contains(id) {
            next.remove(id)
        } else {
            next.insert(id)
        }
        setCollapsed(next)
    }

    private var visibleTags: [VisibleTag] {
        var out: [VisibleTag] = []
        let hidden = collapsed
        func walk(_ nodes: [TagNode], parent: String) {
            let ids = nodes.map(\.id)
            for (index, node) in nodes.enumerated() {
                out.append(VisibleTag(node: node, parent: parent, siblingIDs: ids, siblingIndex: index))
                if !node.children.isEmpty && !hidden.contains(node.id) {
                    walk(node.children, parent: node.id)
                }
            }
        }
        walk(model.tagTree, parent: "")
        return out
    }

    var body: some View {
        List(selection: $selection) {
            Section {
                ForEach(Library.allCases.filter { $0 != .trash }) { library in
                    row(library)
                }
            }
            Section {
                if model.tags.isEmpty {
                    Button {
                        navigator.tagEditor = TagEditorRequest()
                    } label: {
                        Label("Create your first tag", systemImage: "plus")
                            .foregroundStyle(.secondary)
                    }
                } else {
                    ForEach(visibleTags) { item in
                        tagRow(item)
                    }
                }
            } header: {
                HStack {
                    Text("Tags")
                    Spacer()
                    Button {
                        navigator.tagEditor = TagEditorRequest()
                    } label: {
                        Image(systemName: "plus")
                            .font(.subheadline.weight(.semibold))
                            // Easier to hit, without making the header taller.
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                            .padding(-12)
                    }
                    .accessibilityLabel("New Tag")
                }
            }
            Section {
                row(.trash)
            }
        }
        .navigationTitle("Tori")
        .onChange(of: selection) { _, new in
            revealIfHidden(new)
        }
        .onChange(of: model.tags) {
            revealIfHidden(selection)
        }
        .confirmationDialog(
            deletingTag.map { Tags.deleteLabel(tag: $0, nested: model.nestedCount(of: $0)) + "?" } ?? "",
            isPresented: Binding(get: { deletingTag != nil }, set: { if !$0 { deletingTag = nil } }),
            titleVisibility: .visible,
            presenting: deletingTag
        ) { tag in
            let nested = model.nestedCount(of: tag)
            Button(Tags.deleteLabel(tag: tag, nested: nested), role: .destructive) {
                model.perform {
                    try model.store.deleteTag(tag.id)
                }
            }
        } message: { tag in
            let nested = model.nestedCount(of: tag)
            Text(nested > 0
                 ? "This removes “\(tag.name)” and its nested tags. Posts are kept."
                 : "Posts carrying “\(tag.name)” are kept.")
        }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    showSettings = true
                } label: {
                    Label("Settings", systemImage: "gearshape")
                }
                .keyboardShortcut(",")
            }
            ToolbarItem(placement: .status) { SyncStatus() }
                .sharedBackgroundVisibility(.hidden)
        }
    }

    private func row(_ library: Library) -> some View {
        NavigationLink(value: FeedSource.library(library)) {
            HStack {
                Label {
                    Text(library.title)
                } icon: {
                    Image(systemName: library.symbol)
                        .foregroundStyle(.tint)
                }
                Spacer()
                if model.counts[library] > 0 {
                    Text(model.counts[library], format: .number)
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
            }
        }
    }

    private func tagRow(_ item: VisibleTag) -> some View {
        let tag = item.node.tag
        let hasChildren = !item.node.children.isEmpty
        let isExpanded = hasChildren && !collapsed.contains(tag.id)
        let depth = tag.name.split(separator: "/", omittingEmptySubsequences: false).count
        return NavigationLink(value: FeedSource.tag(tag.id)) {
            HStack(spacing: 8) {
                if hasChildren {
                    Button {
                        withAnimation(.snappy(duration: 0.2)) {
                            toggleCollapsed(tag.id)
                        }
                    } label: {
                        Image(systemName: "chevron.right")
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(.secondary)
                            .rotationEffect(.degrees(isExpanded ? 90 : 0))
                            .frame(width: 18, height: 24)
                            .padding(10)
                            .contentShape(Rectangle())
                            .padding(-10)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(isExpanded ? "Collapse \(tag.name)" : "Expand \(tag.name)")
                } else if model.tagTree.contains(where: { !$0.children.isEmpty }) {
                    Spacer().frame(width: 18)
                }
                TagTile(tag: tag, size: 24)
                Text(item.node.depth > 0 ? Tags.leafName(tag.name) : tag.name)
                    .lineLimit(1)
                    .truncationMode(.tail)
                Spacer()
                if tag.count > 0 {
                    Text(tag.count, format: .number)
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
            }
            .padding(.leading, CGFloat(item.node.depth) * 18)
        }
        .swipeActions(edge: .trailing) {
            Button(role: .destructive) {
                deletingTag = tag
            } label: {
                Label("Delete", systemImage: "trash")
            }
            Button {
                navigator.tagEditor = TagEditorRequest(tag: tag)
            } label: {
                Label("Edit", systemImage: "pencil")
            }
            .tint(.blue)
        }
        .contextMenu {
            Button {
                navigator.tagEditor = TagEditorRequest(tag: tag)
            } label: {
                Label("Edit Tag…", systemImage: "pencil")
            }
            Button {
                navigator.tagEditor = TagEditorRequest(parent: tag)
            } label: {
                Label("New Nested Tag…", systemImage: "folder.badge.plus")
            }
            .disabled(depth >= TagLimits.maxDepth)
            Divider()
            Button {
                move(item, by: -1)
            } label: {
                Label("Move Up", systemImage: "arrow.up")
            }
            .disabled(item.siblingIndex <= 0)
            Button {
                move(item, by: 1)
            } label: {
                Label("Move Down", systemImage: "arrow.down")
            }
            .disabled(item.siblingIndex >= item.siblingIDs.count - 1)
            Divider()
            Button(role: .destructive) {
                deletingTag = tag
            } label: {
                Label("Delete Tag…", systemImage: "trash")
            }
        }
    }

    private func move(_ item: VisibleTag, by offset: Int) {
        var ids = item.siblingIDs
        let target = item.siblingIndex + offset
        guard ids.indices.contains(target) else { return }
        ids.swapAt(item.siblingIndex, target)
        let ordered = Tags.treeOrder(model.tagTree, parent: item.parent, siblings: ids)
        model.perform {
            try model.store.reorderTags(ordered)
        }
    }

    private func revealIfHidden(_ source: FeedSource?) {
        guard case .tag(let id) = source, let target = model.tagsByID[id] else { return }
        var next = collapsed
        let hiders = model.tags.filter { next.contains($0.id) && Tags.isNested(target.name, under: $0.name) }
        guard !hiders.isEmpty else { return }
        for hider in hiders { next.remove(hider.id) }
        setCollapsed(next)
    }
}

/// A moment's notice when sync stops working. Settings has the rest.
struct SyncStatus: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        ZStack {
            switch model.sync.notice {
            case .paused:
                Label("Sync Paused", systemImage: "exclamationmark.icloud")
                    .labelStyle(.titleAndIcon)
                    .transition(.opacity)
            case nil:
                EmptyView()
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .lineLimit(1)
        .fixedSize()
        .animation(.easeInOut(duration: 0.3), value: model.sync.notice)
    }
}
