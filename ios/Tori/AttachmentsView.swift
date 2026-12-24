import AVFoundation
import ImageIO
import SwiftUI
import ToriKit

/// Loose pictures share a horizontal strip in the feed and thread.
struct AttachmentsView: View {
    let post: Post
    let hidden: Set<String>
    let preview: Bool
    @Environment(Navigator.self) private var navigator
    @Environment(\.stripBleed) private var bleed

    var body: some View {
        let shown = post.attachments.filter { !hidden.contains($0.id) }
        let images = shown.filter { $0.kind == .image && $0.url != nil }
        if images.count == 1, let image = images.first {
            MediaTile(attachment: image, all: post.attachments, natural: true)
                .frame(maxWidth: 460, maxHeight: 340, alignment: .leading)
        } else if !images.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(spacing: 8) {
                    ForEach(images) { image in
                        MediaTile(attachment: image, all: post.attachments)
                            .frame(width: 240, height: 170)
                    }
                }
                .scrollTargetLayout()
            }
            .bleeding(bleed)
            .frame(height: 170)
            .scrollTargetBehavior(.viewAligned)
        }
        if !preview || post.deleted {
            ForEach(shown.filter { $0.kind != .image }) { attachment in
                if attachment.isVideo {
                    MediaTile(attachment: attachment, all: post.attachments, natural: true)
                        .frame(maxWidth: 460, maxHeight: 340, alignment: .leading)
                } else if attachment.kind == .text {
                    PastedText(attachment: attachment)
                } else {
                    FileChip(attachment: attachment) { navigator.show(attachment, in: post.attachments) }
                }
            }
        }
    }
}

private extension View {
    /// Lets a scrolling strip run past the text, starting in line with it.
    func bleeding(_ bleed: EdgeInsets) -> some View {
        contentMargins(.leading, bleed.leading, for: .scrollContent)
            .contentMargins(.trailing, bleed.trailing, for: .scrollContent)
            .padding(.leading, -bleed.leading)
            .padding(.trailing, -bleed.trailing)
    }
}

private struct MediaTile: View {
    let attachment: Attachment
    let all: [Attachment]
    var natural = false
    var radius: CGFloat = 12
    var caption = ""
    @Environment(Navigator.self) private var navigator

    var body: some View {
        if let url = attachment.url {
            Button {
                navigator.show(attachment, in: all)
            } label: {
                Thumbnail(url: url, video: attachment.isVideo, natural: natural,
                          ratio: attachment.width > 0 && attachment.height > 0 ? CGFloat(attachment.width) / CGFloat(attachment.height) : nil)
                    .overlay {
                        if attachment.isVideo {
                            Image(systemName: "play.fill")
                                .font(.title2)
                                .foregroundStyle(.white)
                                .padding(14)
                                .background(.ultraThinMaterial, in: .circle)
                        }
                    }
                    .overlay(alignment: .bottom) {
                        if !caption.isEmpty {
                            Text(caption)
                                .font(.caption)
                                .lineLimit(2)
                                .foregroundStyle(.white)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(10)
                                .padding(.top, 12)
                                .background(LinearGradient(colors: [.clear, .black.opacity(0.6)], startPoint: .top, endPoint: .bottom))
                        }
                    }
                    .clipShape(.rect(cornerRadius: radius))
                    .overlay(RoundedRectangle(cornerRadius: radius).strokeBorder(Color.cardLine, lineWidth: 0.5))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(caption.isEmpty ? attachment.name : caption)
        }
    }
}

/// A picture or a video's first frame, read at the size it shows.
struct Thumbnail: View {
    let url: URL
    let video: Bool
    var natural = false
    /// The picture's width over its height, to hold its place while it loads.
    var ratio: CGFloat?
    @State private var image: UIImage?

