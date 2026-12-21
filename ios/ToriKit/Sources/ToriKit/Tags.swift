import Foundation

/// A first-class tag with a name, emoji icon, hex color, and distinct post
/// count covering itself and all nested descendants.
public struct Tag: Identifiable, Hashable, Sendable {
    public let id: String
    public var name: String
    public var icon: String
    public var color: String
    public var count: Int

    public init(id: String, name: String, icon: String, color: String, count: Int = 0) {
        self.id = id
        self.name = name
        self.icon = icon
        self.color = color
        self.count = count
    }
}

/// Input used to create or edit a tag.
public struct TagInput: Equatable, Sendable {
    public var name: String
    public var icon: String
    public var color: String

    public init(name: String, icon: String = TagLimits.defaultIcon, color: String = TagLimits.defaultColor) {
        self.name = name
        self.icon = icon
        self.color = color
    }
}

/// A tag node in the nested tag tree.
public struct TagNode: Identifiable, Hashable, Sendable {
    public var tag: Tag
    public var depth: Int
    public var children: [TagNode]
    public var id: String { tag.id }

    public init(tag: Tag, depth: Int = 0, children: [TagNode] = []) {
        self.tag = tag
        self.depth = depth
        self.children = children
    }
}

public enum TagLimits {
    public static let maxPart = 40
    public static let maxDepth = 5
    public static let maxLength = maxDepth * maxPart + (maxDepth - 1)
    public static let maxIconScalars = 8
    public static let defaultIcon = "🏷️"
    public static let editorDefaultIcon = "🌱"
    public static let defaultColor = "#55555c"

    public static let icons = [
        "💡", "📖", "⁉️", "🧭", "🐦", "🧪", "🏃", "💬",
        "🎬", "🍜", "🌱", "🎧", "✈️", "💰", "🧠", "🏷️",
        "📝", "🎨", "💻", "❤️", "🏠", "📷", "🎮", "⭐",
    ]

    public static let colors = [
        "#5f7fa8", "#7d5bd0", "#e0663f", "#1f8a9e", "#3f9b5c",
        "#c9962a", "#c4473a", "#d0569a", "#55555c",
    ]
}

public enum Tags {
    /// Sentinel HLC assigned to deterministic starter tags so multiple devices
    /// converge on the same initial rows without extra churn.
    public static let starterHLC = "000000000000000-0000-0000000000000000"

    static let starterTags: [(id: String, position: String, input: TagInput)] = [
        ("t_starter_ideas", "a", TagInput(name: "Ideas", icon: "💡", color: "#7d5bd0")),
        ("t_starter_reading", "b", TagInput(name: "Reading", icon: "📖", color: "#5f7fa8")),
        ("t_starter_questions", "c", TagInput(name: "Questions", icon: "⁉️", color: "#3f9b5c")),
        ("t_starter_decisions", "d", TagInput(name: "Decisions", icon: "🧭", color: "#c4473a")),
    ]

    private static let colorRe = try! NSRegularExpression(pattern: "^#[0-9a-fA-F]{6}$")

    public static func isValidColor(_ color: String) -> Bool {
        let ns = color as NSString
        return ns.length == 7 && colorRe.firstMatch(in: color, range: NSRange(location: 0, length: ns.length)) != nil
    }

    /// Lowercases only ASCII letters, matching SQLite's COLLATE NOCASE.
    public static func foldASCII(_ s: String) -> String {
        var needsChange = false
        for byte in s.utf8 where byte >= 65 && byte <= 90 {
            needsChange = true
            break
        }
        guard needsChange else { return s }
        let mapped = s.utf8.map { byte -> UInt8 in
            (byte >= 65 && byte <= 90) ? (byte + 32) : byte
        }
        return String(decoding: mapped, as: UTF8.self)
    }

    public static func equalName(_ a: String, _ b: String) -> Bool {
        foldASCII(a) == foldASCII(b)
    }

