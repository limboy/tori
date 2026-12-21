import SwiftUI
import ToriKit

/// A library's or tag's posts, newest first.
struct FeedView: View {
    let source: FeedSource
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var posts: [Post] = []
    @State private var hasMore = false
    @State private var loaded = false
    @State private var search = ""
    @State private var searchPresented = false
    @State private var confirmEmpty = false
    @State private var purging: Post?
    @State private var selecting = false
    @State private var selectedIDs: Set<String> = []

    private var library: Library? {
        if case .library(let lib) = source { return lib }
        return nil
    }

    private var activeTag: Tag? {
        if case .tag(let id) = source { return model.tagsByID[id] }
        return nil
    }

    private var isTrash: Bool { library == .trash }

    var body: some View {
        List(selection: selecting ? $selectedIDs : nil) {
            ForEach(posts) { post in
                row(post)
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.paper)
                    .listRowSeparator(.hidden)
                    .overlay(alignment: .top) {
                        if post.id != posts.first?.id { Divider() }
                    }
            }
            if hasMore {
                ProgressView()
                    .frame(maxWidth: .infinity)
                    .selectionDisabled()
                    .listRowSeparator(.hidden)
                    .onAppear(perform: loadMore)
            }
        }
        .environment(\.editMode, .constant(selecting ? .active : .inactive))
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .background(Color.paper)
        .overlay {
            if loaded && posts.isEmpty {
                if search.isEmpty {
                    if let activeTag {
                        ContentUnavailableView {
                            Label("No Posts Tagged “\(activeTag.name)”", systemImage: "tag")
                        } description: {
                            Text("Tap \(Image(systemName: "square.and.pencil")) to write a post with this tag.")
                        }
                    } else if let library {
                        ContentUnavailableView {
                            Label(library.empty.title, systemImage: library.symbol)
                        } description: {
                            Text(library.empty.message)
                        }
                    }
                } else {
                    ContentUnavailableView.search(text: search)
                }
            }
        }
        .navigationTitle(activeTag.map { Text($0.name) } ?? Text(library?.title ?? "Activities"))
        .searchable(text: $search, isPresented: $searchPresented)
        .searchToolbarBehavior(.minimize)
        .refreshable { await model.sync.refresh() }
        .task(id: "\(model.revision)|\(search)") { load() }
        .onDisappear(perform: endSelection)
        .toolbar { toolbar }
        .confirmationDialog("Empty the Trash?", isPresented: $confirmEmpty, titleVisibility: .visible) {
            Button("Empty Trash", role: .destructive) { model.perform { try model.store.emptyTrash() } }
        } message: {
            Text("The posts in the Trash and their attachments are deleted for good. You can’t undo this.")
        }
        .confirmationDialog("Delete This Post Forever?", isPresented: Binding(get: { purging != nil }, set: { if !$0 { purging = nil } }),
                            titleVisibility: .visible, presenting: purging) { post in
            Button("Delete Forever", role: .destructive) { model.perform { try model.store.deleteForever(post.id) } }
        } message: { _ in
            Text("You can’t undo this. Its attachments are deleted too.")
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        if selecting {
            ToolbarItem(placement: .status) {
                Text("\(selectedIDs.count) Selected")
                    .font(.subheadline)
                    .lineLimit(1)
                    .fixedSize()
            }
            .sharedBackgroundVisibility(.hidden)
            ToolbarItemGroup(placement: .bottomBar) {
                Button("Cancel", action: endSelection)
                Spacer()
                Button(role: .destructive) {
                    model.perform {
                        try model.store.delete(selectedIDs)
                        endSelection()
                    }
                } label: {
                    Label("Delete", systemImage: "trash")
                }
                .tint(.red)
                .disabled(selectedIDs.isEmpty)
            }
        } else if isTrash {
            ToolbarItem(placement: .primaryAction) {
                Button("Empty", role: .destructive) { confirmEmpty = true }
                    .disabled(posts.isEmpty)
            }
        } else {
            if let activeTag {
                ToolbarItem(placement: .primaryAction) {
                    Button("Edit") {
                        navigator.tagEditor = TagEditorRequest(tag: activeTag)
                    }
                }
            }
            ToolbarItem(placement: .status) { SyncStatus() }
                .sharedBackgroundVisibility(.hidden)
            if library != .articles {
                ToolbarItemGroup(placement: .bottomBar) {
                    Spacer()
                    Button {
                        navigator.compose(.new(tagID: activeTag?.id))
                    } label: {
                        Label("New Post", systemImage: "square.and.pencil")
                    }
                }
            }
        }
        DefaultToolbarItem(kind: .search, placement: .topBarTrailing)
        // Compact search already supplies its own Close button.
        if sizeClass == .regular && searchPresented {
            ToolbarItem(placement: .topBarTrailing) {
                Button(role: .close) {
                    search = ""
                    searchPresented = false
                }
            }
        }
    }

