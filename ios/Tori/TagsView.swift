import SwiftUI
import ToriKit
import UIKit

extension Color {
    static let tagChip = Color(uiColor: UIColor { traits in
        UIColor(Color(hex: traits.userInterfaceStyle == .dark ? 0x2f2f34 : 0xf2f2f4))
    })

    init(hexString: String) {
        let cleaned = hexString.hasPrefix("#") ? String(hexString.dropFirst()) : hexString
        if cleaned.count == 6, let value = Int(cleaned, radix: 16) {
            self.init(hex: value)
        } else {
            self.init(hex: 0x55555c)
        }
    }
}

/// Square rounded emoji tile used in the sidebar, pills, pickers, and editor.
struct TagTile: View {
    let icon: String
    let color: String
    var size: CGFloat = 24
    var soft = false
    @ScaledMetric private var scale = 1.0

    init(tag: Tag, size: CGFloat = 24, soft: Bool = false) {
        icon = tag.icon
        color = tag.color
        self.size = size
        self.soft = soft
    }

    init(icon: String, color: String, size: CGFloat = 24, soft: Bool = false) {
        self.icon = icon
        self.color = color
        self.size = size
        self.soft = soft
    }

    var body: some View {
        let base = Color(hexString: color)
        let size = size * min(max(scale, 1), 1.6)
        Text(icon)
            .font(.system(size: round(size * 0.57)))
            .frame(width: size, height: size)
            .background(soft ? base.opacity(0.22) : base, in: .rect(cornerRadius: round(size / 4)))
            .accessibilityHidden(true)
    }
}

/// Horizontal wrapping layout for tag pills.
struct FlowLayout: Layout {
    var spacing: CGFloat = 6
    var lineSpacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let rows = layout(subviews: subviews, maxWidth: proposal.width ?? .infinity)
        let height = rows.map(\.height).reduce(0, +) + CGFloat(max(0, rows.count - 1)) * lineSpacing
        let width = rows.map(\.width).max() ?? 0
        return CGSize(width: proposal.width ?? width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let rows = layout(subviews: subviews, maxWidth: bounds.width)
        var y = bounds.minY
        for row in rows {
            var x = bounds.minX
            for item in row.items {
                item.subview.place(at: CGPoint(x: x, y: y + (row.height - item.size.height) / 2),
                                   proposal: ProposedViewSize(item.size))
                x += item.size.width + spacing
            }
            y += row.height + lineSpacing
        }
    }

    private struct Item { let subview: LayoutSubview; let size: CGSize }
    private struct Row { var items: [Item] = []; var width: CGFloat = 0; var height: CGFloat = 0 }

    private func layout(subviews: Subviews, maxWidth: CGFloat) -> [Row] {
        var rows: [Row] = []
        var current = Row()
        for subview in subviews {
            let size = subview.sizeThatFits(ProposedViewSize(width: maxWidth.isFinite ? maxWidth : nil, height: nil))
            let needed = current.items.isEmpty ? size.width : current.width + spacing + size.width
            if !current.items.isEmpty && needed > maxWidth {
                rows.append(current)
                current = Row()
            }
            current.items.append(Item(subview: subview, size: size))
            current.width = current.items.count == 1 ? size.width : current.width + spacing + size.width
            current.height = max(current.height, size.height)
        }
        if !current.items.isEmpty { rows.append(current) }
        return rows
    }
}

/// Clickable tag pills shown below a post's content in the feed and thread.
struct PostTagsView: View {
    let ids: [String]
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator

    var body: some View {
        let tags = ids.compactMap { model.tagsByID[$0] }
        if !tags.isEmpty {
            FlowLayout(spacing: 6, lineSpacing: 6) {
                ForEach(tags) { tag in
                    Button {
                        navigator.openTag(tag.id)
                    } label: {
                        HStack(spacing: 5) {
                            TagTile(tag: tag, size: 18, soft: true)
                            Text(tag.name)
                                .font(.caption.weight(.medium))
                                .foregroundStyle(.primary)
                                .lineLimit(1)
                                .truncationMode(.tail)
                        }
                        .padding(.leading, 4)
                        .padding(.trailing, 9)
                        .padding(.vertical, 3)
                        .frame(minHeight: 25)
                        .background(Color.tagChip, in: .rect(cornerRadius: 7))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Tag \(tag.name)")
                }
            }
            .padding(.top, 2)
        }
    }
}

/// Sheet for creating or editing a tag (including nesting, emoji, color, and delete).
struct TagEditorSheet: View {
    let request: TagEditorRequest
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @Environment(\.dismiss) private var dismiss