    /// Collapses whitespace inside each segment and trims spaces around `/`.
    public static func canonicalName(_ name: String) -> String {
        name.split(separator: "/", omittingEmptySubsequences: false)
            .map { part in
                part.split(whereSeparator: \.isWhitespace).joined(separator: " ")
            }
            .joined(separator: "/")
    }

    /// The last segment of a nested tag name ("Books" for "Reading/Books").
    public static func leafName(_ name: String) -> String {
        guard let slash = name.lastIndex(of: "/") else { return name }
        return String(name[name.index(after: slash)...])
    }

    /// Reports whether `name` is nested, at any depth, under `parent`.
    public static func isNested(_ name: String, under parent: String) -> Bool {
        foldASCII(name).hasPrefix(foldASCII(parent) + "/")
    }

    public static func clean(_ input: TagInput) throws -> TagInput {
        var out = input
        out.name = canonicalName(input.name)
        let parts = out.name.split(separator: "/", omittingEmptySubsequences: false)
        for part in parts {
            if part.isEmpty {
                if parts.count == 1 {
                    throw ToriError("Give the tag a name.")
                }
                throw ToriError("A nested tag needs a name between each /.")
            }
            if part.unicodeScalars.count > TagLimits.maxPart {
                if parts.count == 1 {
                    throw ToriError("Tag names are \(TagLimits.maxPart) characters at most.")
                }
                throw ToriError("Each part of a nested tag is \(TagLimits.maxPart) characters at most.")
            }
        }
        if parts.count > TagLimits.maxDepth {
            throw ToriError("Tags nest \(TagLimits.maxDepth) deep at most.")
        }
        out.icon = input.icon.trimmingCharacters(in: .whitespacesAndNewlines)
        if out.icon.isEmpty {
            out.icon = TagLimits.defaultIcon
        }
        if out.icon.unicodeScalars.count > TagLimits.maxIconScalars {
            throw ToriError("The icon is one emoji.")
        }
        if !isValidColor(out.color) {
            out.color = TagLimits.defaultColor
        }
        return out
    }

    /// Builds a nested tag tree preserving sidebar order at every level.
    /// Tags whose parent is absent sit at the top level.
    public static func tree(_ tags: [Tag]) -> [TagNode] {
        var byName: [String: String] = [:]
        var nodes: [String: TagNode] = [:]
        for tag in tags {
            byName[foldASCII(tag.name)] = tag.id
            nodes[tag.id] = TagNode(tag: tag)
        }
        var childIDs: [String: [String]] = [:]
        var rootIDs: [String] = []
        for tag in tags {
            if let slash = tag.name.lastIndex(of: "/"), slash > tag.name.startIndex {
                let parentName = String(tag.name[..<slash])
                if let parentID = byName[foldASCII(parentName)], nodes[parentID] != nil {
                    childIDs[parentID, default: []].append(tag.id)
                    continue
                }
            }
            rootIDs.append(tag.id)
        }
        func build(_ id: String, depth: Int) -> TagNode {
            var node = nodes[id]!
            node.depth = depth
            node.children = (childIDs[id] ?? []).map { build($0, depth: depth + 1) }
            return node
        }
        return rootIDs.map { build($0, depth: 0) }
    }

    /// Flattens tree IDs in preorder. Under `parent` (`""` for top-level),
    /// uses `siblings` order instead when provided.
    public static func treeOrder(_ nodes: [TagNode], parent: String? = nil, siblings: [String]? = nil) -> [String] {
        var out: [String] = []
        func walk(_ list: [TagNode], key: String) {
            var order = list
            if let siblings, key == parent {
                let byID = Dictionary(list.map { ($0.tag.id, $0) }, uniquingKeysWith: { a, _ in a })
                order = siblings.compactMap { byID[$0] }
            }
            for node in order {
                out.append(node.tag.id)
                walk(node.children, key: node.tag.id)
            }
        }
        walk(nodes, key: "")
        return out
    }

