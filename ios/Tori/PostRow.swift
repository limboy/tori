import SwiftUI
import ToriKit

extension Color {
    private static func adaptive(_ light: Int, _ dark: Int) -> Color {
        Color(uiColor: UIColor { traits in
            UIColor(Color(hex: traits.userInterfaceStyle == .dark ? dark : light))
        })
    }

    static let paper = adaptive(0xffffff, 0x1c1c1e)
    static let favorite = adaptive(0xd22e51, 0xff6f8d)
    static let pin = adaptive(0xb06a10, 0xe8a33d)
    static let previewInk = adaptive(0x46464b, 0xc7c7cc)
    /// The busiest days of the activity heatmap.
    static let heat = adaptive(0x2563c9, 0x7aa7ff)
    /// Links and mentions, as on the Mac.
    static let postLink = heat
    static let inlineCode = adaptive(0xf1f0ec, 0x35353a)
    static let searchMatch = adaptive(0xffe58a, 0x6b5517)
    static let cardLine = adaptive(0xe3e2dd, 0x38383c)
    static let cardFill = adaptive(0xffffff, 0x2a2a2d)
}

extension EnvironmentValues {
    /// The words a feed is searched for, to mark in its posts.
    @Entry var searchTerms: [String] = []
    /// How far a strip of pictures may run past the text on each side, to
    /// scroll from under the edge of the screen.
    @Entry var stripBleed = EdgeInsets()
}

private extension View {
    func timelineCard() -> some View {
        frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.cardFill, in: .rect(cornerRadius: 12))
            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color.cardLine))
    }
}

/// The Mac timeline's compact byline, followed by the reply target and content.
struct PostRow: View {
    let post: Post
    let navigates: Bool
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 6) {
                    author
                    Spacer(minLength: 4)
                    metadata
                }
                VStack(alignment: .leading, spacing: 5) {
                    author
                    metadata
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            // The link that opens the post is invisible: VoiceOver uses this.
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(navigates ? .isButton : [])
            .accessibilityAction { if navigates { navigator.open(post.id) } }
            if post.isReply {
                ReferenceCard(post: post.ref, replying: true)
                    .padding(.top, 3)
            }
            PostContent(post: post, preview: true)
        }
        .environment(\.stripBleed, EdgeInsets(top: 0, leading: Self.margin, bottom: 0, trailing: Self.margin))
        .frame(maxWidth: 716, alignment: .leading)
        .padding(.horizontal, Self.margin)
        .padding(.top, 11)
        .padding(.bottom, 13)
        .frame(maxWidth: .infinity)
        .contentShape(Rectangle())
        .background {
            if navigates {
                // Leave the reference cards and pictures independently tappable.
                NavigationLink(value: Route.thread(post.id)) { EmptyView() }
                    .opacity(0)
            }
        }
    }

    private static let margin: CGFloat = 14

    private var author: some View {
        HStack(spacing: 6) {
            Avatar(identity: Identity(post, profile: model.profile), size: 18)
            Text(Identity.headline(post, profile: model.profile))
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Color.primary)
                .lineLimit(1)
        }
    }

    private var metadata: some View {
        HStack(spacing: 6) {
            if post.pinned {
                Image(systemName: "pin.fill")
                    .foregroundStyle(Color.pin)
                    .accessibilityLabel("Pinned")
            }
            if post.favorite {
                Image(systemName: "heart.fill")
                    .foregroundStyle(Color.favorite)
                    .accessibilityLabel("Favorite")
            }
            if post.replies > 0 {
                HStack(spacing: 4) {
                    Image(systemName: "bubble.right")
                    Text(post.replies, format: .number)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(post.isReply ? "\(post.replies) replies" : "\(post.replies) comments")
            }
            TimeLabel(post: post)
                .padding(.leading, 3)
        }
    }
}

struct PostContent: View {
    let post: Post
    var preview = false
    @Environment(AppModel.self) private var model