    @State private var name: String
    @State private var icon: String
    @State private var color: String
    @State private var customEmoji = ""
    @State private var error: String?
    @State private var confirmDelete = false
    @FocusState private var nameFocused: Bool

    init(request: TagEditorRequest) {
        self.request = request
        let tag = request.tag
        let parent = request.parent
        _name = State(initialValue: tag?.name ?? (parent.map { $0.name + "/" } ?? ""))
        _icon = State(initialValue: tag?.icon ?? parent?.icon ?? TagLimits.editorDefaultIcon)
        _color = State(initialValue: tag?.color ?? parent?.color ?? TagLimits.colors[0])
    }

    private var isEditing: Bool { request.tag != nil }

    private var iconChoices: [String] {
        TagLimits.icons.contains(icon) ? TagLimits.icons : [icon] + TagLimits.icons.dropLast()
    }

    private var nestedCount: Int {
        guard let tag = request.tag else { return 0 }
        return model.nestedCount(of: tag)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    HStack(spacing: 14) {
                        TagTile(icon: icon, color: color, size: 52)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(isEditing ? "Edit Tag" : "New Tag")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            Text(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "Untitled" : name.trimmingCharacters(in: .whitespacesAndNewlines))
                                .font(.title3.weight(.semibold))
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                    }
                    .padding(.vertical, 4)
                }

                Section {
                    TextField("Tag name", text: $name)
                        .focused($nameFocused)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                        .submitLabel(.done)
                        .onSubmit(save)
                        .onChange(of: name) { _, new in
                            if new.count > TagLimits.maxLength {
                                name = String(new.prefix(TagLimits.maxLength))
                            }
                            error = nil
                        }
                } header: {
                    Text("Name")
                } footer: {
                    Text("Use / to nest tags, like Reading/Books.")
                }