    /// Finds a tag among its siblings: parent ID (`""` at top level), sibling IDs, and index.
    public static func siblings(in nodes: [TagNode], of id: String) -> (parent: String, ids: [String], index: Int)? {
        func find(_ list: [TagNode], parent: String) -> (parent: String, ids: [String], index: Int)? {
            if let index = list.firstIndex(where: { $0.tag.id == id }) {
                return (parent, list.map(\.tag.id), index)
            }
            for node in list {
                if let found = find(node.children, parent: node.tag.id) {
                    return found
                }
            }
            return nil
        }
        return find(nodes, parent: "")
    }

    /// Filters and ranks tags for pickers: exact path first, then path/leaf prefix,
    /// then substring, preserving sidebar order within each rank.
    public static func match(_ tags: [Tag], query: String) -> [Tag] {
        let search = foldASCII(canonicalName(query))
        guard !search.isEmpty else { return tags }
        func rank(_ name: String) -> Int {
            let path = foldASCII(name)
            if path == search { return 0 }
            if path.hasPrefix(search) || leafName(path).hasPrefix(search) { return 1 }
            return 2
        }
        return tags
            .filter { foldASCII($0.name).contains(search) }
            .enumerated()
            .sorted { a, b in
                let ra = rank(a.element.name), rb = rank(b.element.name)
                return ra == rb ? a.offset < b.offset : ra < rb
            }
            .map(\.element)
    }

    /// Reports whether `query` names a valid new tag path not already in `tags`.
    public static func canCreate(_ tags: [Tag], query: String) -> Bool {
        let parts = canonicalName(query).split(separator: "/", omittingEmptySubsequences: false)
        guard parts.count <= TagLimits.maxDepth,
              parts.allSatisfy({ !$0.isEmpty && $0.unicodeScalars.count <= TagLimits.maxPart }) else {
            return false
        }
        let folded = foldASCII(parts.joined(separator: "/"))
        return !tags.contains { foldASCII($0.name) == folded }
    }

    public static func deleteLabel(tag: Tag, nested: Int) -> String {
        let untag = tag.count > 0 ? "untag \(tag.count) post\(tag.count == 1 ? "" : "s")" : ""
        if nested > 0 {
            return "Delete \(nested + 1) tags" + (untag.isEmpty ? "" : ", \(untag)")
        }
        return untag.isEmpty ? "Delete Tag" : "Delete and \(untag)"
    }
}

/// Fractional-index tag ordering keys and LIS-based minimal reorder updates,
/// matching sync_util.go byte-for-byte.
enum TagPosition {
    private static let digits = Array("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz".utf8)
    private static let digitIndex: [Int] = {
        var table = [Int](repeating: -1, count: 256)
        for (i, b) in digits.enumerated() { table[Int(b)] = i }
        return table
    }()

    static func valid(_ s: String) -> Bool {
        let bytes = Array(s.utf8)
        guard !bytes.isEmpty, bytes.last != UInt8(ascii: "0") else { return false }
        return bytes.allSatisfy { digitIndex[Int($0)] >= 0 }
    }