    var body: some View {
        Group {
            if let image = image ?? Thumbnails.cached(url) {
                if natural {
                    Image(uiImage: image)
                        .resizable()
                        .aspectRatio(contentMode: .fit)
                } else {
                    Color.clear.overlay {
                        Image(uiImage: image).resizable().scaledToFill()
                    }
                }
            } else {
                Rectangle()
                    .fill(.fill.tertiary)
                    .aspectRatio(natural ? ratio ?? (video ? 16 / 9 : 1.5) : nil, contentMode: .fit)
            }
        }
        .task(id: url) {
            guard Thumbnails.cached(url) == nil else { return image = Thumbnails.cached(url) }
            let loaded = await Thumbnails.image(url, video: video)
            withAnimation(.easeOut(duration: 0.2)) { image = loaded }
        }
    }
}

enum Thumbnails {
    nonisolated(unsafe) private static let cache = NSCache<NSURL, UIImage>()

    static func cached(_ url: URL) -> UIImage? { cache.object(forKey: url as NSURL) }

    static func image(_ url: URL, video: Bool, maxPixel: CGFloat = 1200) async -> UIImage? {
        if let cached = cache.object(forKey: url as NSURL) { return cached }
        let image: UIImage? = await Task.detached(priority: .userInitiated) {
            if video {
                let generator = AVAssetImageGenerator(asset: AVURLAsset(url: url))
                generator.appliesPreferredTrackTransform = true
                generator.maximumSize = CGSize(width: maxPixel, height: maxPixel)
                return (try? await generator.image(at: .zero)).map { UIImage(cgImage: $0.image) }
            }
            return CGImageSourceCreateWithURL(url as CFURL, nil).flatMap { decode($0, maxPixel: maxPixel) }
        }.value
        if let image { cache.setObject(image, forKey: url as NSURL) }
        return image
    }

    static func decode(_ data: Data, maxPixel: CGFloat) -> UIImage? {
        CGImageSourceCreateWithData(data as CFData, nil).flatMap { decode($0, maxPixel: maxPixel) }
    }

    private static func decode(_ source: CGImageSource, maxPixel: CGFloat) -> UIImage? {
        CGImageSourceCreateThumbnailAtIndex(source, 0, [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: maxPixel,
        ] as CFDictionary).map { UIImage(cgImage: $0) }
    }
}

struct FileChip: View {
    let attachment: Attachment
    let open: () -> Void

    private var symbol: String {
        let mime = attachment.mime
        if mime.hasPrefix("audio/") { return "waveform" }
        if mime == "application/pdf" { return "doc.richtext" }
        if mime.contains("zip") || mime.contains("compressed") { return "doc.zipper" }
        if mime.hasPrefix("text/") { return "doc.plaintext" }
        return "doc"
    }

    var body: some View {
        Button(action: open) {
            HStack(spacing: 10) {
                Image(systemName: symbol)
                    .font(.title3)
                    .foregroundStyle(.tint)
                    .frame(width: 28)
                VStack(alignment: .leading, spacing: 1) {
                    Text(attachment.name)
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Text(byteCount(attachment.size))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer(minLength: 0)
            }
            .padding(10)
            .background(.fill.quaternary, in: .rect(cornerRadius: 12))
        }
        .buttonStyle(.plain)
        .disabled(attachment.url == nil)
    }
}

/// A long pasted text, folded until tapped.
struct PastedText: View {
    let attachment: Attachment
    @State private var open = false

    var body: some View {
        Button {
            withAnimation(.snappy) { open.toggle() }
        } label: {
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Label(attachment.name, systemImage: "text.alignleft")
                        .font(.subheadline.weight(.medium))
                    Spacer()
                    Image(systemName: "chevron.down")
                        .rotationEffect(.degrees(open ? 180 : 0))
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.tertiary)
                }
                Text(attachment.text)
                    .font(.system(.footnote, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(open ? nil : 3)
                    .multilineTextAlignment(.leading)
                    .textSelection(.enabled)
            }
            .foregroundStyle(.primary)
            .padding(10)
            .background(.fill.quaternary, in: .rect(cornerRadius: 12))
        }
        .buttonStyle(.plain)
    }
}

/// The article's inline media. Galleries scroll across and collage rows
/// divide the column in proportion to each picture's aspect ratio.
struct PlacedMedia: View {
    let post: Post
    let refs: [ArticleText.MediaRef]
    let rows: [Int]
    @Environment(Navigator.self) private var navigator
    @Environment(\.stripBleed) private var bleed