    var body: some View {
        let cards = Tasks.postLinks(post.body).filter { $0 != post.id }
        VStack(alignment: .leading, spacing: preview ? 5 : post.isArticle ? 14 : 10) {
            if post.deleted && !preview {
                Text("This post was deleted.")
                    .italic()
                    .foregroundStyle(.secondary)
            } else if post.isArticle && preview {
                ArticleCard(post: post)
            } else {
                let blocks = Markdown.blocks(post.body, article: post.isArticle, cards: Set(cards))
                if post.isArticle { ArticleHeader(post: post) }
                if !blocks.isEmpty {
                    BodyText(post: post, blocks: blocks, preview: preview)
                } else if preview && post.body.isEmpty {
                    Text(post.snippet)
                        .font(model.postFont())
                        .foregroundStyle(BodyText.postColor(preview: true))
                }
                AttachmentsView(post: post, hidden: Set(blocks.flatMap(\.mediaIDs)), preview: preview)
            }
            if !post.deleted || preview {
                ForEach(cards, id: \.self) { id in
                    ReferenceCard(post: post.links.first { $0.id == id })
                        .padding(.top, preview ? 3 : 0)
                }
                if !post.tags.isEmpty {
                    PostTagsView(ids: post.tags)
                }
            }
        }
    }
}

private struct ArticleCard: View {
    let post: Post
    @Environment(AppModel.self) private var model
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.searchTerms) private var searchTerms

    var body: some View {
        let article = ArticleText(post)
        let side: CGFloat = sizeClass == .compact ? 72 : 92
        HStack(spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    Image(systemName: "doc.text").accessibilityHidden(true)
                    Text("Article · \(article.minutes) min read")
                }
                .font(.caption.weight(.medium))
                .foregroundStyle(.secondary)
                Text(AttributedString(post.title).marking(searchTerms))
                    .font(model.postFont(offset: 4, weight: .bold))
                    .accessibilityAddTraits(.isHeader)
                if !article.excerpt.isEmpty {
                    Text(AttributedString(article.excerpt).marking(searchTerms))
                        .font(model.postFont())
                        .foregroundStyle(Color.previewInk)
                        .lineSpacing(model.scaledSpacing(3))
                        .lineLimit(3)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let url = article.cover, !typeSize.isAccessibilitySize {
                Thumbnail(url: url, video: false)
                    .frame(width: side, height: side)
                    .clipShape(.rect(cornerRadius: 9))
                    .accessibilityHidden(true)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .timelineCard()
    }
}

private struct ArticleHeader: View {
    let post: Post
    @Environment(AppModel.self) private var model

    var body: some View {
        let name = Identity(post, profile: model.profile).name
        VStack(alignment: .leading, spacing: 6) {
            Text(post.title)
                .font(model.postFont(scale: 2, weight: .bold))
                .accessibilityAddTraits(.isHeader)
            HStack(spacing: 6) {
                TimelineView(.everyMinute) { _ in
                    Text("\(Text(name).fontWeight(.medium).foregroundStyle(.primary)) · \(post.timeLabel) · \(ArticleText(post).minutes) min read")
                }
                if post.pinned {
                    Image(systemName: "pin.fill")
                        .foregroundStyle(Color.pin)
                        .accessibilityLabel("Pinned")
                }
            }
            .font(.footnote)
            .foregroundStyle(.secondary)
        }
    }
}

/// Reply targets and linked posts share the same card in both views.
struct ReferenceCard: View {
    let post: Post?
    var replying = false
    @Environment(AppModel.self) private var model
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
                            .foregroundStyle(.secondary)
                        Text(post.snippet)
                            .font(model.postFont(weight: post.isArticle ? .semibold : .regular))
                            .foregroundStyle(post.isArticle ? Color.primary : Color.previewInk)
                            .lineSpacing(model.scaledSpacing(3))
                            .lineLimit(3)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    if let image = post.attachments.first(where: { $0.kind == .image }), let url = image.url {
                        Thumbnail(url: url, video: false)
                            .frame(width: 52, height: 52)
                            .clipShape(.rect(cornerRadius: 8))
                    }
                }
                .multilineTextAlignment(.leading)
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .timelineCard()
            }
            .buttonStyle(.plain)
        } else {
            Text(replying ? "The post this replies to was deleted" : "The linked post is gone")
                .font(.footnote)
                .foregroundStyle(.secondary)
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .timelineCard()
        }
    }

    private func meta(_ post: Post) -> String {
        var parts: [String] = []
        if replying { parts.append(String(localized: "Replying to")) }
        if !post.author.isEmpty { parts.append("@" + post.author) }
        if post.isArticle { parts.append(String(localized: "Article · \(ArticleText(post).minutes) min read")) }
        parts.append(post.timeLabel)
        return parts.joined(separator: " · ")
    }
}
