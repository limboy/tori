import PhotosUI
import QuickLook
import SwiftUI
import ToriKit
import UniformTypeIdentifiers

/// Writes a post or an article, or edits one.
struct ComposeView: View {
    let draft: Draft
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @Environment(\.dismiss) private var dismiss
    private let initialTags: [String]
    @State private var title: String
    @State private var text: String
    @State private var article: Bool
    @State private var selectedTags: [String]
    @State private var pickingTags = false
    @State private var attachments: ComposerAttachments
    @State private var confirmDiscard = false
    @State private var confirmDraft = false
    @State private var failure: String?
    @State private var selection: TextSelection?
    @FocusState private var field: Field?

    enum Field { case title, text }

    init(draft: Draft) {
        self.draft = draft
        switch draft.mode {
        case .new(let tagID):
            // What was being written goes on, with the tag it's opened from.
            let saved = DraftStore.newPost.load()
            var tags = saved?.tags ?? []
            if let tagID, !tags.contains(tagID) { tags.append(tagID) }
            initialTags = tags
            _title = State(initialValue: "")
            _text = State(initialValue: saved?.text ?? "")
            _article = State(initialValue: false)
            _selectedTags = State(initialValue: tags)
            _attachments = State(initialValue: ComposerAttachments())
        case .edit(let post):
            initialTags = post.tags
            _title = State(initialValue: post.title)
            _text = State(initialValue: post.body)
            _article = State(initialValue: post.isArticle)
            _selectedTags = State(initialValue: post.tags)
            _attachments = State(initialValue: ComposerAttachments(kept: post.attachments))
        }
    }

    private var navigationTitle: LocalizedStringKey {
        switch draft.mode {
        case .new: "New Post"
        case .edit(let post): post.isArticle ? "Edit Article" : "Edit Post"
        }
    }

    private var isNew: Bool {
        if case .new = draft.mode { return true }
        return false
    }

    private var trimmed: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var limit: Int { article ? Limits.articleBody : Limits.body }

    private var canPost: Bool {
        !attachments.loading && trimmed.count <= limit &&
            (article ? !title.trimmingCharacters(in: .whitespaces).isEmpty : !trimmed.isEmpty || !attachments.isEmpty)
    }

    /// Whether closing would lose something. A new post's text is kept as a
    /// draft; its attachments aren't.
    private var dirty: Bool {
        if case .edit(let post) = draft.mode {
            return text != post.body || title != post.title || selectedTags != initialTags ||
                attachments.kept.count != post.attachments.count || !attachments.added.isEmpty
        }
        return !attachments.added.isEmpty
    }

    private func cancel() {
        if isNew && !trimmed.isEmpty {
            confirmDraft = true
        } else if dirty {
            confirmDiscard = true
        } else {
            dismiss()
        }
    }

