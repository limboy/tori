import PhotosUI
import SwiftUI
import ToriKit
import UniformTypeIdentifiers

/// Writes a post, an article or a reply, or edits one.
struct ComposeView: View {
    let draft: Draft
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var title: String
    @State private var text: String
    @State private var article: Bool
    @State private var kept: [Attachment]
    @State private var added: [NewAttachment] = []
    @State private var photos: [PhotosPickerItem] = []
    @State private var importing = false
    @State private var loading = 0
    @State private var confirmDiscard = false
    @State private var failure: String?
    @State private var selection: TextSelection?
    @FocusState private var field: Field?

    enum Field { case title, text }

    init(draft: Draft) {
        self.draft = draft
        switch draft.mode {
        case .new(let article):
            _title = State(initialValue: "")
            _text = State(initialValue: "")
            _article = State(initialValue: article)
            _kept = State(initialValue: [])
        case .reply:
            _title = State(initialValue: "")
            _text = State(initialValue: "")
            _article = State(initialValue: false)
            _kept = State(initialValue: [])
        case .edit(let post):
            _title = State(initialValue: post.title)
            _text = State(initialValue: post.body)
            _article = State(initialValue: post.isArticle)
            _kept = State(initialValue: post.attachments)
        }
    }

    private var navigationTitle: LocalizedStringKey {
        switch draft.mode {
        case .new: article ? "New Article" : "New Post"
        case .reply(let post): post.isArticle ? "Comment" : "Reply"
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
        loading == 0 && trimmed.count <= limit &&
            (article ? !title.trimmingCharacters(in: .whitespaces).isEmpty : !trimmed.isEmpty || !kept.isEmpty || !added.isEmpty)
    }

    private var dirty: Bool {
        if case .edit(let post) = draft.mode {
            return text != post.body || title != post.title || kept.count != post.attachments.count || !added.isEmpty
        }
        return !trimmed.isEmpty || !title.isEmpty || !added.isEmpty
    }

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 0) {
                if case .reply(let post) = draft.mode {
                    quote(post)
                }
                if article {
                    TextField("Title", text: $title, axis: .vertical)
                        .font(.title.bold())
                        .fontDesign(.serif)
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
                }
                .font(article ? .body : .title3)
                .padding(.horizontal, 11)
                attachmentStrip
            }
            .navigationTitle(navigationTitle)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
            .fileImporter(isPresented: $importing, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                if case .success(let urls) = result { importFiles(urls) }
            }
            .onChange(of: text) { old, new in
                if let continued = ListContinuation.apply(old: old, new: new) { insert(continued) }
            }
            .onChange(of: photos) { _, items in
                guard !items.isEmpty else { return }
                photos = []
                Task { await importPhotos(items) }
            }
            .confirmationDialog("Discard this \(article ? "article" : "post")?", isPresented: $confirmDiscard, titleVisibility: .visible) {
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
        switch draft.mode {
        case .reply: "Write a reply"
        default: article ? "Write your article. Markdown works: # headings, **bold**, - [ ] tasks." : "What’s on your mind?"
        }
    }

    private func quote(_ post: Post) -> some View {
        HStack(spacing: 10) {
            RoundedRectangle(cornerRadius: 1.5)
                .fill(.tint)
                .frame(width: 3)
            Text(post.snippet)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .lineLimit(3)
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding([.horizontal, .top])
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            Button("Cancel") {
                if dirty { confirmDiscard = true } else { dismiss() }
            }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button(isNew || isReply ? "Post" : "Save", action: submit)
                .disabled(!canPost)
        }
        ToolbarItemGroup(placement: .keyboard) {
            PhotosPicker(selection: $photos, maxSelectionCount: 10, matching: .any(of: [.images, .videos])) {
                Label("Photos", systemImage: "photo.on.rectangle")
            }
            Button {
                importing = true
            } label: {
                Label("Attach File", systemImage: "paperclip")
            }
            Button {
                insert(text + (text.isEmpty || text.hasSuffix("\n") ? "- [ ] " : "\n- [ ] "))
            } label: {
                Label("Add Task", systemImage: "checklist")
            }
            if isNew {
                Button {
                    withAnimation(.snappy) { article.toggle() }
                    field = article ? .title : .text
                } label: {
                    Label(article ? "Make a Post" : "Make an Article", systemImage: article ? "doc.richtext.fill" : "doc.richtext")
                }
            }
            Spacer()
            if loading > 0 {
                ProgressView()
            } else if trimmed.count > limit - 500 {
                Text("\(limit - trimmed.count)")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(trimmed.count > limit ? .red : .secondary)
            }
        }
    }

