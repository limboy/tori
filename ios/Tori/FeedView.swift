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
    /// What the posts on screen were loaded for.
    @State private var shown: Query?
    @State private var search = ""
    @State private var searchPresented = false
    @State private var confirmEmpty = false
    @State private var purging: Post?
    @State private var selecting = false
    @State private var selectedIDs: Set<String> = []
    @State private var pickingDate = false
    @State private var days: [Date: Int] = [:]
    @State private var commenting: Commenting?
    /// Whether something is written in the comment box.
    @State private var hasDraft = false
    @FocusState private var commentFocused: Bool

    /// What the comment box over the feed is open for.
    private struct Commenting {
        let threadID: String
        /// Nil once the post is deleted.
        var target: Post?
    }

    private var library: Library? {
        if case .library(let lib) = source { return lib }
        return nil
    }

    private var activeTag: Tag? {
        if case .tag(let id) = source { return model.tagsByID[id] }
        return nil
    }

    private var isTrash: Bool { library == .trash }

    /// What the list shows; it loads again when any of it changes.
    private struct Query: Hashable {
        let revision: Int
        let search: String
        let range: DateRange?

        /// Whether only the library changed since.
        func sameList(as other: Query?) -> Bool { search == other?.search && range == other?.range }
    }

    /// When the heatmap counts again: only while it is open.
    private struct Activity: Hashable {
        let revision: Int
        let picking: Bool
    }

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
        .environment(\.searchTerms, Store.searchTerms(search))
        .environment(\.editMode, .constant(selecting ? .active : .inactive))
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .background(Color.paper)
        .scrollEdgeEffectStyle(.hard, for: .top)
        .overlay {
            // While typing, a touch outside the box only puts the keyboard
            // away, without also opening what was under the finger.
            if commentFocused {
                Color.clear
                    .contentShape(Rectangle())
                    .onTapGesture(perform: putAway)
                    .simultaneousGesture(DragGesture(minimumDistance: 10).onChanged { _ in putAway() })
                    .accessibilityHidden(true)
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let commenting {
                ReplyBar(threadID: commenting.threadID, target: commenting.target, focused: $commentFocused,
                         showsContext: true, dismissLabel: "Close", onDismiss: closeComment, dismissCloses: true) { _ in
                    navigator.say(commenting.target?.isReply == true ? "Reply Added" : "Comment Added")
                    closeComment()
                } onContent: { hasDraft = $0 }
                .id(commenting.threadID)
                .onAppear { commentFocused = true }
            }
        }
        .toolbarVisibility(commenting == nil ? .automatic : .hidden, for: .bottomBar)
        .overlay {
            if loaded && posts.isEmpty {
                if search.isEmpty {
                    if let range = navigator.range {
                        ContentUnavailableView {
                            Label("Nothing Written", systemImage: "calendar")
                        } description: {
                            Text("\(range.label()) has no posts here. Pick another date, or clear it.")
                        } actions: {
                            Button("Clear Date") { navigator.range = nil }
                        }
                    } else if let activeTag {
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
        .background {
            // Only for ⌘F: search has its own button.
            Button("Search") { searchPresented = true }
                .keyboardShortcut("f")
                .opacity(0)
                .accessibilityHidden(true)
        }
        // In a task of its own: SwiftUI cancels this one when the list
        // reloads with what the sync brought in.
        .refreshable { await Task { await model.sync.refresh() }.value }
        .task(id: Query(revision: model.revision, search: search, range: navigator.range)) { load() }
        .task(id: Activity(revision: model.revision, picking: pickingDate)) {
            if pickingDate { days = (try? model.store.days(source)) ?? days }
        }
        .onDisappear(perform: endSelection)
        .sheet(isPresented: $pickingDate) {
            @Bindable var navigator = navigator
            DateFilterView(days: days, range: $navigator.range)
                .presentationDetents([.height(440)])
                .presentationBackground(Color.paper)
        }
        .toolbar { toolbar }
        .confirmationDialog("Empty the Trash?", isPresented: $confirmEmpty, titleVisibility: .visible) {
            Button("Empty Trash", role: .destructive) { model.perform { try model.store.emptyTrash() } }
        } message: {
            Text("All posts in the Trash and their attachments are deleted for good. You can’t undo this.")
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
            // Cancel takes its usual place at the bottom left.
            DefaultToolbarItem(kind: .search, placement: .topBarTrailing)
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
                    let ids = selectedIDs
                    model.perform {
                        try model.store.delete(ids)
                        endSelection()
                        navigator.say("Moved to Trash") { model.perform { try model.store.restore(ids) } }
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
                    .disabled(model.counts.trash == 0)
            }
            searchAndDate
        } else {
            if let activeTag {
                ToolbarItem(placement: .primaryAction) {
                    Button("Edit Tag", systemImage: "pencil") {
                        navigator.tagEditor = TagEditorRequest(tag: activeTag)
                    }
                }
            }
            searchAndDate
            if library != .articles {
                ToolbarItemGroup(placement: .bottomBar) {
                    Spacer()
                    Button {
                        navigator.compose(.new(tagID: activeTag?.id))
                    } label: {
                        Label("New Post", systemImage: "square.and.pencil")
                    }
                    .keyboardShortcut("n")
                }
            }
        }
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

    /// Search at the bottom left and the date filter at the top right; the
    /// date picked shows in the bottom bar, and tapping that clears it.
    @ToolbarContentBuilder
    private var searchAndDate: some ToolbarContent {
        // Before New Post, or the bar puts it on the right.
        DefaultToolbarItem(kind: .search, placement: .bottomBar)
        ToolbarItem(placement: .topBarTrailing) {
            Button { pickingDate = true } label: {
                Label("Filter by Date", systemImage: "calendar")
            }
            .tint(navigator.range == nil ? nil : Color("AccentColor"))
        }
        ToolbarItem(placement: .status) {
            if let range = navigator.range, model.sync.notice == nil {
                Button { navigator.range = nil } label: {
                    HStack(spacing: 5) {
                        Text(range.label())
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .font(.subheadline)
                    .lineLimit(1)
                    .fixedSize()
                }
                .accessibilityLabel("Clear Date, \(range.label())")
            } else {
                SyncStatus()
            }
        }
        .sharedBackgroundVisibility(.hidden)
    }

    @ViewBuilder
    private func row(_ post: Post) -> some View {
        let store = model.store
        let actions = PostActions(post: post, onReply: { comment(on: post) }, onSelect: {
            closeComment()
            selectedIDs = [post.id]
            selecting = true
        })
        PostRow(post: post, navigates: !isTrash && !selecting, actions: isTrash ? nil : actions)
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
                    actions
                }
            }
    }

    /// Opens the comment box over the feed, so commenting doesn't leave it.
    private func comment(on post: Post) {
        let threadID = (try? model.store.thread(post.id))?.first?.id ?? post.id
        withAnimation(.snappy) { commenting = Commenting(threadID: threadID, target: post) }
        commentFocused = true
    }

    private func closeComment() {
        commentFocused = false
        hasDraft = false
        withAnimation(.snappy) { commenting = nil }
    }

    /// The box goes with the keyboard, unless something is written in it.
    private func putAway() {
        guard commentFocused else { return }
        commentFocused = false
        Task {
            // Text still being composed, such as pinyin, is committed as
            // the keyboard leaves.
            try? await Task.sleep(for: .milliseconds(150))
            if !commentFocused && !hasDraft { closeComment() }
        }
    }

    private func endSelection() {
        selecting = false
        selectedIDs.removeAll()
    }

    private func load() {
        do {
            let page = try model.store.list(source, search: search, range: navigator.range, limit: max(50, posts.count))
            // Posts that come and go move the others; another list just shows.
            let query = Query(revision: model.revision, search: search, range: navigator.range)
            withAnimation(query.sameList(as: shown) ? .snappy : nil) {
                posts = page.posts
                hasMore = page.hasMore
            }
            shown = query
            if let target = commenting?.target {
                let latest = try model.store.post(target.id)
                commenting?.target = latest?.deleted == false ? latest : nil
            }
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
              let page = try? model.store.list(source, search: search, range: navigator.range, before: last) else { return }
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
            Label(post.isReply ? "Reply" : "Comment", systemImage: post.isReply ? "arrowshape.turn.up.left" : "bubble.right")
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
                navigator.say("Text Copied")
            } label: {
                Label("Copy Text", systemImage: "doc.on.doc")
            }
            if onSelect == nil {
                ShareLink(item: post.isArticle ? post.title + "\n\n" + post.body : post.body)
            }
        }
        Button {
            UIPasteboard.general.string = "tori://post/" + post.id
            navigator.say("Link Copied")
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
            model.perform {
                try store.delete(post.id)
                navigator.say("Moved to Trash") { model.perform { try store.restore(post.id) } }
                onDelete()
            }
        } label: {
            Label("Delete", systemImage: "trash")
        }
    }
}