    private func saveDraft() {
        if isNew { DraftStore.newPost.save(text, tags: selectedTags) }
    }

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 0) {
                if article {
                    TextField("Title", text: $title, axis: .vertical)
                        .font(model.postFont(scale: 2, weight: .bold))
                        .focused($field, equals: .title)
                        .submitLabel(.next)
                        .onSubmit { field = .text }
                        .padding(.horizontal)
                        .padding(.top, 12)
                }
                ZStack(alignment: .topLeading) {
                    if text.isEmpty {
                        Text(placeholder)
                            .foregroundStyle(.tertiary)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 8)
                            .allowsHitTesting(false)
                    }
                    TextEditor(text: $text, selection: $selection)
                        .focused($field, equals: .text)
                        .scrollContentBackground(.hidden)
                        .scrollDismissesKeyboard(.interactively)
                        .lineSpacing(model.scaledSpacing(3))
                }
                .font(article ? model.postFont(offset: 2) : model.postFont())
                .padding(.horizontal, 11)
                if let hash = InlineHashTagBar.activeMatch(in: text, selection: selection) {
                    InlineHashTagBar(match: hash, selected: selectedTags) { tag in
                        applyHash(hash, tagID: tag.id)
                    } onCreate: { name in
                        createAndApplyHash(hash, name: name)
                    }
                }
                TagChipBar(selected: $selectedTags, showAddButton: false)
                AttachmentStrip(draft: attachments, editing: Binding(get: { field != nil }, set: { field = $0 ? .text : nil }))
                    .barBackdrop(!attachments.isEmpty)
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if field != nil {
                    composerToolbar
                }
            }
            .navigationTitle(navigationTitle)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
            .sheet(isPresented: $pickingTags, onDismiss: { field = .text }) {
                TagPickerSheet(selected: $selectedTags)
            }
            .onChange(of: model.revision) {
                selectedTags.removeAll { model.tagsByID[$0] == nil }
            }
            .onChange(of: text) { old, new in
                if let continued = ListContinuation.apply(old: old, new: new) { insert(continued) }
                saveDraft()
            }
            .onChange(of: selectedTags) { saveDraft() }
            .alert("Discard this \(article ? "article" : "post")?", isPresented: $confirmDiscard) {
                Button("Discard Changes", role: .destructive) { dismiss() }
                Button("Keep Editing", role: .cancel) {}
            }
            .alert("Couldn’t Post", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(failure ?? "")
            }
        }
        .interactiveDismissDisabled(dirty)
        .onAppear { field = article && title.isEmpty ? .title : .text }
    }

    private var placeholder: LocalizedStringKey {
        article ? "Write your article. Markdown works: # headings, **bold**, - [ ] tasks." : "What’s on your mind?"
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            Button("Cancel", action: cancel)
                .keyboardShortcut(.cancelAction)
                .confirmationDialog("Keep This Draft?", isPresented: $confirmDraft) {
                    Button("Save Draft") { dismiss() }
                    Button("Delete Draft", role: .destructive) {
                        DraftStore.newPost.clear()
                        dismiss()
                    }
                } message: {
                    if !attachments.added.isEmpty { Text("Attachments aren’t kept with a draft.") }
                }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button(isNew ? "Post" : "Save", action: submit)
                .buttonStyle(.glassProminent)
                .keyboardShortcut(.return)
                .disabled(!canPost)
        }
    }

    /// A flat bar across the top of the keyboard, going on behind its round
    /// corners.
    private var composerToolbar: some View {
        HStack(spacing: 0) {
            toolbarButton("Photos", "photo.on.rectangle") { attachments.pickingPhotos = true }
                .disabled(attachments.loading)
            toolbarButton("Attach File", "paperclip") { attachments.importing = true }
            toolbarButton("Add Task", "checklist") {
                insert(ListContinuation.addTask(to: text))
            }
            Spacer(minLength: 8)
            if attachments.loading {
                ProgressView()
                    .frame(width: 36, height: 50)
            } else if trimmed.count > limit - 500 {
                Text("\(limit - trimmed.count)")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(trimmed.count > limit ? .red : .secondary)
                    .padding(.trailing, 4)
            }
            toolbarButton("Tags", "number") { pickingTags = true }
        }
        .padding(.horizontal, 6)
        .frame(height: 50)
        // With attachments, theirs is already behind the bar.
        .barBackdrop(attachments.isEmpty)
    }

    private func toolbarButton(_ title: String, _ systemImage: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: systemImage)
                .font(.system(size: 20))
                .frame(width: 47, height: 50)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(title)
    }

    /// Replaces the text and puts the cursor at its end.
    private func insert(_ next: String) {
        text = next
        selection = TextSelection(insertionPoint: next.endIndex)
    }

    private func applyHash(_ match: InlineHashTagBar.Match, tagID: String) {
        let updated = InlineHashTagBar.removing(match, in: text)
        text = updated.text
        selection = TextSelection(insertionPoint: updated.cursor)
        if !selectedTags.contains(tagID) {
            selectedTags.append(tagID)
        }
        field = .text
    }

    private func createAndApplyHash(_ match: InlineHashTagBar.Match, name: String) {
        do {
            let created = try model.store.createTag(TagInput(
                name: name,
                icon: TagLimits.defaultIcon,
                color: TagLimits.colors[model.tags.count % TagLimits.colors.count]
            ))
            applyHash(match, tagID: created.id)
        } catch {
            failure = error.localizedDescription
        }
    }

    private func submit() {
        let store = model.store
        do {
            switch draft.mode {
            case .new:
                try store.create(title: article ? title : "", body: text, tags: selectedTags, attachments: attachments.added)
                DraftStore.newPost.clear()
                // Show the new post, as the Mac does.
                if navigator.range?.contains(Date()) == false { navigator.range = nil }
            case .edit(let post):
                try store.update(post.id, title: title, body: text, keep: attachments.kept.map(\.id), add: attachments.added, tags: selectedTags)
            }
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// Shared by the post editor and the inline thread composer.
@MainActor @Observable
final class ComposerAttachments {
    var kept: [Attachment]
    var added: [NewAttachment] = [] {
        didSet {
            for a in oldValue where !added.contains(where: { $0.id == a.id }) { files.remove(a) }
        }
    }
    @ObservationIgnored let files = UnsavedFiles()
    var pickingPhotos = false
    var importing = false
    var loading = false

    init(kept: [Attachment] = []) { self.kept = kept }

    var isEmpty: Bool { kept.isEmpty && added.isEmpty }
}

/// Files with what is attached but not saved yet: videos and the viewers read
/// from files only. They go when the attachment or the composer does.
final class UnsavedFiles: Sendable {
    private let folder = FileManager.default.temporaryDirectory.appendingPathComponent("composing-" + UUID().uuidString)

    deinit { try? FileManager.default.removeItem(at: folder) }

    private func directory(_ a: NewAttachment) -> URL { folder.appendingPathComponent(a.id.uuidString) }

    /// Its name is what the viewer shows; its extension tells the kind.
    func url(_ a: NewAttachment) -> URL {
        var name = a.name.replacingOccurrences(of: "/", with: "-")
        if (name as NSString).pathExtension.isEmpty, let ext = UTType(mimeType: a.mime)?.preferredFilenameExtension { name += "." + ext }
        return directory(a).appendingPathComponent(name)
    }

    /// Writes the file, unless it's there.
    func write(_ a: NewAttachment) async throws -> URL {
        let url = url(a), directory = directory(a)
        try await Task.detached(priority: .userInitiated) {
            guard !FileManager.default.fileExists(atPath: url.path) else { return }
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            try a.data.write(to: url, options: .atomic)
        }.value
        return url
    }

    func remove(_ a: NewAttachment) { try? FileManager.default.removeItem(at: directory(a)) }
}

struct AttachmentButtons: View {
    let draft: ComposerAttachments
    let addTask: () -> Void

    var body: some View {
        Button { draft.pickingPhotos = true } label: {
            Label("Photos", systemImage: "photo.on.rectangle")
        }
        .disabled(draft.loading)
        Button { draft.importing = true } label: {
            Label("Attach File", systemImage: "paperclip")
        }
        Button(action: addTask) {
            Label("Add Task", systemImage: "checklist")
        }
    }
}

extension View {
    /// The gray behind attachments and the bar over the keyboard, down to the
    /// bottom of the screen: the keyboard's corners are round, so it has to go
    /// on behind them.
    func barBackdrop(_ visible: Bool) -> some View {
        background {
            if visible {
                Rectangle().fill(.bar).ignoresSafeArea(.all, edges: .bottom)
            }
        }
    }
}

struct AttachmentStrip: View {
    @Bindable var draft: ComposerAttachments
    /// Whether the text has the keyboard. Viewing an attachment takes it, and
    /// closing the viewer gives it back.
    @Binding var editing: Bool
    @State private var wasEditing = false
    @State private var gallery = MediaGallery()
    @State private var preview: URL?
    @State private var previewItems: [URL] = []
    @State private var photos: [PhotosPickerItem] = []
    @State private var failure: String?

    var body: some View {
        VStack(spacing: 0) {
            if !draft.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(draft.kept) { a in
                            chip(id: a.id, name: a.name) {
                                if let url = a.url, a.isVideo || a.kind == .image {
                                    Thumbnail(url: url, video: a.isVideo)
                                        .overlay { if a.isVideo { PlayMark() } }
                                } else {
                                    FileLabel(name: a.name)
                                }
                            } remove: {
                                draft.kept.removeAll { $0.id == a.id }
                            }
                        }
                        ForEach(draft.added) { a in
                            chip(id: a.id.uuidString, name: a.name) {
                                if a.isVideo || a.mime.hasPrefix("image/") {
                                    AddedThumbnail(attachment: a, files: draft.files)
                                } else {
                                    FileLabel(name: a.name)
                                }
                            } remove: {
                                draft.added.removeAll { $0.id == a.id }
                            }
                        }
                    }
                    .padding(.horizontal)
                    .padding(.vertical, 10)
                }
            }
        }
        .photosPicker(isPresented: $draft.pickingPhotos, selection: $photos, maxSelectionCount: 10,
                      matching: .any(of: [.images, .videos]))
        .fileImporter(isPresented: $draft.importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            do { importFiles(try result.get()) } catch { failure = error.localizedDescription }
        }
        .quickLookPreview($preview, in: previewItems)
        .onChange(of: preview) { _, new in
            if new == nil { viewed() }
        }
        .onChange(of: gallery.viewing) { _, new in
            if new == nil { viewed() }
        }
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            draft.loading = true
            Task { await importPhotos(items) }
        }
        .alert("Couldn’t Attach", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(failure ?? "")
        }
    }

    private func chip(id: String, name: String, @ViewBuilder content: () -> some View, remove: @escaping () -> Void) -> some View {
        ZStack(alignment: .topTrailing) {
            Button { Task { await view(id) } } label: {
                content()
                    .frame(width: 72, height: 72)
                    .background(.fill.tertiary)
                    .clipShape(.rect(cornerRadius: 10))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .opacity(gallery.viewing == id ? 0 : 1)
            .background { ThumbnailAnchor(id: id, radius: 10, gallery: gallery) }
            .accessibilityLabel(name)
            Button(action: { withAnimation(.snappy) { remove() } }) {
                Image(systemName: "xmark.circle.fill")
                    .symbolRenderingMode(.palette)
                    .foregroundStyle(.white, .black.opacity(0.6))
                    .font(.title3)
            }
            .offset(x: 6, y: -6)
            .accessibilityLabel("Remove \(name)")
        }
    }

    /// Opens an attachment as a post does: pictures and videos zoom out of
    /// their thumbnails, files open in Quick Look.
    private func view(_ id: String) async {
        guard preview == nil, gallery.viewing == nil else { return }
        var items = draft.kept.filter { $0.url != nil }
        for a in draft.added {
            do {
                items.append(a.unsaved(at: try await draft.files.write(a)))
            } catch where a.id.uuidString == id {
                return failure = error.localizedDescription
            } catch {}
        }
        guard let item = items.first(where: { $0.id == id }) else { return }
        wasEditing = editing
        if item.kind == .image || item.isVideo, gallery.open(item, in: items) { return }
        previewItems = items.compactMap(\.url)
        preview = item.url
    }

    private func viewed() {
        if wasEditing { editing = true }
        wasEditing = false
    }

    private func importFiles(_ urls: [URL]) {
        for url in urls {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            do {
                // Before a huge file is read into memory.
                if let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize { try check(size, name: url.lastPathComponent) }
                let data = try Data(contentsOf: url)
                try add(NewAttachment(name: url.lastPathComponent, mime: NewAttachment.mime(forName: url.lastPathComponent), data: data))
            } catch {
                failure = error.localizedDescription
            }
        }
    }

    private func importPhotos(_ items: [PhotosPickerItem]) async {
        defer { draft.loading = false }
        for item in items {
            do {
                if item.supportedContentTypes.contains(where: { $0.conforms(to: .movie) }),
                   let movie = try await item.loadTransferable(type: Movie.self) {
                    defer { try? FileManager.default.removeItem(at: movie.url) }
                    let name = movie.url.lastPathComponent.components(separatedBy: "--").last ?? "Video.mov"
                    try add(NewAttachment(name: name, mime: NewAttachment.mime(forName: name), data: try Data(contentsOf: movie.url)))
                } else if let data = try await item.loadTransferable(type: Data.self) {
                    try add(.photo(data, type: item.supportedContentTypes.first))
                }
            } catch {
                failure = error.localizedDescription
            }
        }
    }

    private func add(_ a: NewAttachment) throws {
        try check(a.data.count, name: a.name)
        withAnimation(.snappy) { draft.added.append(a) }
    }

    private func check(_ size: Int, name: String) throws {
        guard size <= Limits.upload else { throw ToriError("“\(name)” is larger than \(Limits.upload >> 20) MB.") }
    }
}

