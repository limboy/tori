import SwiftUI
import ToriKit

private extension Post {
    // Only the original post can leave a placeholder when deleted.
    var isVisibleInThread: Bool { !deleted || !isReply }
}

/// A post's conversation, as the Mac shows it: the post that started it,
/// then each comment with the replies under it in one flat group, oldest
/// first. All responses use the same composer at the bottom.
struct ThreadView: View {
    let id: String
    let startReplying: Bool
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var posts: [Post] = []
    @State private var targetID: String?
    @State private var sentID: String?
    @State private var scrolled = false
    /// How much of the screen the composer and keyboard cover, from the bottom.
    @State private var covered: CGFloat = 0
    /// The article's own title has scrolled away, so the bar shows it.
    @State private var titlePassed = false
    @FocusState private var replying: Bool

    fileprivate static let margin: CGFloat = 20

    private var root: Post? { posts.first }
    private var focus: Post? { posts.first { $0.id == id } }

    private func respond(to post: Post) {
        targetID = post.id
        replying = true
    }

    var body: some View {
        let groups = CommentGroup.make(posts)
        let visibleIDs = posts.compactMap { $0.isVisibleInThread ? $0.id : nil }
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let root, root.isVisibleInThread {
                        RootPost(post: root, onTitlePassed: { titlePassed = $0 }) { respond(to: root) }
                            .id(root.id)
                    }
                    ForEach(groups) { group in
                        // Lift the rule so the space above and below it reads evenly.
                        Divider().offset(y: -7)
                        VStack(alignment: .leading, spacing: -16) {
                            ForEach(Array(group.posts.enumerated()), id: \.element.id) { index, post in
                                CommentRow(post: post, showsReference: index == 0 && group.showsReference,
                                           joined: index < group.posts.count - 1, highlighted: post.id == targetID) {
                                    respond(to: post)
                                }
                                .id(post.id)
                            }
                        }
                    }
                }
                .frame(maxWidth: 716, alignment: .leading)
                .padding(.horizontal, Self.margin)
                .padding(.bottom)
                .frame(maxWidth: .infinity)
            }
            .contentShape(Rectangle())
            .onTapGesture { replying = false }
            .scrollDismissesKeyboard(.interactively)
            .onScrollGeometryChange(for: CGFloat.self) { geometry in
                geometry.containerSize.height > 0 ? geometry.contentInsets.bottom / geometry.containerSize.height : 0
            } action: { _, new in
                covered = min(max(new, 0), 0.9)
            }
            .onChange(of: visibleIDs) { _, new in
                if !scrolled, new.contains(id) {
                    scrolled = true
                    if startReplying { replying = true }
                    if id != root?.id { proxy.scrollTo(id, anchor: .top) }
                } else if let sentID, new.contains(sentID) {
                    self.sentID = nil
                    // Scrolling to the bottom would stop behind the composer.
                    withAnimation { proxy.scrollTo(sentID, anchor: UnitPoint(x: 0.5, y: 1 - covered)) }
                }
            }
        }
        .background(Color.paper)
        .scrollEdgeEffectStyle(.hard, for: .top)
        .navigationTitle(root?.isArticle == true ? "Article" : groups.isEmpty ? "Post" : "Thread")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            // In place of the bar's own title, which can't come and go.
            if let root, root.isArticle {
                ToolbarItem(placement: .principal) {
                    Text(root.title)
                        .font(.headline)
                        .lineLimit(1)
                        .opacity(titlePassed ? 1 : 0)
                        .animation(.easeInOut(duration: 0.2), value: titlePassed)
                        .accessibilityHidden(!titlePassed)
                }
            }
            if let focus, !focus.deleted {
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        PostActions(post: focus, onReply: { respond(to: focus) }, onDelete: { dismiss() })
                    } label: {
                        Label("More", systemImage: "ellipsis")
                    }
                }
            }
        }
        .sensoryFeedback(.success, trigger: sentID) { _, new in new != nil }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let root, let targetID {
                let target = posts.first { $0.id == targetID && !$0.deleted }
                ReplyBar(threadID: root.id, target: target, focused: $replying, showsContext: target?.isReply != false,
                         dismissLabel: "Switch to Comment",
                         onDismiss: !root.deleted && targetID != root.id ? { respond(to: root) } : nil) { newID in
                    sentID = newID
                    if !root.deleted { self.targetID = root.id }
                    replying = false
                }
            }
        }
        .overlay {
            if visibleIDs.isEmpty {
                ContentUnavailableView("Post Not Found", systemImage: "questionmark.bubble",
                                       description: Text("It may have been deleted for good on another device."))
            }
        }
        .task(id: model.revision) {
            posts = (try? model.store.thread(id)) ?? []
            if targetID == nil, let focus, !focus.deleted { targetID = focus.id }
        }
    }
}

