import AVFoundation
import ImageIO
import SwiftUI
import ToriKit

/// Loose pictures: one keeps its own shape; several sit side by side at one
/// height, in a strip that scrolls. Videos and files follow.
struct AttachmentsView: View {
    let post: Post
    let hidden: Set<String>
    @Environment(Navigator.self) private var navigator
    @Environment(MediaGallery.self) private var gallery: MediaGallery?
    @Environment(\.stripBleed) private var bleed

    /// In the order they show, for swiping between them.
    private var ordered: [Attachment] {
        post.attachments.filter { $0.kind == .image } + post.attachments.filter { $0.kind != .image }
    }

    /// How tall a picture on its own may be.
    private static let maxHeight: CGFloat = 400

    var body: some View {
        let shown = post.attachments.filter { !hidden.contains($0.id) }
        let images = shown.filter { $0.kind == .image && $0.url != nil }
        if images.count == 1, let image = images.first {
            single(image)
        } else if !images.isEmpty {
            strip(images)
        }
        ForEach(shown.filter { $0.kind != .image }) { attachment in
            if attachment.isVideo, let ratio = attachment.ratio {
                tile(attachment, ratio: ratio, maxHeight: 340)
            } else if attachment.isVideo {
                // Its shape is known once its first frame is read.
                MediaTile(attachment: attachment, all: ordered, natural: true)
                    .frame(maxWidth: 460, maxHeight: 340, alignment: .leading)
            } else if attachment.kind == .text {
                PastedText(attachment: attachment)
            } else {
                FileChip(attachment: attachment) { navigator.show(attachment, in: post.attachments) }
            }
        }
    }

    /// A very long or wide picture is cropped, rather than shown as a sliver.
    private func single(_ image: Attachment) -> some View {
        tile(image, ratio: min(max(image.ratio ?? 1.5, 0.6), 3), maxHeight: Self.maxHeight)
    }

    private func tile(_ attachment: Attachment, ratio: CGFloat, maxHeight: CGFloat) -> some View {
        // The shape comes from the ratio alone, not from what is loaded.
        Color.clear
            .aspectRatio(ratio, contentMode: .fit)
            .overlay { MediaTile(attachment: attachment, all: ordered) }
            .frame(maxWidth: min(460, maxHeight * ratio))
            .frame(maxWidth: .infinity, alignment: .leading)
            // A list first lays its rows out at a guessed height: squeezed
            // into that, the picture was a dot, and the text above it moved
            // once the row had its real height.
            .fixedSize(horizontal: false, vertical: true)
    }

    private func strip(_ images: [Attachment]) -> some View {
        let height: CGFloat = (images[0].ratio ?? 1.5) > 1 ? 192 : 256
        return ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(spacing: 8) {
                    ForEach(images) { image in
                        MediaTile(attachment: image, all: ordered)
                            .frame(width: height * min(max(image.ratio ?? 1.5, 0.5), 2), height: height)
                    }
                }
                .scrollTargetLayout()
            }
            .bleeding(bleed)
            .frame(height: height)
            .scrollTargetBehavior(.viewAligned)
            // Keep the picture being viewed in sight, so closing the viewer
            // lands on it.
            .onChange(of: gallery?.viewing) { before, id in
                if before != nil, let id { proxy.scrollTo(id, anchor: .center) }
            }
        }
    }
}

extension Attachment {
    private nonisolated(unsafe) static let ratios = NSCache<NSURL, NSNumber>()