    @State private var measured: [URL: CGFloat] = [:]

    private struct Picture {
        let file: Attachment
        let caption: String
        let ratio: CGFloat
    }

    var body: some View {
        let pictures = refs.compactMap { ref -> Picture? in
            guard let a = post.attachments.first(where: { $0.id == ref.id && $0.kind == .image }), let url = a.url else { return nil }
            let ratio = a.width > 0 && a.height > 0 ? CGFloat(a.width) / CGFloat(a.height) : measured[url] ?? 1.5
            return Picture(file: a, caption: ref.caption, ratio: ratio)
        }
        VStack(spacing: 8) {
            if pictures.count > 1 {
                if rows.isEmpty {
                    gallery(pictures)
                } else {
                    collage(pictures)
                }
            }
            ForEach(refs.indices, id: \.self) { i in
                let ref = refs[i]
                if let a = post.attachments.first(where: { $0.id == ref.id }), a.url != nil {
                    if a.kind != .image && !a.isVideo {
                        FileChip(attachment: a) { navigator.show(a, in: post.attachments) }
                    } else if pictures.count < 2 || a.isVideo {
                        MediaTile(attachment: a, all: post.attachments, natural: true, radius: 10)
                            .frame(maxHeight: 560)
                        if !ref.caption.isEmpty {
                            Text(ref.caption)
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                                .multilineTextAlignment(.center)
                        }
                    }
                } else {
                    Text("A file that is no longer here")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .padding(14)
                        .frame(maxWidth: .infinity)
                        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Color.cardLine, style: StrokeStyle(dash: [5])))
                }
            }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 6)
        .task(id: pictures.map(\.file.url)) {
            // Older attachments can lack dimensions until their first display.
            guard pictures.count > 1 else { return }
            for picture in pictures where picture.file.width <= 0 || picture.file.height <= 0 {
                guard !Task.isCancelled else { return }
                if let url = picture.file.url, measured[url] == nil,
                   let image = await Thumbnails.image(url, video: false), image.size.height > 0 {
                    measured[url] = image.size.width / image.size.height
                }
            }
        }
    }

    private func gallery(_ pictures: [Picture]) -> some View {
        let height: CGFloat = pictures[0].ratio < 1 ? 320 : 240
        return ScrollView(.horizontal, showsIndicators: false) {
            LazyHStack(spacing: 8) {
                ForEach(pictures.indices, id: \.self) { i in
                    let picture = pictures[i]
                    MediaTile(attachment: picture.file, all: post.attachments, radius: 10, caption: picture.caption)
                        .frame(width: height * picture.ratio, height: height)
                }
            }
        }
        .bleeding(bleed)
        .frame(height: height)
    }

    private func collage(_ pictures: [Picture]) -> some View {
        var lines: [[Picture]] = []
        var start = 0
        while start < pictures.count {
            let count = rows[min(lines.count, rows.count - 1)]
            lines.append(Array(pictures[start...].prefix(count)))
            start += count
        }
        return VStack(spacing: 6) {
            ForEach(lines.indices, id: \.self) { row in
                let line = lines[row]
                let ratio = line.map(\.ratio).reduce(0, +)
                Color.clear
                    .aspectRatio(line.count == 1 ? max(1.2, ratio) : ratio, contentMode: .fit)
                    .overlay {
                        GeometryReader { proxy in
                            let width = max(0, proxy.size.width - CGFloat(line.count - 1) * 6)
                            HStack(spacing: 6) {
                                ForEach(line.indices, id: \.self) { i in
                                    let picture = line[i]
                                    MediaTile(attachment: picture.file, all: post.attachments, radius: 0, caption: picture.caption)
                                        .frame(width: width * picture.ratio / ratio, height: proxy.size.height)
                                }
                            }
                        }
                    }
            }
        }
        .clipShape(.rect(cornerRadius: 14))
    }
}