/// Writes a comment or a reply, at the bottom of a thread or over the feed.
/// Changing the target leaves the draft and any pending imports intact.
struct ReplyBar: View {
    let threadID: String
    let target: Post?
    @FocusState.Binding var focused: Bool
    /// Whether to say above the text what it answers.
    let showsContext: Bool
    let dismissLabel: LocalizedStringKey
    /// The button beside what it answers; none without it.
    let onDismiss: (() -> Void)?
    /// Whether that closes the bar, and so loses what is attached.
    var dismissCloses = false
    let onSent: (String) -> Void
    /// Told whether something is written or attached.
    var onContent: (Bool) -> Void = { _ in }
    @Environment(AppModel.self) private var model
    @State private var text = ""
    @State private var selectedTags: [String] = []
    @State private var pickingTags = false
    @State private var confirmDiscard = false
    @State private var attachments = ComposerAttachments()

    private var draft: DraftStore { .reply(in: threadID) }
    private var isComment: Bool { target?.isReply == false }
    private var count: Int { text.trimmingCharacters(in: .whitespacesAndNewlines).count }
    private var hasContent: Bool { count > 0 || !attachments.isEmpty }

    var body: some View {
        VStack(spacing: 0) {
            if showsContext {
                ReplyContext(target: target, dismissLabel: dismissLabel, onDismiss: onDismiss.map { dismiss in
                    { if dismissCloses && !attachments.isEmpty { confirmDiscard = true } else { dismiss() } }
                })
                .padding(.horizontal, 12)
                .padding(.top, 8)
                .confirmationDialog("Discard Attachments?", isPresented: $confirmDiscard, titleVisibility: .visible) {
                    Button("Discard", role: .destructive) { onDismiss?() }
                } message: {
                    Text("Text is kept as a draft, but attachments aren’t.")
                }
            }
            if !selectedTags.isEmpty {
                TagChipBar(selected: $selectedTags, showAddButton: false)
            }
            AttachmentStrip(draft: attachments, editing: Binding(get: { focused }, set: { focused = $0 }))
            HStack(alignment: .bottom, spacing: 10) {
                Menu {
                    AttachmentButtons(draft: attachments) {
                        text = ListContinuation.addTask(to: text)
                        focused = true
                    }
                    Button {
                        pickingTags = true
                    } label: {
                        Label("Add Tag", systemImage: "tag")
                    }
                } label: {
                    Image(systemName: "plus")
                        .font(.title3)
                        .foregroundStyle(.secondary)
                        .barButton()
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Add Attachment or Task")
                HStack(alignment: .bottom, spacing: 8) {
                    TextField(isComment ? "Write a comment…" : "Write a reply…", text: $text, axis: .vertical)
                        .font(model.postFont())
                        .lineLimit(1...5)
                        .focused($focused)
                        .onChange(of: text) { old, new in
                            if let continued = ListContinuation.apply(old: old, new: new) { text = continued }
                        }
                    if count > Limits.body - 500 {
                        Text("\(Limits.body - count)")
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(count > Limits.body ? .red : .secondary)
                            .padding(.bottom, 2)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .frame(minHeight: 36)
                .background(Color.secondary.opacity(0.1), in: RoundedRectangle(cornerRadius: 18))
                Button(action: send) {
                    if attachments.loading {
                        ProgressView().barButton()
                    } else {
                        Image(systemName: "arrow.up.circle.fill")
                            .font(.system(size: 32))
                            .barButton()
                    }
                }
                .disabled(target == nil || !hasContent || count > Limits.body || attachments.loading)
                .accessibilityLabel("Send")
                .keyboardShortcut(.return)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
        }
        .frame(maxWidth: 716)
        .frame(maxWidth: .infinity)
        // On behind the keyboard too: its top corners are round, and a
        // backing that stopped there left the page showing beside them.
        .background { Rectangle().fill(.bar).ignoresSafeArea(.all, edges: .bottom) }
        .sheet(isPresented: $pickingTags, onDismiss: { focused = true }) {
            TagPickerSheet(selected: $selectedTags)
        }
        .onChange(of: model.revision) {
            selectedTags.removeAll { model.tagsByID[$0] == nil }
        }
        .onAppear {
            guard text.isEmpty, let saved = draft.load() else { return }
            text = saved.text
            selectedTags = saved.tags.filter { model.tagsByID[$0] != nil }
        }
        .onChange(of: text) { draft.save(text, tags: selectedTags) }
        .onChange(of: selectedTags) { draft.save(text, tags: selectedTags) }
        .onChange(of: hasContent, initial: true) { onContent(hasContent) }
    }

    private func send() {
        guard let target, hasContent, count <= Limits.body, !attachments.loading else { return }
        model.perform {
            let newID = try model.store.create(body: text, replyTo: target.id, tags: selectedTags, attachments: attachments.added)
            text = ""
            selectedTags = []
            attachments.added = []
            // The bar may be gone before it sees the text change.
            draft.clear()
            onSent(newID)
        }
    }
}

private struct ReplyContext: View {
    let target: Post?
    let dismissLabel: LocalizedStringKey
    let onDismiss: (() -> Void)?

    private func title(_ post: Post) -> String {
        switch (post.isReply, post.author.isEmpty) {
        case (true, true): String(localized: "Replying to yourself")
        case (true, false): String(localized: "Replying to @\(post.author)")
        case (false, true): String(localized: "Commenting on your post")
        case (false, false): String(localized: "Commenting on @\(post.author)’s post")
        }
    }

    var body: some View {
        HStack(spacing: 10) {
            HStack(spacing: 10) {
                Capsule()
                    .fill(Color.secondary.opacity(0.4))
                    .frame(width: 3)
                if let target {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title(target))
                            .font(.caption.weight(.semibold))
                            .lineLimit(1)
                        Text(target.snippet)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                    .padding(.vertical, 2)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    if let picture = target.attachments.first(where: { $0.kind == .image || $0.isVideo }), let url = picture.url {
                        Thumbnail(url: url, video: picture.isVideo)
                            .frame(width: 40, height: 40)
                            .clipShape(.rect(cornerRadius: 6))
                    }
                } else {
                    Text("This post was deleted")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .padding(.vertical, 2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .accessibilityElement(children: .combine)
            if let onDismiss {
                Button(action: onDismiss) {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(.secondary)
                        .frame(width: 32, height: 32)
                        // Easier to hit, without taking more room.
                        .contentShape(Rectangle().inset(by: -6))
                }
                .buttonStyle(.plain)
                .accessibilityLabel(dismissLabel)
            }
        }
        // As tall as the words, not as the line beside them would stretch.
        .fixedSize(horizontal: false, vertical: true)
    }
}

private extension View {
    /// A button of the reply bar: as tall as one line of its text, but
    /// easier to hit than that.
    func barButton() -> some View {
        frame(minWidth: 32, minHeight: 36)
            .contentShape(Rectangle().inset(by: -6))
    }
}

/// A comment and the replies under it, which share its avatar column. A
/// port of the Mac's commentGroups: each reply joins the group of the
/// top-level comment it leads back to.
struct CommentGroup: Identifiable {
    var posts: [Post]
    /// Whether the comment answers a post that isn't in the thread.
    var showsReference: Bool
    var id: String { posts[0].id }

    static func make(_ thread: [Post]) -> [CommentGroup] {
        guard let root = thread.first?.id else { return [] }
        let byID = Dictionary(thread.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var owner: [String: String] = [:]
        var groups: [CommentGroup] = []
        var index: [String: Int] = [:]
        for post in thread.dropFirst() {
            // A parent can be missing, or dated after the reply: walk up to
            // the comment under the root, remembering the path.
            var head = post
            var path: [String] = []
            while head.replyTo != root, owner[head.id] == nil, !path.contains(head.id) {
                path.append(head.id)
                guard let parent = byID[head.replyTo] else { break }
                head = parent
            }
            let comment = owner[head.id] ?? head.id
            for id in path { owner[id] = comment }
            if let i = index[comment] {
                if post.id != comment { groups[i].posts.append(post) }
            } else {
                index[comment] = groups.count
                let first = byID[comment] ?? post
                groups.append(CommentGroup(posts: post.id == comment ? [post] : [first, post],
                                           showsReference: byID[first.replyTo] == nil))
            }
        }
        // Keep deleted ancestors for grouping, then hide their rows and any empty groups.
        return groups.compactMap { group in
            let visible = group.posts.filter(\.isVisibleInThread)
            guard !visible.isEmpty else { return nil }
            return CommentGroup(posts: visible, showsReference: group.showsReference)
        }
    }
}

/// The post that starts a thread: who wrote it and when, the post, and its
/// favorite and reply buttons. An article has its own title and byline.
private struct RootPost: View {
    let post: Post
    let onTitlePassed: (Bool) -> Void
    let onReply: () -> Void
    @Environment(AppModel.self) private var model

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if !post.isArticle {
                HStack(spacing: 12) {
                    let identity = Identity(post, profile: model.profile)
                    Avatar(identity: identity, size: 36)
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 8) { byline(identity) }
                        VStack(alignment: .leading, spacing: 2) { byline(identity) }
                    }
                    Spacer(minLength: 0)
                }
            }
            if post.isReply {
                ReferenceCard(post: post.ref, replying: true)
            }
            PostContent(post: post, onTitlePassed: onTitlePassed)
            if !post.deleted {
                PostButtons(post: post, onReply: onReply)
                    .padding(.top, -12)
            }
        }
        .environment(\.stripBleed, EdgeInsets(top: 0, leading: ThreadView.margin, bottom: 0, trailing: ThreadView.margin))
        .padding(.top, post.isArticle ? 6 : 12)
        .padding(.bottom, post.deleted ? (post.isArticle ? 20 : 12) : 8)
        .contentShape(Rectangle())
        .modifier(RootMenu(post: post, onReply: onReply))
    }

    @ViewBuilder
    private func byline(_ identity: Identity) -> some View {
        Text(identity.name).font(.callout.weight(.semibold))
        if post.pinned {
            Image(systemName: "pin.fill")
                .font(.footnote)
                .foregroundStyle(Color.pin)
                .accessibilityLabel("Pinned")
        }
        TimeLabel(post: post)
            .font(.footnote)
            .foregroundStyle(.secondary)
    }
}

/// A post's menu on touch and hold. Not an article's: that would lift all of
/// it, and holding its text selects. Its menu is the one at the top.
private struct RootMenu: ViewModifier {
    let post: Post
    let onReply: () -> Void

    func body(content: Content) -> some View {
        if post.isArticle || post.deleted {
            content
        } else {
            content.contextMenu { PostActions(post: post, onReply: onReply) }
        }
    }
}

/// A comment or reply: its avatar in the column on the left, joined by a
/// line to the next one in its group, then who, how long ago, and the post.
private struct CommentRow: View {
    let post: Post
    let showsReference: Bool
    /// Whether another reply follows in the same group.
    let joined: Bool
    let highlighted: Bool
    let onReply: () -> Void
    @Environment(AppModel.self) private var model

    var body: some View {
        let identity = Identity(post, profile: model.profile)
        HStack(alignment: .top, spacing: 12) {
            VStack(spacing: 6) {
                Avatar(identity: identity, size: 28)
                if joined {
                    Capsule()
                        .fill(.separator)
                        .frame(width: 2)
                        .frame(maxHeight: .infinity)
                        .padding(.bottom, 14)
                }
            }
            .padding(.top, 8)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(identity.name)
                        .font(.subheadline.weight(.semibold))
                    TimeLabel(post: post)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                .frame(minHeight: 28)
                .padding(.bottom, -2)
                if showsReference {
                    ReferenceCard(post: post.ref, replying: true)
                }
                PostContent(post: post)
                PostButtons(post: post, showsCount: false, onReply: onReply) { PostActions(post: post, onReply: onReply) }
                    .padding(.top, -8)
            }
            .padding(.top, 7)
            .padding(.bottom, 8)
            // Not to the left, over the avatars.
            .environment(\.stripBleed, EdgeInsets(top: 0, leading: 0, bottom: 0, trailing: ThreadView.margin))
        }
        .background {
            if highlighted {
                RoundedRectangle(cornerRadius: 12)
                    .fill(Color.accentColor.opacity(0.08))
                    .padding(.horizontal, -8)
            }
        }
        .contentShape(Rectangle())
        .contextMenu {
            PostActions(post: post, onReply: onReply)
        }
    }
}
