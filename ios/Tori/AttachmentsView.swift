import AVFoundation
import ImageIO
import SwiftUI
import ToriKit

/// A post's pictures, videos, files and pasted texts, but those `hidden`
/// (placed in an article's text).
struct AttachmentsView: View {
    let post: Post
    let hidden: Set<String>
    @Environment(Navigator.self) private var navigator

    var body: some View {
        let shown = post.attachments.filter { !hidden.contains($0.id) }
        let media = shown.filter { $0.kind == .image || $0.isVideo }
        let others = shown.filter { $0.kind != .image && !$0.isVideo }
        if !media.isEmpty {
            MediaGrid(attachments: media, all: post.attachments)
        }
        ForEach(others) { a in
            if a.kind == .text {
                PastedText(attachment: a)
            } else {
                FileChip(attachment: a) { navigator.show(a, in: post.attachments) }
            }
        }
    }
}

/// One picture at its shape, or a grid of square ones.
struct MediaGrid: View {
    let attachments: [Attachment]
    let all: [Attachment]
    var caption = ""
    @Environment(Navigator.self) private var navigator

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if attachments.count == 1, let a = attachments.first {
                tile(a, single: true)
            } else {
                let columns = Array(repeating: GridItem(.flexible(), spacing: 4), count: attachments.count == 2 || attachments.count == 4 ? 2 : 3)
                LazyVGrid(columns: columns, spacing: 4) {
                    ForEach(attachments) { a in
                        Color.clear
                            .aspectRatio(1, contentMode: .fit)
                            .overlay { tile(a, single: false) }
                            .clipShape(.rect(cornerRadius: 6))
                    }
                }
                .clipShape(.rect(cornerRadius: 12))
            }
            if !caption.isEmpty {
                Text(caption)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private func tile(_ a: Attachment, single: Bool) -> some View {
        Button {
            navigator.show(a, in: all)
        } label: {
            if let url = a.url {
                Thumbnail(url: url, video: a.isVideo, natural: single)
                    .overlay {
                        if a.isVideo {
                            Image(systemName: "play.fill")
                                .font(.title2)
                                .foregroundStyle(.white)
                                .padding(14)
                                .background(.ultraThinMaterial, in: .circle)
                        }
                    }
            }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(a.name)
    }
}

/// A picture or a video's first frame, read at the size it shows.
struct Thumbnail: View {
    let url: URL
    let video: Bool
    var natural = false
    @State private var image: UIImage?

    var body: some View {
        Group {
            if let image {
                if natural {
                    Image(uiImage: image)
                        .resizable()
                        .aspectRatio(contentMode: .fit)
                        .frame(maxHeight: 420, alignment: .leading)
                        .clipShape(.rect(cornerRadius: 12))
                } else {
                    Image(uiImage: image)
                        .resizable()
                        .scaledToFill()
                }
            } else {
                Rectangle()
                    .fill(.fill.tertiary)
                    .frame(height: natural ? 200 : nil)
                    .clipShape(.rect(cornerRadius: natural ? 12 : 0))
            }
        }
        .task(id: url) { image = await Thumbnails.image(url, video: video) }
    }
}

enum Thumbnails {
    nonisolated(unsafe) private static let cache = NSCache<NSURL, UIImage>()

    static func image(_ url: URL, video: Bool, maxPixel: CGFloat = 1200) async -> UIImage? {
        if let cached = cache.object(forKey: url as NSURL) { return cached }
        let image: UIImage? = await Task.detached(priority: .userInitiated) {
            if video {
                let generator = AVAssetImageGenerator(asset: AVURLAsset(url: url))
                generator.appliesPreferredTrackTransform = true
                generator.maximumSize = CGSize(width: maxPixel, height: maxPixel)
                return (try? await generator.image(at: .zero)).map { UIImage(cgImage: $0.image) }
            }
            guard let source = CGImageSourceCreateWithURL(url as CFURL, nil),
                  let cg = CGImageSourceCreateThumbnailAtIndex(source, 0, [
                      kCGImageSourceCreateThumbnailFromImageAlways: true,
                      kCGImageSourceCreateThumbnailWithTransform: true,
                      kCGImageSourceThumbnailMaxPixelSize: maxPixel,
                  ] as CFDictionary) else { return nil }
            return UIImage(cgImage: cg)
        }.value
        if let image { cache.setObject(image, forKey: url as NSURL) }
        return image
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

/// Pictures and videos an article's text places, with their caption.
struct PlacedMedia: View {
    let post: Post
    let ids: [String]
    let caption: String

    var body: some View {
        let found = ids.compactMap { id in post.attachments.first { $0.id == id } }
        if !found.isEmpty {
            MediaGrid(attachments: found, all: post.attachments, caption: caption)
                .padding(.vertical, 4)
        }
    }
}