    @ViewBuilder
    private func row(_ post: Post) -> some View {
        let store = model.store
        PostRow(post: post, navigates: !isTrash && !selecting)
            // Let the list handle taps on links, tags and attachments too.
            .allowsHitTesting(!selecting)
            .contextMenu {
                if isTrash {
                    Button { model.perform { try store.restore(post.id) } } label: {
                        Label("Restore", systemImage: "arrow.uturn.backward")
                    }
                    Button(role: .destructive) { purging = post } label: {
                        Label("Delete Forever", systemImage: "trash")
                    }
                } else if !selecting {
                    PostActions(post: post, onReply: { navigator.open(post.id, replying: true) }, onSelect: {
                        selectedIDs = [post.id]
                        selecting = true
                    })
                }
            }
    }

    private func endSelection() {
        selecting = false
        selectedIDs.removeAll()
    }

    private func load() {
        do {
            let page = try model.store.list(source, search: search, limit: max(50, posts.count))
            posts = page.posts
            hasMore = page.hasMore
            if selecting {
                selectedIDs.formIntersection(posts.map(\.id))
                if posts.isEmpty { endSelection() }
            }
        } catch {
            model.failure = error.localizedDescription
        }
        loaded = true
    }

    private func loadMore() {
        guard let last = posts.last,
              let page = try? model.store.list(source, search: search, before: last) else { return }
        posts += page.posts
        hasMore = page.hasMore
    }
}

/// The actions on a post, for its context menu and its thread's menu.
struct PostActions: View {
    let post: Post
    let onReply: () -> Void
    var onSelect: (() -> Void)?
    var onDelete: () -> Void = {}
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator

    var body: some View {
        let store = model.store
        Button(action: onReply) {
            Label(post.isReply ? "Reply" : "Comment", systemImage: "arrowshape.turn.up.left")
        }
        Button { model.perform { try store.setFavorite(post.id, !post.favorite) } } label: {
            Label(post.favorite ? "Remove from Favorites" : "Add to Favorites", systemImage: post.favorite ? "heart.slash" : "heart")
        }
        if !post.isReply {
            Button { model.perform { try store.setPinned(post.id, !post.pinned) } } label: {
                Label(post.pinned ? "Unpin" : "Pin", systemImage: post.pinned ? "pin.slash.fill" : "pin.fill")
            }
        }
        if post.author.isEmpty {
            Button { navigator.compose(.edit(post)) } label: {
                Label("Edit", systemImage: "pencil")
            }
        }
        Divider()
        if !(post.isArticle ? post.title + "\n\n" + post.body : post.body).isEmpty {
            Button {
                UIPasteboard.general.string = post.isArticle ? post.title + "\n\n" + post.body : post.body
            } label: {
                Label("Copy Text", systemImage: "doc.on.doc")
            }
            if onSelect == nil {
                ShareLink(item: post.isArticle ? post.title + "\n\n" + post.body : post.body)
            }
        }
        Button {
            UIPasteboard.general.string = "tori://post/" + post.id
        } label: {
            Label("Copy Link", systemImage: "link")
        }
        Divider()
        if let onSelect {
            Button(action: onSelect) {
                Label("Select", systemImage: "checkmark.circle")
            }
        }
        Button(role: .destructive) {
            model.perform { try store.delete(post.id) }
            onDelete()
        } label: {
            Label("Delete", systemImage: "trash")
        }
    }
}