    static func between(_ a: String, _ b: String) throws -> String {
        if !a.isEmpty && !valid(a) { throw ToriError("Invalid position key \(a).") }
        if !b.isEmpty && !valid(b) { throw ToriError("Invalid position key \(b).") }
        if !a.isEmpty && !b.isEmpty && a >= b { throw ToriError("Position keys out of order.") }

        if a.isEmpty && b.isEmpty { return "a" }
        let ab = Array(a.utf8)
        let bb = Array(b.utf8)
        if !ab.isEmpty && bb.isEmpty {
            for i in ab.indices where ab[i] != UInt8(ascii: "z") {
                var out = Array(ab[..<i])
                out.append(digits[digitIndex[Int(ab[i])] + 1])
                return String(decoding: out, as: UTF8.self)
            }
            return a + "V"
        }
        if ab.isEmpty && !bb.isEmpty {
            for i in bb.indices where bb[i] != UInt8(ascii: "0") {
                let d = digitIndex[Int(bb[i])]
                var out = Array(bb[..<i])
                if d > 1 {
                    out.append(digits[d / 2])
                } else {
                    out.append(UInt8(ascii: "0"))
                    out.append(UInt8(ascii: "V"))
                }
                return String(decoding: out, as: UTF8.self)
            }
            throw ToriError("Invalid position key \(b).")
        }

        var prefix: [UInt8] = []
        var i = 0
        while true {
            let da = i < ab.count ? digitIndex[Int(ab[i])] : 0
            let db = digitIndex[Int(bb[i])]
            if da == db {
                prefix.append(digits[da])
                i += 1
                continue
            }
            if db - da > 1 {
                prefix.append(digits[(da + db) / 2])
                return String(decoding: prefix, as: UTF8.self)
            }
            prefix.append(digits[da])
            var j = i + 1
            while true {
                if j >= ab.count {
                    prefix.append(UInt8(ascii: "V"))
                    return String(decoding: prefix, as: UTF8.self)
                }
                let c = digitIndex[Int(ab[j])]
                if c < digits.count - 1 {
                    prefix.append(digits[(c + digits.count) / 2])
                    return String(decoding: prefix, as: UTF8.self)
                }
                prefix.append(UInt8(ascii: "z"))
                j += 1
            }
        }
    }

    static func keysBetween(_ a: String, _ b: String, count: Int) throws -> [String] {
        guard count > 0 else { return [] }
        var out = [String](repeating: "", count: count)
        func fill(_ lo: String, _ hi: String, _ l: Int, _ r: Int) throws {
            guard l < r else { return }
            let mid = l + (r - l) / 2
            let k = try between(lo, hi)
            out[mid] = k
            try fill(lo, k, l, mid)
            try fill(k, hi, mid + 1, r)
        }
        try fill(a, b, 0, count)
        return out
    }

    static func computeReorder(current: [(id: String, pos: String)], desiredIDs: [String]) throws -> [String: String] {
        let posByID = Dictionary(current.map { ($0.id, $0.pos) }, uniquingKeysWith: { a, _ in a })
        var ordered: [String] = []
        var seen: Set<String> = []
        for id in desiredIDs where posByID[id] != nil && seen.insert(id).inserted {
            ordered.append(id)
        }
        for item in current where seen.insert(item.id).inserted {
            ordered.append(item.id)
        }
        guard !ordered.isEmpty else { return [:] }

        let n = ordered.count
        var fixed = [Bool](repeating: false, count: n)
        var tailsIdx: [Int] = []
        var prevIdx = [Int](repeating: -1, count: n)

        for i in 0..<n {
            let p = posByID[ordered[i]] ?? ""
            guard valid(p) else { continue }
            var lo = 0, hi = tailsIdx.count
            while lo < hi {
                let mid = (lo + hi) / 2
                if (posByID[ordered[tailsIdx[mid]]] ?? "") < p {
                    lo = mid + 1
                } else {
                    hi = mid
                }
            }
            if lo > 0 { prevIdx[i] = tailsIdx[lo - 1] }
            if lo == tailsIdx.count {
                tailsIdx.append(i)
            } else {
                tailsIdx[lo] = i
            }
        }
        var cur = tailsIdx.last ?? -1
        while cur != -1 {
            fixed[cur] = true
            cur = prevIdx[cur]
        }

        var updates: [String: String] = [:]
        var prevBound = ""
        var i = 0
        while i < n {
            if fixed[i] {
                prevBound = posByID[ordered[i]] ?? ""
                i += 1
                continue
            }
            let start = i
            while i < n && !fixed[i] { i += 1 }
            let nextBound = i < n ? (posByID[ordered[i]] ?? "") : ""
            let keys = try keysBetween(prevBound, nextBound, count: i - start)
            for k in start..<i {
                let id = ordered[k]
                let newPos = keys[k - start]
                if posByID[id] != newPos {
                    updates[id] = newPos
                }
            }
            if i < n {
                prevBound = nextBound
                i += 1
            }
        }
        return updates
    }
}
