import SwiftUI
import ToriKit

/// A post in the feed or the Trash, as the Mac's timeline shows it: who
/// wrote it and when, what it replies to, then the post itself.
struct PostRow: View {
    enum Style { case feed, trash }

    let post: Post
    var style: Style = .feed
    @Environment(AppModel.self) private var model

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            header
            if post.isReply {
                ReferenceCard(post: post.ref, replying: true)
            }
            PostContent(post: post, interactive: style != .trash, reading: false)
        }
        .padding(.vertical, 6)
        .alignmentGuide(.listRowSeparatorLeading) { _ in 0 }
        .contentShape(Rectangle())
        .background {
            if style == .feed {
                // Opens the thread, but leaves the row's own buttons theirs.
                NavigationLink(value: Route.thread(post.id)) { EmptyView() }
                    .opacity(0)
            }
        }
    }

    private var header: some View {
        HStack(spacing: 6) {
            Avatar(identity: Identity(post, profile: model.profile), size: 20)
            Text(Identity.headline(post, profile: model.profile))
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color.primary)
                .lineLimit(1)
            Spacer(minLength: 4)
            if post.favorite {
                Image(systemName: "star.fill")
                    .foregroundStyle(.yellow)
                    .accessibilityLabel("Favorite")
            }
            if post.replies > 0 {
                HStack(spacing: 3) {
                    Image(systemName: "bubble.left")
                    Text(post.replies, format: .number)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("\(post.replies) replies")
            }
            Text(post.timeLabel)
                .monospacedDigit()
        }
        .font(.caption)
        .foregroundStyle(.secondary)
    }
}

/// A post's own content: its text and attachments, or an article, and the
/// posts it links to.
struct PostContent: View {
    let post: Post
    var interactive = true
    /// An article opened to read, rather than listed.
    var reading = false
    var font: Font = .body

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if post.deleted && interactive {
                Text("This post was deleted.")
                    .italic()
                    .foregroundStyle(.secondary)
            } else if post.isArticle {
                article
            } else {
                if !post.body.isEmpty {
                    BodyText(post: post, interactive: interactive, font: font)
                }
                AttachmentsView(post: post, hidden: [])
            }
            if !post.deleted, !post.links.isEmpty {
                ForEach(post.links) { link in
                    LinkCard(post: link)
                }
            }
        }
    }

    @ViewBuilder
    private var article: some View {
        if reading {
            VStack(alignment: .leading, spacing: 8) {
                Text(post.title)
                    .font(.largeTitle.bold())
                    .fontDesign(.serif)
                BodyText(post: post, interactive: true, font: .body, article: true)
                AttachmentsView(post: post, hidden: Set(Article.placed(post.body)))
            }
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
}

/// The post a reply answers, as the Mac's reference card: "Replying to",
/// who and when, and the start of it. Tapping it opens that post.
struct ReferenceCard: View {
    let post: Post?
    var replying = true
    @Environment(Navigator.self) private var navigator

    var body: some View {
        if let post {
            Button {
                navigator.open(post.id)
            } label: {
                HStack(alignment: .top, spacing: 12) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(meta(post))
                            .font(.caption)
                            .foregroundStyle(.tertiary)
                        Text(post.snippet)
                            .font(.subheadline.weight(post.isArticle ? .semibold : .regular))
                            .foregroundStyle(post.isArticle ? .primary : .secondary)
                            .lineLimit(3)
                            .multilineTextAlignment(.leading)
                    }
                    Spacer(minLength: 0)
                    if let image = post.attachments.first(where: { $0.kind == .image }), let url = image.url {
                        Thumbnail(url: url, video: false)
                            .frame(width: 44, height: 44)
                            .clipShape(.rect(cornerRadius: 6))
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .frame(maxWidth: .infinity, alignment: .leading)
                .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.separator))
            }
            .buttonStyle(.plain)
        } else {
            Text(replying ? "The post this replies to was deleted" : "The linked post is gone")
                .font(.subheadline)
                .italic()
                .foregroundStyle(.secondary)
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .frame(maxWidth: .infinity, alignment: .leading)
                .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.separator))
        }
    }

    private func meta(_ post: Post) -> String {
        var parts: [String] = []
        if replying { parts.append(String(localized: "Replying to")) }
        if !post.author.isEmpty { parts.append("@" + post.author) }
        if post.isArticle { parts.append(String(localized: "Article")) }
        parts.append(post.timeLabel)
        return parts.joined(separator: " · ")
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