                Section("Icon") {
                    LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 8), count: 8), spacing: 8) {
                        ForEach(iconChoices, id: \.self) { emoji in
                            Button {
                                icon = emoji
                                error = nil
                            } label: {
                                Text(emoji)
                                    .font(.title3)
                                    .frame(maxWidth: .infinity, minHeight: 36)
                                    .background(emoji == icon ? Color.accentColor.opacity(0.18) : Color.clear, in: .rect(cornerRadius: 8))
                                    .overlay(
                                        RoundedRectangle(cornerRadius: 8)
                                            .strokeBorder(emoji == icon ? Color.accentColor : Color.clear, lineWidth: 1.5)
                                    )
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("Icon \(emoji)")
                            .accessibilityAddTraits(emoji == icon ? .isSelected : [])
                        }
                    }
                    .padding(.vertical, 4)

                    TextField("Or type any emoji", text: $customEmoji)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                        .onChange(of: customEmoji) { _, new in
                            let trimmed = new.trimmingCharacters(in: .whitespacesAndNewlines)
                            if let last = trimmed.last {
                                icon = String(last)
                                error = nil
                            }
                        }
                }

                Section("Color") {
                    LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 10), count: 9), spacing: 10) {
                        ForEach(TagLimits.colors, id: \.self) { hex in
                            Button {
                                color = hex
                            } label: {
                                Circle()
                                    .fill(Color(hexString: hex))
                                    .frame(width: 28, height: 28)
                                    .overlay {
                                        if hex.caseInsensitiveCompare(color) == .orderedSame {
                                            Image(systemName: "checkmark")
                                                .font(.caption.weight(.bold))
                                                .foregroundStyle(.white)
                                        }
                                    }
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("Color \(hex)")
                            .accessibilityAddTraits(hex.caseInsensitiveCompare(color) == .orderedSame ? .isSelected : [])
                        }
                    }
                    .padding(.vertical, 4)
                }

                if let error {
                    Section {
                        Text(error)
                            .foregroundStyle(.red)
                            .font(.footnote)
                    }
                }

                if let tag = request.tag {
                    Section {
                        Button("Delete Tag", role: .destructive) {
                            confirmDelete = true
                        }
                        .confirmationDialog(
                            Tags.deleteLabel(tag: tag, nested: nestedCount) + "?",
                            isPresented: $confirmDelete,
                            titleVisibility: .visible
                        ) {
                            Button(Tags.deleteLabel(tag: tag, nested: nestedCount), role: .destructive) {
                                model.perform {
                                    try model.store.deleteTag(tag.id)
                                }
                                dismiss()
                            }
                        } message: {
                            Text(nestedCount > 0
                                 ? "This removes “\(tag.name)” and its nested tags. Posts are kept."
                                 : "Posts carrying “\(tag.name)” are kept.")
                        }
                    }
                }
            }
            .navigationTitle(isEditing ? "Edit Tag" : "New Tag")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(isEditing ? "Save" : "Create", action: save)
                }
            }
            .onAppear {
                if request.tag == nil && request.parent == nil {
                    color = TagLimits.colors[model.tags.count % TagLimits.colors.count]
                }
                nameFocused = true
            }
        }
    }

    private func save() {
        let input = TagInput(name: name, icon: icon, color: color)
        do {
            if let tag = request.tag {
                try model.store.updateTag(tag.id, input)
                dismiss()
            } else {
                let created = try model.store.createTag(input)
                dismiss()
                navigator.openTag(created.id)
            }
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// Searchable sheet that adds one tag to a post or reply, or takes it off, and
/// closes. Makes the tag if it isn't there.
struct TagPickerSheet: View {
    @Binding var selected: [String]
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var error: String?

    var body: some View {
        let items = Tags.match(model.tags, query: query)
        let createName = Tags.canCreate(model.tags, query: query) ? query.trimmingCharacters(in: .whitespacesAndNewlines) : nil
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                TextField("Find or create a tag", text: $query)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .submitLabel(.done)
                    .onSubmit {
                        if let first = items.first, !query.isEmpty {
                            if selected.contains(first.id) { dismiss() } else { toggle(first.id) }
                        } else if let createName {
                            createTag(named: createName)
                        }
                    }
            }
            .padding(.horizontal, 14)
            .frame(minHeight: 44)
            .background(Color(.secondarySystemGroupedBackground), in: .capsule)
            .padding(.horizontal)
            .padding(.top, 24)
            .padding(.bottom, 4)
            List {
                ForEach(items) { tag in
                    let isSelected = selected.contains(tag.id)
                    Button {
                        toggle(tag.id)
                    } label: {
                        HStack(spacing: 10) {
                            TagTile(tag: tag, size: 26)
                            Text(tag.name)
                                .foregroundStyle(.primary)
                                .lineLimit(1)
                            Spacer()
                            if tag.count > 0 {
                                Text(tag.count, format: .number)
                                    .font(.caption.monospacedDigit())
                                    .foregroundStyle(.secondary)
                            }
                            if isSelected {
                                Image(systemName: "checkmark")
                                    .font(.footnote.weight(.semibold))
                                    .foregroundStyle(.tint)
                            }
                        }
                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .listRowInsets(.vertical, 0)
                    .accessibilityAddTraits(isSelected ? .isSelected : [])
                }

                if let createName {
                    Button {
                        createTag(named: createName)
                    } label: {
                        HStack(spacing: 10) {
                            Image(systemName: "plus.circle.fill")
                                .font(.title3)
                                .foregroundStyle(.tint)
                                .frame(width: 26, height: 26)
                            Text("Create “\(createName)”")
                                .foregroundStyle(.primary)
                        }
                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .listRowInsets(.vertical, 0)
                }

                if items.isEmpty && createName == nil {
                    Text("No tags yet. Type a name to create one.")
                        .foregroundStyle(.secondary)
                        .font(.subheadline)
                }
            }
            .contentMargins(.top, 8, for: .scrollContent)
            .alert("Couldn’t Create Tag", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(error ?? "")
            }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        // At half height it's glass, and the composer's toolbar shows through.
        .presentationBackground(Color(.systemGroupedBackground))
    }

    private func toggle(_ id: String) {
        if let idx = selected.firstIndex(of: id) {
            selected.remove(at: idx)
        } else {
            selected.append(id)
        }
        dismiss()
    }

    private func createTag(named raw: String) {
        do {
            let created = try model.store.createTag(TagInput(
                name: raw,
                icon: TagLimits.defaultIcon,
                color: TagLimits.colors[model.tags.count % TagLimits.colors.count]
            ))
            if !selected.contains(created.id) {
                selected.append(created.id)
            }
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// Horizontal strip of removable selected tag chips and an Add Tag button.
struct TagChipBar: View {
    @Binding var selected: [String]
    var showAddButton = true
    var onAdd: () -> Void = {}
    @Environment(AppModel.self) private var model

    var body: some View {
        let tags = selected.compactMap { model.tagsByID[$0] }
        if showAddButton || !tags.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(tags) { tag in
                        HStack(spacing: 5) {
                            TagTile(tag: tag, size: 18, soft: true)
                            Text(tag.name)
                                .font(.caption.weight(.medium))
                                .lineLimit(1)
                            Button {
                                selected.removeAll { $0 == tag.id }
                            } label: {
                                Image(systemName: "xmark")
                                    .font(.system(size: 9, weight: .bold))
                                    .foregroundStyle(.secondary)
                                    .frame(width: 18, height: 18)
                                    // Easier to hit, without taking more room.
                                    .padding(10)
                                    .contentShape(Rectangle())
                                    .padding(-10)
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("Remove tag \(tag.name)")
                        }
                        .padding(.leading, 4)
                        .padding(.trailing, 4)
                        .padding(.vertical, 3)
                        .frame(minHeight: 28)
                        .background(Color.tagChip, in: .rect(cornerRadius: 8))
                    }
                    if showAddButton {
                        Button(action: onAdd) {
                            Label(tags.isEmpty ? "Add tag" : "Tag", systemImage: "number")
                                .font(.caption.weight(.medium))
                                .foregroundStyle(.secondary)
                                .padding(.horizontal, 10)
                                .frame(height: 26)
                                .overlay(
                                    RoundedRectangle(cornerRadius: 8)
                                        .strokeBorder(Color.cardLine, style: StrokeStyle(lineWidth: 1, dash: [3]))
                                )
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal)
                .padding(.vertical, 6)
            }
        }
    }
}

/// Inline suggestion bar displayed when typing `#tag` in the composer.
struct InlineHashTagBar: View {
    struct Match {
        let range: Range<String.Index>
        let query: String
    }

    let match: Match
    let selected: [String]
    let onPick: (Tag) -> Void
    let onCreate: (String) -> Void
    @Environment(AppModel.self) private var model

    private static let hashRe = try! NSRegularExpression(pattern: #"(^|\s)#([^\s#]*)$"#)

    static func activeMatch(in text: String, selection: TextSelection?) -> Match? {
        guard let selection,
              case .selection(let range) = selection.indices,
              range.isEmpty,
              range.lowerBound >= text.startIndex,
              range.lowerBound <= text.endIndex else {
            return nil
        }
        let before = String(text[..<range.lowerBound])
        let ns = before as NSString
        guard let m = hashRe.firstMatch(in: before, range: NSRange(location: 0, length: ns.length)) else {
            return nil
        }
        let query = ns.substring(with: m.range(at: 2))
        guard query.unicodeScalars.count <= TagLimits.maxLength else { return nil }
        let startOffset = m.range(at: 2).location - 1
        guard let hashRange = Range(NSRange(location: startOffset, length: m.range(at: 2).length + 1), in: before) else {
            return nil
        }
        let lowerDist = before.distance(from: before.startIndex, to: hashRange.lowerBound)
        let lower = text.index(text.startIndex, offsetBy: lowerDist)
        return Match(range: lower..<range.lowerBound, query: query)
    }

    static func removing(_ match: Match, in text: String) -> (text: String, cursor: String.Index) {
        var before = String(text[..<match.range.lowerBound])
        var after = String(text[match.range.upperBound...])
        if before.hasSuffix(" ") && (after.hasPrefix(" ") || after.isEmpty) {
            before.removeLast()
        }
        if after.hasPrefix(" ") && before.isEmpty {
            after.removeFirst()
        }
        let next = before + after
        let cursor = next.index(next.startIndex, offsetBy: before.count)
        return (next, cursor)
    }

    var body: some View {
        let items = Array(Tags.match(model.tags, query: match.query).prefix(8))
        let createName = Tags.canCreate(model.tags, query: match.query) ? match.query : nil
        if !items.isEmpty || createName != nil {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(items) { tag in
                        Button {
                            onPick(tag)
                        } label: {
                            HStack(spacing: 5) {
                                TagTile(tag: tag, size: 18, soft: true)
                                Text(tag.name)
                                    .font(.caption.weight(.medium))
                                    .foregroundStyle(.primary)
                                if selected.contains(tag.id) {
                                    Image(systemName: "checkmark")
                                        .font(.caption2.weight(.bold))
                                        .foregroundStyle(.tint)
                                }
                            }
                            .padding(.leading, 4)
                            .padding(.trailing, 9)
                            .padding(.vertical, 3)
                            .frame(minHeight: 32)
                            .background(Color.tagChip, in: .rect(cornerRadius: 8))
                        }
                        .buttonStyle(.plain)
                    }
                    if let createName {
                        Button {
                            onCreate(createName)
                        } label: {
                            Label("Create #\(createName)", systemImage: "plus")
                                .font(.caption.weight(.medium))
                                .padding(.horizontal, 10)
                                .padding(.vertical, 3)
                                .frame(minHeight: 32)
                                .background(Color.accentColor.opacity(0.14), in: .rect(cornerRadius: 8))
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal)
                .padding(.vertical, 6)
            }
            .background(.bar)
        }
    }
}
