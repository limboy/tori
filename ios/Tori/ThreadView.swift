import SwiftUI
import ToriKit

private extension Post {
    // Only the original post can leave a placeholder when deleted.
    var isVisibleInThread: Bool { !deleted || !isReply }
}

/// A post's conversation, as the Mac shows it: the post that started it,
/// then each comment with the replies under it in one flat group, oldest
/// first, and a bar to reply to the post opened.
struct ThreadView: View {
    let id: String
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @Environment(\.dismiss) private var dismiss
    @State private var posts: [Post] = []
    @State private var reply = ""
    @State private var scrolled = false
    @FocusState private var replying: Bool

    private var root: Post? { posts.first }
    private var focus: Post? { posts.first { $0.id == id } }

    var body: some View {
        let groups = CommentGroup.make(posts)
        let visibleIDs = posts.compactMap { $0.isVisibleInThread ? $0.id : nil }
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let root, root.isVisibleInThread {
                        RootPost(post: root)
                            .id(root.id)
                    }
                    ForEach(groups) { group in
                        Divider()
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(Array(group.posts.enumerated()), id: \.element.id) { index, post in
                                CommentRow(post: post, showsReference: index == 0 && group.showsReference,
                                           joined: index < group.posts.count - 1, highlighted: post.id == id)
                                    .id(post.id)
                            }
                        }
                    }
                }
                .frame(maxWidth: 716, alignment: .leading)
                .padding(.horizontal, 20)
                .padding(.bottom)
                .frame(maxWidth: .infinity)
            }
            .contentShape(Rectangle())
            .simultaneousGesture(TapGesture().onEnded { replying = false })
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: visibleIDs) { old, new in
                if !scrolled, new.contains(id) {
                    scrolled = true
                    if id != root?.id { proxy.scrollTo(id, anchor: .top) }
                } else if new.count > old.count, let last = new.last, !old.isEmpty {
                    withAnimation { proxy.scrollTo(last, anchor: .bottom) }
                }
            }
        }
        .background(Color.paper)
        .navigationTitle(root?.isArticle == true ? "Article" : groups.isEmpty ? "Post" : "Thread")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let focus, !focus.deleted {
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        PostActions(post: focus, onDelete: { dismiss() })
                    } label: {
                        Label("More", systemImage: "ellipsis")
                    }
                }
            }
        }
        .safeAreaInset(edge: .bottom) {
            if let focus, !focus.deleted {
                replyBar(focus)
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
        }
    }

    private func replyBar(_ focus: Post) -> some View {
        HStack(alignment: .bottom, spacing: 10) {
            Button {
                navigator.compose(.reply(focus))
            } label: {
                Image(systemName: "plus")
                    .font(.body.weight(.semibold))
                    .frame(width: 38, height: 38)
                    .glass(in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Reply with Attachments")
            HStack(alignment: .bottom) {
                TextField(focus.isArticle ? "Add a Comment" : "Reply", text: $reply, axis: .vertical)
                    .lineLimit(1...6)
                    .focused($replying)
                    .padding(.vertical, 7)
                if !reply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    Button {
                        send(to: focus)
                    } label: {
                        Image(systemName: "arrow.up.circle.fill")
                            .font(.title)
                            .symbolRenderingMode(.multicolor)
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(.tint)
                    .padding(.vertical, 2)
                    .accessibilityLabel("Send")
                    .transition(.scale.combined(with: .opacity))
                }
            }
            .padding(.leading, 14)
            .padding(.trailing, 3)
            .frame(minHeight: 38)
            .glass(in: RoundedRectangle(cornerRadius: 19))
            .animation(.snappy, value: reply.isEmpty)
        }
        .frame(maxWidth: 716)
        .padding(.horizontal)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity)
        .modifier(BarBackground())
    }

    private func send(to focus: Post) {
        let text = reply
        model.perform {
            try model.store.create(body: text, replyTo: focus.id)
            reply = ""
        }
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
    @Environment(AppModel.self) private var model

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if !post.isArticle {
                HStack(spacing: 12) {
                    let identity = Identity(post, profile: model.profile)
                    Avatar(identity: identity)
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
            PostContent(post: post)
            if !post.deleted {
                PostButtons(post: post)
            }
        }
        .padding(.top, post.isArticle ? 6 : 12)
        .padding(.bottom, post.isArticle ? 20 : 12)
        .contentShape(Rectangle())
        .contextMenu {
            if !post.deleted { PostActions(post: post) }
        }
    }

    @ViewBuilder
    private func byline(_ identity: Identity) -> some View {
        Text(identity.name).font(.callout.weight(.semibold))
        Text(post.timeLabel)
            .font(.footnote)
            .foregroundStyle(.secondary)
            .monospacedDigit()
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
                }
            }
            .padding(.top, 10)
            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(identity.name)
                        .font(.subheadline.weight(.semibold))
                    Text(post.date, format: .relative(presentation: .named, unitsStyle: .abbreviated))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                    Spacer(minLength: 0)
                    Menu {
                        PostActions(post: post)
                    } label: {
                        Image(systemName: "ellipsis").frame(width: 32, height: 28)
                    }
                    .foregroundStyle(.primary)
                    .accessibilityLabel("More actions")
                }
                .frame(minHeight: 28)
                if showsReference {
                    ReferenceCard(post: post.ref, replying: true)
                }
                PostContent(post: post)
                PostButtons(post: post)
            }
            .padding(.vertical, 10)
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
            PostActions(post: post)
        }
    }
}

/// Favorite and reply, under a post in a thread, as on the Mac.
private struct PostButtons: View {
    let post: Post
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator

    var body: some View {
        HStack(spacing: 0) {
            Button {
                model.perform { try model.store.setFavorite(post.id, !post.favorite) }
            } label: {
                Image(systemName: post.favorite ? "heart.fill" : "heart")
                    .foregroundStyle(post.favorite ? Color.favorite : Color.primary)
                    .frame(width: 44, height: 36)
                    .contentShape(Rectangle())
            }
            .accessibilityLabel(post.favorite ? "Remove from Favorites" : "Add to Favorites")
            Button {
                navigator.compose(.reply(post))
            } label: {
                HStack(spacing: 4) {
                    Image(systemName: "bubble.right")
                    if !post.isReply && post.replies > 0 {
                        Text(post.replies, format: .number)
                    }
                }
                .frame(minWidth: 44, minHeight: 36)
                .contentShape(Rectangle())
            }
            .accessibilityLabel(!post.isReply && post.replies > 0 ? "Reply, \(post.replies) replies" : "Reply")
        }
        .padding(.leading, -13)
        .font(.subheadline)
        .buttonStyle(.plain)
    }
}

extension View {
    /// Liquid Glass where the system has it, a bordered field before.
    @ViewBuilder
    func glass(in shape: some Shape) -> some View {
        if #available(iOS 26.0, *) {
            glassEffect(.regular.interactive(), in: shape)
        } else {
            background(shape.fill(.background))
                .overlay(shape.stroke(.separator))
        }
    }
}

/// The bar behind floating glass controls is the content itself; before
/// iOS 26, a material bar.
struct BarBackground: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 26.0, *) {
            content
        } else {
            content.background(.bar)
        }
    }
}
