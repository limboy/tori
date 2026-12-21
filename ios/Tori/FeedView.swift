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
        List {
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
                    .listRowSeparator(.hidden)
                    .onAppear(perform: loadMore)
            }
        }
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
        if isTrash {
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
            ToolbarItemGroup(placement: .bottomBar) {
                Spacer()
                Menu {
                    Button {
                        navigator.compose(.new(article: true, tagID: activeTag?.id))
                    } label: {
                        Label("New Article", systemImage: "doc.richtext")
                    }
                } label: {
                    Label("New Post", systemImage: "square.and.pencil")
                } primaryAction: {
                    navigator.compose(.new(article: library == .articles, tagID: activeTag?.id))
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
        PostRow(post: post, style: isTrash ? .trash : .feed)
            .swipeActions(edge: .leading) {
                if isTrash {
                    Button {
                        model.perform { try store.restore(post.id) }
                    } label: {
                        Label("Restore", systemImage: "arrow.uturn.backward")
                    }
                    .tint(.blue)
                } else {
                    Button {
                        model.perform { try store.setFavorite(post.id, !post.favorite) }
                    } label: {
                        Label(post.favorite ? "Unfavorite" : "Favorite", systemImage: post.favorite ? "heart.slash" : "heart.fill")
                    }
                    .tint(Color.favorite)
                    if !post.isReply {
                        Button {
                            model.perform { try store.setPinned(post.id, !post.pinned) }
                        } label: {
                            Label(post.pinned ? "Unpin" : "Pin", systemImage: post.pinned ? "pin.slash.fill" : "pin.fill")
                        }
                        .tint(Color.pin)
                    }
                }
            }
            .swipeActions(edge: .trailing) {
                if isTrash {
                    Button(role: .destructive) {
                        purging = post
                    } label: {
                        Label("Delete Forever", systemImage: "trash")
                    }
                } else {
                    Button(role: .destructive) {
                        model.perform { try store.delete(post.id) }
                    } label: {
                        Label("Delete", systemImage: "trash")
                    }
                    if !post.deleted {
                        Button {
                            navigator.open(post.id, replying: true)
                        } label: {
                            Label(post.isReply ? "Reply" : "Comment", systemImage: "arrowshape.turn.up.left")
                        }
                        .tint(.accentColor)
                    }
                }
            }
            .contextMenu {
                if isTrash {
                    Button { model.perform { try store.restore(post.id) } } label: {
                        Label("Restore", systemImage: "arrow.uturn.backward")
                    }
                    Button(role: .destructive) { purging = post } label: {
                        Label("Delete Forever", systemImage: "trash")
                    }
                } else {
                    PostActions(post: post) { navigator.open(post.id, replying: true) }
                }
            }
    }

    private func load() {
        do {
            let page = try model.store.list(source, search: search, limit: max(50, posts.count))
            posts = page.posts
            hasMore = page.hasMore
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
            ShareLink(item: post.isArticle ? post.title + "\n\n" + post.body : post.body)
        }
        Button {
            UIPasteboard.general.string = "tori://post/" + post.id
        } label: {
            Label("Copy Link", systemImage: "link")
        }
        Divider()
        Button(role: .destructive) {
            model.perform { try store.delete(post.id) }
            onDelete()
        } label: {
            Label("Delete", systemImage: "trash")
        }
    }
}
