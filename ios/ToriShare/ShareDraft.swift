import QuickLookThumbnailing
import SwiftUI
import ToriKit
import UniformTypeIdentifiers

/// The post being made of what another app shared: text and links go in its
/// text, everything else is attached.
@MainActor @Observable
final class ShareDraft {
    struct File: Identifiable {
        let id = UUID()
        let name: String
        let url: URL
        var preview: UIImage?
    }

    var text = ""
    var files: [File] = []
    var loading = true
    var failure: String?

    /// Copies of the shared files, until the post is made.
    @ObservationIgnored private let folder = FileManager.default.temporaryDirectory
        .appendingPathComponent("Share-" + UUID().uuidString, isDirectory: true)

    func load(_ items: [NSExtensionItem]) async {
        var texts: [String] = []
        for item in items {
            var found: [String] = []
            for provider in item.attachments ?? [] {
                do {
                    switch try await read(provider) {
                    case .text(let text): found.append(text)
                    case .file(let name, let url): try await attach(name, url)
                    }
                } catch {
                    failure = error.localizedDescription
                }
            }
            // A page's title, or the text that goes with a photo.
            let caption = item.attributedContentText?.string ?? ""
            if !found.contains(where: { $0.contains(caption) }) { found.insert(caption, at: 0) }
            texts += found
        }
        var parts: [String] = []
        for text in texts.map({ $0.trimmingCharacters(in: .whitespacesAndNewlines) }) where !text.isEmpty {
            // Apps often share a link both by itself and inside a text.
            if parts.contains(where: { $0.contains(text) }) { continue }
            parts.removeAll { text.contains($0) }
            parts.append(text)
        }
        let shared = parts.joined(separator: "\n")
        // Keep anything typed while a big file was loading.
        text = text.isEmpty ? shared : shared.isEmpty ? text : text + "\n" + shared
        loading = false
    }

    /// Leaves the post for the app, which adds it when it is next open.
    func post() -> Bool {
        do {
            guard let inbox = ShareInbox.standard() else { throw ToriError("This build of Tori isn’t set up for sharing.") }
            try inbox.add(body: text, files: files.map { ($0.name, $0.url) })
            CFNotificationCenterPostNotification(CFNotificationCenterGetDarwinNotifyCenter(),
                                                 CFNotificationName(ShareInbox.notification as CFString), nil, nil, true)
            return true
        } catch {
            failure = error.localizedDescription
            return false
        }
    }

    func discard() { try? FileManager.default.removeItem(at: folder) }

    private func attach(_ name: String, _ url: URL) async throws {
        let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        guard size <= Limits.upload else {
            try? FileManager.default.removeItem(at: url)
            throw ToriError("“\(name)” is larger than \(Limits.upload >> 20) MB.")
        }
        let request = QLThumbnailGenerator.Request(fileAt: url, size: CGSize(width: 72, height: 72), scale: 3, representationTypes: .thumbnail)
        let preview = try? await QLThumbnailGenerator.shared.generateBestRepresentation(for: request).uiImage
        files.append(File(name: name, url: url, preview: preview))
    }

    // MARK: Reading what was shared

    private enum Content {
        case text(String)
        case file(name: String, url: URL)
    }

    private func read(_ provider: NSItemProvider) async throws -> Content {
        let media = [UTType.image, .movie, .audio].contains { provider.hasItemConformingToTypeIdentifier($0.identifier) }
        // A text file is a file; only loose text and links go in the post.
        if !media && !provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
            for type in [UTType.url, .plainText] where provider.hasItemConformingToTypeIdentifier(type.identifier) {
                if let text = try await text(provider, type), !text.isEmpty { return .text(text) }
            }
        }
        return try await file(provider)
    }

    /// Text or a link, in any of the forms apps share them; nil when it is
    /// something else. `loadObject` refuses some of these.
    private func text(_ provider: NSItemProvider, _ type: UTType) async throws -> String? {
        try await withCheckedThrowingContinuation { continuation in
            provider.loadItem(forTypeIdentifier: type.identifier) { item, error in
                continuation.resume(with: Result {
                    switch item {
                    case let url as URL where url.isFileURL: return try String(contentsOf: url, encoding: .utf8)
                    case let url as URL: return url.absoluteString
                    case let text as String: return text
                    case let text as NSAttributedString: return text.string
                    case let data as Data where type == .url: return URL(dataRepresentation: data, relativeTo: nil)?.absoluteString
                    case let data as Data: return String(data: data, encoding: .utf8)
                    default:
                        if let error { throw error }
                        return nil
                    }
                })
            }
        }
    }

    /// Copies a file or picture into the draft's folder.
    private func file(_ provider: NSItemProvider) async throws -> Content {
        let folder = folder.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let types = provider.registeredTypeIdentifiers.compactMap { UTType($0) }
        let type = types.first { $0.conforms(to: .data) && !$0.conforms(to: .url) }
        let suggested = provider.suggestedName

        func name(_ original: String) -> String {
            guard let suggested, !suggested.isEmpty else { return original }
            let ext = (original as NSString).pathExtension
            return ext.isEmpty || (suggested as NSString).pathExtension.lowercased() == ext.lowercased() ? suggested : suggested + "." + ext
        }

        // Without an extension it's a picture in memory, not a file's content.
        if let type, type.preferredFilenameExtension != nil || !type.conforms(to: .image), let copied: Content = try? await withCheckedThrowingContinuation({ continuation in
            _ = provider.loadFileRepresentation(forTypeIdentifier: type.identifier) { url, error in
                // The file is gone once this returns.
                continuation.resume(with: Result {
                    guard let url else { throw error ?? CocoaError(.fileReadUnknown) }
                    let target = folder.appendingPathComponent(url.lastPathComponent)
                    try FileManager.default.copyItem(at: url, to: target)
                    return .file(name: name(url.lastPathComponent), url: target)
                })
            }
        }) {
            return copied
        }

        // Some apps, and the screenshot editor, share a file's URL or a
        // picture in memory instead.
        let identifier = provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier)
            ? UTType.fileURL.identifier : (type ?? .image).identifier
        return try await withCheckedThrowingContinuation { continuation in
            provider.loadItem(forTypeIdentifier: identifier) { item, error in
                continuation.resume(with: Result {
                    let url = item as? URL ?? (identifier == UTType.fileURL.identifier ? (item as? Data).flatMap { URL(dataRepresentation: $0, relativeTo: nil) } : nil)
                    if let url, url.isFileURL {
                        let target = folder.appendingPathComponent(url.lastPathComponent)
                        try FileManager.default.copyItem(at: url, to: target)
                        return .file(name: name(url.lastPathComponent), url: target)
                    }
                    let picture = item as? UIImage
                    guard let data = picture?.pngData() ?? item as? Data else {
                        throw error ?? ToriError("Tori can’t read what this app shared.")
                    }
                    let ext = (picture == nil ? type : .png)?.preferredFilenameExtension
                    let file = (picture == nil ? "File" : "Photo") + (ext.map { "." + $0 } ?? "")
                    let target = folder.appendingPathComponent(file)
                    try data.write(to: target)
                    return .file(name: name(file), url: target)
                })
            }
        }
    }
}