    /// Replaces the text and puts the cursor at its end.
    private func insert(_ next: String) {
        text = next
        selection = TextSelection(insertionPoint: next.endIndex)
    }

    private var isReply: Bool {
        if case .reply = draft.mode { return true }
        return false
    }

    @ViewBuilder
    private var attachmentStrip: some View {
        if !kept.isEmpty || !added.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(kept) { a in
                        chip(name: a.name, url: a.url, video: a.isVideo, image: a.kind == .image) {
                            kept.removeAll { $0.id == a.id }
                        }
                    }
                    ForEach(added) { a in
                        chip(name: a.name, data: a.mime.hasPrefix("image/") ? a.data : nil) {
                            added.removeAll { $0.id == a.id }
                        }
                    }
                }
                .padding(.horizontal)
                .padding(.vertical, 10)
            }
            .background(.bar)
        }
    }

    private func chip(name: String, url: URL? = nil, video: Bool = false, image: Bool = false, data: Data? = nil, remove: @escaping () -> Void) -> some View {
        ZStack(alignment: .topTrailing) {
            Group {
                if let data, let picture = UIImage(data: data) {
                    Image(uiImage: picture).resizable().scaledToFill()
                } else if let url, image || video {
                    Thumbnail(url: url, video: video)
                } else {
                    VStack(spacing: 4) {
                        Image(systemName: "doc").font(.title3)
                        Text(name).font(.caption2).lineLimit(2).multilineTextAlignment(.center)
                    }
                    .padding(6)
                    .foregroundStyle(.secondary)
                }
            }
            .frame(width: 72, height: 72)
            .background(.fill.tertiary)
            .clipShape(.rect(cornerRadius: 10))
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

    private func importFiles(_ urls: [URL]) {
        for url in urls {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            do {
                let data = try Data(contentsOf: url)
                try add(NewAttachment(name: url.lastPathComponent, mime: NewAttachment.mime(forName: url.lastPathComponent), data: data))
            } catch {
                failure = error.localizedDescription
            }
        }
    }

    private func importPhotos(_ items: [PhotosPickerItem]) async {
        loading += 1
        defer { loading -= 1 }
        for item in items {
            do {
                if item.supportedContentTypes.contains(where: { $0.conforms(to: .movie) }),
                   let movie = try await item.loadTransferable(type: Movie.self) {
                    defer { try? FileManager.default.removeItem(at: movie.url) }
                    let name = movie.url.lastPathComponent.components(separatedBy: "--").last ?? "Video.mov"
                    try add(NewAttachment(name: name, mime: NewAttachment.mime(forName: name), data: try Data(contentsOf: movie.url)))
                } else if let data = try await item.loadTransferable(type: Data.self) {
                    try add(photo(data, type: item.supportedContentTypes.first))
                }
            } catch {
                failure = error.localizedDescription
            }
        }
    }

    /// Pictures the Mac's page shows as they are; others, such as HEIC,
    /// as JPEG.
    private func photo(_ data: Data, type: UTType?) throws -> NewAttachment {
        for kept in [UTType.jpeg, .png, .gif, .webP] where type?.conforms(to: kept) == true {
            let ext = kept.preferredFilenameExtension ?? "jpg"
            return NewAttachment(name: "Photo." + ext, mime: kept.preferredMIMEType ?? "image/jpeg", data: data)
        }
        guard let jpeg = UIImage(data: data)?.jpegData(compressionQuality: 0.9) else { throw ToriError("This photo can’t be read.") }
        return NewAttachment(name: "Photo.jpg", mime: "image/jpeg", data: jpeg)
    }

    private func add(_ a: NewAttachment) throws {
        guard a.data.count <= Limits.upload else { throw ToriError("“\(a.name)” is larger than \(Limits.upload >> 20) MB.") }
        withAnimation(.snappy) { added.append(a) }
    }

    private func submit() {
        let store = model.store
        do {
            switch draft.mode {
            case .new:
                try store.create(title: article ? title : "", body: text, attachments: added)
            case .reply(let post):
                try store.create(body: text, replyTo: post.id, attachments: added)
            case .edit(let post):
                try store.update(post.id, title: title, body: text, keep: kept.map(\.id), add: added)
            }
            dismiss()
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// Return at the end of a list item starts the next one, as in Notes; on
/// an empty item it ends the list.
enum ListContinuation {
    private static let item = try! NSRegularExpression(pattern: #"^(\s*)(?:([-*•])(\s+\[[ xX]\])?|(\d+)([.)]))\s+"#)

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
