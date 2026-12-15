import SwiftUI
import ToriKit

/// A post's conversation: the post that started it and every reply under
/// it, oldest first, with a bar to reply to the post opened.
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
        ScrollViewReader { proxy in
            List {
                ForEach(posts) { post in
                    PostRow(post: post, style: post.id == root?.id ? .focus : .thread,
                            replyContext: post.isReply && post.replyTo != root?.id)
                        .listRowBackground(post.id == id && post.id != root?.id ? Color.accentColor.opacity(0.08) : nil)
                        .listRowSeparator(post.id == root?.id ? .hidden : .automatic, edges: .top)
                        .contextMenu {
                            if !post.deleted { PostActions(post: post) }
                        }
                        .id(post.id)
                }
            }
            .listStyle(.plain)
            .onChange(of: posts.map(\.id)) { old, new in
                if !scrolled, new.contains(id) {
                    scrolled = true
                    if id != root?.id { proxy.scrollTo(id, anchor: .top) }
                } else if new.count > old.count, let last = new.last, !old.isEmpty {
                    withAnimation { proxy.scrollTo(last, anchor: .bottom) }
                }
            }
        }
        .navigationTitle(root?.isArticle == true ? "Article" : posts.count > 1 ? "Thread" : "Post")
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
            if posts.isEmpty {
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
        .padding(.horizontal)
        .padding(.vertical, 8)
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
