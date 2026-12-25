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
            .background(Color.secondary.opacity(0.06), in: .rect(cornerRadius: 12))
            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color.secondary.opacity(0.18), lineWidth: 0.5))
    }
}

/// A post in a timeline: the avatar in a column of its own, then who and
/// when, what it replies to, the post, and its buttons.
struct PostRow: View {
    let post: Post
    let navigates: Bool
    /// Nil in the Trash, whose posts have no buttons.
    var actions: PostActions?
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        // Large text needs the avatar's column for itself.
        let stacked = typeSize.isAccessibilitySize
        HStack(alignment: .top, spacing: 12) {
            if !stacked { avatar(size: 36) }
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 8) {
                    if stacked { avatar(size: 28) }
                    byline
                }
                // The link that opens the post is invisible: VoiceOver uses this.
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(navigates ? .isButton : [])
                .accessibilityAction { if navigates { navigator.open(post.id) } }
                if post.isReply {
                    ReferenceCard(post: post.ref, replying: true)
                        .padding(.vertical, 2)
                }
                PostContent(post: post, preview: true)
                if let actions {
                    PostButtons(post: post, onReply: actions.onReply) { actions }
                        .padding(.vertical, stacked ? 2 : -8)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        // Not to the left, over the avatars.
        .environment(\.stripBleed, EdgeInsets(top: 0, leading: 0, bottom: 0, trailing: Self.margin))
        .frame(maxWidth: 716, alignment: .leading)
        .padding(.horizontal, Self.margin)
        .padding(.top, 14)
        .padding(.bottom, actions == nil ? 14 : 8)
        .frame(maxWidth: .infinity)
        .contentShape(Rectangle())
        .contentShape(.contextMenuPreview, .rect(cornerRadius: 20))
        .background {
            if navigates {
                // Leave the reference cards and pictures independently tappable.
                NavigationLink(value: Route.thread(post.id)) { EmptyView() }
                    .opacity(0)
            }
        }
    }

    private static let margin: CGFloat = 16

    private func avatar(size: CGFloat) -> some View {
        Avatar(identity: Identity(post, profile: model.profile), size: size)
    }

    private var byline: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 6) { bylineParts }
            VStack(alignment: .leading, spacing: 2) { bylineParts }
        }
        .font(.footnote)
        .foregroundStyle(.secondary)
    }

    @ViewBuilder
    private var bylineParts: some View {
        Text(Identity.headline(post, profile: model.profile))
            .font(.subheadline.weight(.semibold))
            .foregroundStyle(Color.primary)
            .lineLimit(1)
        HStack(spacing: 6) {
            TimeLabel(post: post)
            if post.pinned {
                Image(systemName: "pin.fill")
                    .imageScale(.small)
                    .foregroundStyle(Color.pin)
                    .accessibilityLabel("Pinned")
            }
        }
    }
}

/// Favorite and reply under a post, with its menu at the end when it has one.
struct PostButtons<Items: View>: View {
    let post: Post
    /// Off under a comment in a thread, where its replies follow it.
    var showsCount = true
    let onReply: () -> Void
    @ViewBuilder let menu: () -> Items
    @Environment(AppModel.self) private var model
    @Environment(\.dynamicTypeSize) private var typeSize
    /// Counts favorites made here, for the bounce and the tap felt.
    @State private var taps = 0