private struct FileLabel: View {
    let name: String

    var body: some View {
        VStack(spacing: 4) {
            Image(systemName: "doc").font(.title3)
            Text(name).font(.caption2).lineLimit(2).multilineTextAlignment(.center)
        }
        .padding(6)
        .foregroundStyle(.secondary)
    }
}

/// Tells a video's first frame from a picture.
private struct PlayMark: View {
    var body: some View {
        Image(systemName: "play.fill")
            .font(.caption)
            .foregroundStyle(.white)
            .padding(8)
            .background(.black.opacity(0.45), in: .circle)
            .accessibilityHidden(true)
    }
}

/// A picture or a video's first frame, not saved yet. One that can't be read
/// shows as a file.
private struct AddedThumbnail: View {
    let attachment: NewAttachment
    let files: UnsavedFiles
    @State private var image: UIImage?
    @State private var failed = false

    var body: some View {
        ZStack {
            if let image {
                Color.clear.overlay { Image(uiImage: image).resizable().scaledToFill() }
                if attachment.isVideo { PlayMark() }
            } else if failed {
                FileLabel(name: attachment.name)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task {
            guard image == nil else { return }
            if let url = try? await files.write(attachment) {
                image = await Thumbnails.image(url, video: attachment.isVideo)
            }
            failed = image == nil
        }
    }
}

extension NewAttachment {
    var isVideo: Bool { mime.hasPrefix("video/") }

    /// Pictures the Mac's page shows as they are; others, such as HEIC,
    /// as JPEG.
    static func photo(_ data: Data, name: String = "Photo", type: UTType?) throws -> NewAttachment {
        for kept in [UTType.jpeg, .png, .gif, .webP] where type?.conforms(to: kept) == true {
            let ext = kept.preferredFilenameExtension ?? "jpg"
            return NewAttachment(name: name + "." + ext, mime: kept.preferredMIMEType ?? "image/jpeg", data: data)
        }
        guard let jpeg = UIImage(data: data)?.jpegData(compressionQuality: 0.9) else { throw ToriError("This photo can’t be read.") }
        return NewAttachment(name: name + ".jpg", mime: "image/jpeg", data: jpeg)
    }

    /// A file another app shared: pictures as `photo` makes them, anything
    /// else, and pictures it can't read, as it is.
    static func shared(name: String, data: Data) -> NewAttachment {
        let type = UTType(filenameExtension: (name as NSString).pathExtension)
        if type?.conforms(to: .image) == true, type?.conforms(to: .svg) == false,
           let photo = try? photo(data, name: (name as NSString).deletingPathExtension, type: type) {
            return photo
        }
        return NewAttachment(name: name, mime: mime(forName: name), data: data)
    }
}

/// Return at the end of a list item starts the next one, as in Notes; on
/// an empty item it ends the list.
enum ListContinuation {
    private static let item = try! NSRegularExpression(pattern: #"^(\s*)(?:([-*•])(\s+\[[ xX]\])?|(\d+)([.)]))\s+"#)

    static func addTask(to text: String) -> String {
        text + (text.isEmpty || text.hasSuffix("\n") ? "- [ ] " : "\n- [ ] ")
    }

    static func apply(old: String, new: String) -> String? {
        guard new.count == old.count + 1, new.hasPrefix(old), new.hasSuffix("\n") else { return nil }
        let last = old.components(separatedBy: "\n").last ?? ""
        let ns = last as NSString
        guard let m = item.firstMatch(in: last, range: NSRange(location: 0, length: ns.length)) else { return nil }
        if m.range.length == ns.length {
            // An empty item: drop it and end the list.
            return String(old.dropLast(last.count))
        }
        let indent = ns.substring(with: m.range(at: 1))
        if m.range(at: 2).location != NSNotFound {
            let task = m.range(at: 3).location != NSNotFound
            return new + indent + ns.substring(with: m.range(at: 2)) + (task ? " [ ] " : " ")
        }
        let number = (Int(ns.substring(with: m.range(at: 4))) ?? 0) + 1
        return new + indent + "\(number)" + ns.substring(with: m.range(at: 5)) + " "
    }
}

/// A video from the photo library, copied to a temporary file.
struct Movie: Transferable {
    let url: URL

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(contentType: .movie) { SentTransferredFile($0.url) } importing: { received in
            let target = FileManager.default.temporaryDirectory
                .appendingPathComponent(UUID().uuidString + "--" + received.file.lastPathComponent)
            try FileManager.default.copyItem(at: received.file, to: target)
            return Movie(url: target)
        }
    }
}
