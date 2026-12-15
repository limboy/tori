import Foundation

/// Task lines ("- [ ] text") and post links, parsed as the Mac app does.
public enum Tasks {
    public struct Task: Equatable {
        public let line: Int
        public let done: Bool
        public let text: String
    }

    static let taskRe = try! NSRegularExpression(pattern: #"^\s*(?:[-*•]|\d+[.)])\s+\[([ xX])\](?:\s+(.*))?$"#)
    static let markRe = try! NSRegularExpression(pattern: #"^(\s*(?:[-*•]|\d+[.)])\s+\[)[ xX](\](?:\s|$))"#)
    static let postLinkRe = try! NSRegularExpression(pattern: #"tori://post/(p_[0-9a-zA-Z][0-9a-zA-Z_-]{0,60}[0-9a-zA-Z])"#)
    static let inlineCodeRe = try! NSRegularExpression(pattern: "`[^`\n]+`")

    static func isFence(_ line: String) -> Bool {
        line.trimmingCharacters(in: .whitespaces).hasPrefix("```")
    }

    /// The tasks of a post's text, outside code blocks.
    public static func parse(_ body: String) -> [Task] {
        var out: [Task] = []
        var inCode = false
        for (i, line) in body.components(separatedBy: "\n").enumerated() {
            if isFence(line) { inCode.toggle(); continue }
            if inCode { continue }
            let s = line
            let ns = s as NSString
            guard let m = taskRe.firstMatch(in: s, range: NSRange(location: 0, length: ns.length)) else { continue }
            let mark = ns.substring(with: m.range(at: 1))
            let text = m.range(at: 2).location == NSNotFound ? "" : ns.substring(with: m.range(at: 2))
            out.append(Task(line: i, done: mark != " ", text: text))
        }
        return out
    }

    public static func openCount(_ body: String) -> Int {
        guard body.contains("[ ]") else { return 0 }
        return parse(body).filter { !$0.done }.count
    }

    /// The text with the task on a line ticked or unticked, or nil if that
    /// line no longer holds a task.
    public static func setting(_ body: String, line: Int, done: Bool) -> String? {
        var lines = body.components(separatedBy: "\n")
        guard line >= 0, line < lines.count else { return nil }
        let s = lines[line]
        let range = NSRange(location: 0, length: (s as NSString).length)
        guard markRe.firstMatch(in: s, range: range) != nil else { return nil }
        lines[line] = markRe.stringByReplacingMatches(in: s, range: range, withTemplate: "$1" + (done ? "x" : " ") + "$2")
        return lines.joined(separator: "\n")
    }

    /// The posts a text links to with tori://post/<id>, in order, once each.
    public static func postLinks(_ body: String) -> [String] {
        guard body.contains("tori://post/") else { return [] }
        var out: [String] = []
        var inCode = false
        for line in body.components(separatedBy: "\n") {
            if isFence(line) { inCode.toggle(); continue }
            if inCode || !line.contains("tori://post/") { continue }
            let s = line
            let plain = inlineCodeRe.stringByReplacingMatches(in: s, range: NSRange(location: 0, length: (s as NSString).length), withTemplate: "")
            let ns = plain as NSString
            for m in postLinkRe.matches(in: plain, range: NSRange(location: 0, length: ns.length)) {
                let id = ns.substring(with: m.range(at: 1))
                if !out.contains(id) { out.append(id) }
            }
        }
        return out
    }
}