    var body: some View {
        let replies = showsCount ? post.replies : 0
        // The space beside small icons is in their 44 points; big ones fill it.
        HStack(spacing: typeSize.isAccessibilitySize ? 16 : 4) {
            Button {
                if !post.favorite { taps += 1 }
                model.perform { try model.store.setFavorite(post.id, !post.favorite) }
            } label: {
                Image(systemName: post.favorite ? "heart.fill" : "heart")
                    .foregroundStyle(post.favorite ? Color.favorite : Color.secondary)
                    .contentTransition(.symbolEffect(.replace))
                    .symbolEffect(.bounce, value: taps)
                    .frame(minWidth: 44, minHeight: 44, alignment: .leading)
                    .contentShape(Rectangle())
            }
            .sensoryFeedback(.impact(weight: .light), trigger: taps)
            .accessibilityLabel(post.favorite ? "Remove from Favorites" : "Add to Favorites")
            Button(action: onReply) {
                HStack(spacing: 5) {
                    Image(systemName: post.isReply ? "arrowshape.turn.up.left" : "bubble.right")
                    if replies > 0 {
                        Text(replies, format: .number).monospacedDigit()
                    }
                }
                .frame(minWidth: 44, minHeight: 44, alignment: .leading)
                .contentShape(Rectangle())
            }
            .accessibilityLabel(post.isReply ? "Reply" : "Comment")
            .accessibilityValue(replies > 0 ? "\(replies)" : "")
            if Items.self != EmptyView.self {
                Spacer(minLength: 0)
                Menu(content: menu) {
                    Image(systemName: "ellipsis")
                        .frame(minWidth: 44, minHeight: 44, alignment: .trailing)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel("More actions")
            }
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
        .buttonStyle(.plain)
    }
}

extension PostButtons where Items == EmptyView {
    init(post: Post, onReply: @escaping () -> Void) {
        self.init(post: post, onReply: onReply) { EmptyView() }
    }
}

struct PostContent: View {
    let post: Post
    var preview = false
    /// Told whether an article's title has scrolled off the top.
    var onTitlePassed: (Bool) -> Void = { _ in }
    @State private var gallery = MediaGallery()

    var body: some View {
        let cards = Tasks.postLinks(post.body).filter { $0 != post.id }
        VStack(alignment: .leading, spacing: preview ? 8 : post.isArticle ? 14 : 10) {
            if post.deleted && !preview {
                Text("This post was deleted.")
                    .italic()
                    .foregroundStyle(.secondary)
            } else if post.isArticle && preview {
                ArticleCard(post: post)
            } else {
                let blocks = Markdown.blocks(post.body, article: post.isArticle, cards: Set(cards))
                if post.isArticle { ArticleHeader(post: post, onTitlePassed: onTitlePassed) }
                if !blocks.isEmpty {
                    BodyText(post: post, blocks: blocks, preview: preview)
                }
                AttachmentsView(post: post, hidden: Set(blocks.flatMap(\.mediaIDs)))
            }
            if !post.deleted || preview {
                ForEach(cards, id: \.self) { id in
                    ReferenceCard(post: post.links.first { $0.id == id })
                }
                if !post.tags.isEmpty {
                    PostTagsView(ids: post.tags)
                }
            }
        }
        .environment(gallery)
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
        let side: CGFloat = sizeClass == .compact ? 64 : 92
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .leading, spacing: 4) {
                Text(AttributedString(post.title).marking(searchTerms))
                    .font(model.postFont(offset: 2, weight: .semibold))
                    .lineLimit(2)
                    .accessibilityAddTraits(.isHeader)
                if !article.excerpt.isEmpty {
                    Text(AttributedString(article.excerpt).marking(searchTerms))
                        .font(model.postFont(offset: -1))
                        .foregroundStyle(.secondary)
                        .lineSpacing(model.scaledSpacing(2))
                        .lineLimit(2)
                }
                HStack(spacing: 4) {
                    Image(systemName: "doc.text").imageScale(.small).accessibilityHidden(true)
                    Text("Article · \(article.minutes) min read")
                }
                .font(.caption.weight(.medium))
                .foregroundStyle(.secondary)
                .padding(.top, 2)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if let url = article.cover, !typeSize.isAccessibilitySize {
                Thumbnail(url: url, video: false)
                    .frame(width: side, height: side)
                    .clipShape(.rect(cornerRadius: 9))
                    .accessibilityHidden(true)
            }
        }
        .padding(12)
        .timelineCard()
    }
}

private struct ArticleHeader: View {
    let post: Post
    let onTitlePassed: (Bool) -> Void
    @Environment(AppModel.self) private var model

    var body: some View {
        let name = Identity(post, profile: model.profile).name
        VStack(alignment: .leading, spacing: 6) {
            Text(post.title)
                .font(model.postFont(scale: 1.7, weight: .bold))
                .textSelection(.enabled)
                .accessibilityAddTraits(.isHeader)
                .onGeometryChange(for: Bool.self) { $0.frame(in: .scrollView).maxY <= 0 } action: { onTitlePassed($0) }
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
