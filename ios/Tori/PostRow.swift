import SwiftUI
import ToriKit

/// A post in a list: what it replies to, its text, attachments and links,
/// and when it was written.
struct PostRow: View {
    enum Style { case feed, trash, thread, focus }

    let post: Post
    var style: Style = .feed
    /// Whether to quote the post it replies to; in a thread, only when that
    /// isn't the post that started it.
    var replyContext: Bool?
    @Environment(Navigator.self) private var navigator

    private var opens: Bool { style == .feed }
    private var showsReplyContext: Bool { replyContext ?? (style == .feed || style == .trash) }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !post.author.isEmpty {
                Label(post.author, systemImage: "sparkles")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.tint)
            }
            if showsReplyContext && post.isReply {
                ReplyContext(post: post)
            }
            if post.deleted && style != .trash {
                Text("This post was deleted.")
                    .italic()
                    .foregroundStyle(.secondary)
            } else if post.isArticle {
                article
            } else {
                if !post.body.isEmpty {
                    BodyText(post: post, interactive: style != .trash, font: style == .focus ? .title3 : .body)
                }
                AttachmentsView(post: post, hidden: [])
            }
            if !post.deleted, !post.links.isEmpty {
                ForEach(post.links) { link in
                    LinkCard(post: link)
                }
            }
            footer
        }
        .padding(.vertical, 6)
        .alignmentGuide(.listRowSeparatorLeading) { _ in 0 }
        .contentShape(Rectangle())
        .background {
            if opens {
                // Opens the thread, but leaves the row's own buttons theirs.
                NavigationLink(value: Route.thread(post.id)) { EmptyView() }
                    .opacity(0)
            }
        }
    }

    @ViewBuilder
    private var article: some View {
        if style == .focus || style == .thread {
            Text(post.title)
                .font(.largeTitle.bold())
                .fontDesign(.serif)
            BodyText(post: post, interactive: true, font: .body, article: true)
            AttachmentsView(post: post, hidden: Set(Article.placed(post.body)))
        } else {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(post.title)
                        .font(.headline)
                        .fontDesign(.serif)
                    Text(Article.excerpt(post.body))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(3)
                }
                Spacer(minLength: 0)
                if let cover = post.attachments.first(where: { $0.kind == .image }), let url = cover.url {
                    Thumbnail(url: url, video: false)
                        .frame(width: 64, height: 64)
                        .clipShape(.rect(cornerRadius: 8))
                }
            }
        }
    }

    private var footer: some View {
        HStack(spacing: 14) {
            Text(post.timeLabel)
            if post.replies > 0 {
                HStack(spacing: 3) {
                    Image(systemName: "bubble.left")
                    Text(post.replies, format: .number)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("\(post.replies) replies")
            }
            if post.isArticle && style == .feed {
                Label("Article", systemImage: "doc.richtext")
                    .labelStyle(.iconOnly)
            }
            Spacer()
            if post.favorite {
                Image(systemName: "star.fill")
                    .foregroundStyle(.yellow)
                    .accessibilityLabel("Favorite")
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .labelStyle(.titleAndIcon)
    }
}

/// The post a reply answers, as a quote above it.
struct ReplyContext: View {
    let post: Post
    @Environment(Navigator.self) private var navigator

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "arrowshape.turn.up.left.fill")
                .font(.caption2)
                .foregroundStyle(.tertiary)
            if let ref = post.ref {
                Text(ref.snippet)
                    .lineLimit(1)
            } else {
                Text("Replying to a deleted post").italic()
            }
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
    }
}

/// A post another one links to with tori://post/<id>.
struct LinkCard: View {
    let post: Post
    @Environment(Navigator.self) private var navigator

    var body: some View {
        Button {
            navigator.open(post.id)
        } label: {
            HStack(spacing: 10) {
                Image(systemName: post.isArticle ? "doc.richtext" : "text.bubble")
                    .foregroundStyle(.tint)
                VStack(alignment: .leading, spacing: 2) {
                    Text(post.snippet)
                        .font(.subheadline.weight(post.isArticle ? .semibold : .regular))
                        .foregroundStyle(.primary)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                    Text(post.timeLabel)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer(minLength: 0)
                Image(systemName: "chevron.forward")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
            }
            .padding(10)
            .background(.fill.quaternary, in: .rect(cornerRadius: 12))
        }
        .buttonStyle(.plain)
    }
}