    /// The picture's width over its height, so its place is held while it
    /// loads. Pictures added on this device don't have it in the library:
    /// it is read from the start of the file, once.
    var ratio: CGFloat? {
        if width > 0 && height > 0 { return CGFloat(width) / CGFloat(height) }
        guard kind == .image, let url else { return nil }
        if let known = Self.ratios.object(forKey: url as NSURL) { return known.doubleValue > 0 ? known.doubleValue : nil }
        var ratio = 0.0
        if let source = CGImageSourceCreateWithURL(url as CFURL, nil),
           let info = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
           let width = info[kCGImagePropertyPixelWidth] as? Double, let height = info[kCGImagePropertyPixelHeight] as? Double,
           width > 0, height > 0 {
            // Taken with the phone on its side.
            let turned = (info[kCGImagePropertyOrientation] as? Int ?? 1) >= 5
            ratio = turned ? height / width : width / height
        } else if !FileManager.default.fileExists(atPath: url.path) {
            // Still on its way from iCloud: look again next time.
            return nil
        }
        Self.ratios.setObject(ratio as NSNumber, forKey: url as NSURL)
        return ratio > 0 ? ratio : nil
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
    @Environment(MediaGallery.self) private var gallery: MediaGallery?

    var body: some View {
        if let url = attachment.url {
            Button {
                if attachment.kind == .image || attachment.isVideo, gallery?.open(attachment, in: all) == true { return }
                navigator.show(attachment, in: all)
            } label: {
                Thumbnail(url: url, video: attachment.isVideo, natural: natural, ratio: attachment.ratio)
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
            .opacity(gallery?.viewing == attachment.id ? 0 : 1)
            .background {
                if attachment.kind == .image || attachment.isVideo, let gallery {
                    ThumbnailAnchor(id: attachment.id, radius: radius, gallery: gallery)
                }
            }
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
    /// Whether the picture had to be loaded, and so fades in.
    @State private var fades = false

    var body: some View {
        Group {
            if let image = image ?? Thumbnails.cached(url) {
                Group {
                    if natural {
                        Image(uiImage: image)
                            .resizable()
                            .aspectRatio(contentMode: .fit)
                    } else {
                        Color.clear.overlay {
                            Image(uiImage: image).resizable().scaledToFill()
                        }
                    }
                }
                .modifier(FadeIn(enabled: fades))
            } else if natural {
                Rectangle()
                    .fill(.fill.tertiary)
                    .aspectRatio(ratio ?? (video ? 16 / 9 : 1.5), contentMode: .fit)
            } else {
                Rectangle().fill(.fill.tertiary)
            }
        }
        .task(id: url) {
            guard Thumbnails.cached(url) == nil else { return image = Thumbnails.cached(url) }
            let loaded = await Thumbnails.image(url, video: video)
            fades = true
            image = loaded
        }
    }
}

/// Fades a picture in over its placeholder. Only the opacity is animated:
/// `withAnimation` would also catch the list as it settles the heights of its
/// rows, and slide their text into place.
private struct FadeIn: ViewModifier {
    @State private var visible: Bool

    init(enabled: Bool) { _visible = State(initialValue: !enabled) }

    func body(content: Content) -> some View {
        content
            .animation(.easeOut(duration: 0.2)) { $0.opacity(visible ? 1 : 0) }
            .background {
                Rectangle()
                    .fill(.fill.tertiary)
                    .animation(.easeOut(duration: 0.2)) { $0.opacity(visible ? 0 : 1) }
            }
            .onAppear { visible = true }
    }
}

@MainActor
enum Thumbnails {
    private static let cache = NSCache<NSURL, UIImage>()
    /// Pictures still on screen though the cache has let them go: the viewer
    /// needs the one it opens from.
    private static let live = NSMapTable<NSURL, UIImage>.strongToWeakObjects()

    static func cached(_ url: URL) -> UIImage? {
        cache.object(forKey: url as NSURL) ?? live.object(forKey: url as NSURL)
    }

    static func image(_ url: URL, video: Bool, maxPixel: CGFloat = 1200) async -> UIImage? {
        if let cached = cached(url) { return cached }
        let image: UIImage? = await Task.detached(priority: .userInitiated) {
            video ? await frame(url, maxPixel: maxPixel) : decode(url, maxPixel: maxPixel)
        }.value
        if let image {
            cache.setObject(image, forKey: url as NSURL)
            live.setObject(image, forKey: url as NSURL)
        }
        return image
    }

    /// A video's first frame.
    nonisolated static func frame(_ url: URL, maxPixel: CGFloat) async -> UIImage? {
        let generator = AVAssetImageGenerator(asset: AVURLAsset(url: url))
        generator.appliesPreferredTrackTransform = true
        generator.maximumSize = CGSize(width: maxPixel, height: maxPixel)
        return (try? await generator.image(at: .zero)).map { UIImage(cgImage: $0.image) }
    }

    nonisolated static func decode(_ url: URL, maxPixel: CGFloat) -> UIImage? {
        CGImageSourceCreateWithURL(url as CFURL, nil).flatMap { decode($0, maxPixel: maxPixel) }
    }

    nonisolated static func decode(_ data: Data, maxPixel: CGFloat) -> UIImage? {
        CGImageSourceCreateWithData(data as CFData, nil).flatMap { decode($0, maxPixel: maxPixel) }
    }

    /// Whether the file is an animation, such as a GIF.
    nonisolated static func moves(_ url: URL) -> Bool {
        guard let source = CGImageSourceCreateWithURL(url as CFURL, nil), CGImageSourceGetCount(source) > 1 else { return false }
        return ["com.compuserve.gif", "public.png"].contains(CGImageSourceGetType(source) as String?)
    }

    private nonisolated static func decode(_ source: CGImageSource, maxPixel: CGFloat) -> UIImage? {
        CGImageSourceCreateThumbnailAtIndex(source, 0, [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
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
    @Environment(MediaGallery.self) private var viewer: MediaGallery?
    @Environment(\.stripBleed) private var bleed

    private struct Picture {
        let file: Attachment
        let caption: String
        let ratio: CGFloat
    }

    var body: some View {
        let pictures = refs.compactMap { ref -> Picture? in
            guard let a = post.attachments.first(where: { $0.id == ref.id && $0.kind == .image }), a.url != nil else { return nil }
            return Picture(file: a, caption: ref.caption, ratio: a.ratio ?? 1.5)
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
    }

    private func gallery(_ pictures: [Picture]) -> some View {
        let height: CGFloat = pictures[0].ratio < 1 ? 320 : 240
        return ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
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
            .onChange(of: viewer?.viewing) { before, id in
                if before != nil, let id, let i = pictures.firstIndex(where: { $0.file.id == id }) { proxy.scrollTo(i, anchor: .center) }
            }
        }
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
