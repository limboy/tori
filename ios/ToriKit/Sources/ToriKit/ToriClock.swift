import Foundation
import Security

/// IDs and Hybrid Logical ToriClock values in the exact formats the Mac app
/// writes (sync_util.go), so records from either side validate on the other.
public enum ToriClock {
    public static func nowMs() -> Int64 { ms(Date()) }
    static func ms(_ date: Date) -> Int64 { Int64((date.timeIntervalSince1970 * 1000).rounded(.down)) }

    private static let alphabet = Array("0123456789abcdefghjkmnpqrstvwxyz".utf8)
    private static let lock = NSLock()
    private static var lastMs: Int64 = -1
    private static var lastRand = [UInt8](repeating: 0, count: 10)

    static func random(_ n: Int) -> [UInt8] {
        var bytes = [UInt8](repeating: 0, count: n)
        _ = SecRandomCopyBytes(kSecRandomDefault, n, &bytes)
        return bytes
    }

    /// A monotonic, sortable ULID with a prefix, as "p_…" or "a_…".
    public static func newID(_ prefix: String, at time: Int64 = nowMs()) -> String {
        lock.lock()
        var ms = max(time, 0)
        var r: [UInt8]
        if ms > lastMs {
            r = random(10)
            lastMs = ms
        } else {
            ms = lastMs
            r = lastRand
            var overflow = true
            for i in stride(from: 9, through: 0, by: -1) {
                r[i] &+= 1
                if r[i] != 0 { overflow = false; break }
            }
            if overflow { ms += 1; lastMs = ms }
        }
        lastRand = r
        lock.unlock()
        return prefix + "_" + encodeULID(UInt64(ms), r)
    }

    static func encodeULID(_ ms: UInt64, _ r: [UInt8]) -> String {
        var out: [UInt8] = []
        let t = ms & ((1 << 48) - 1)
        for shift in stride(from: 45, through: 0, by: -5) {
            out.append(alphabet[Int((t >> UInt64(shift)) & 0x1f)])
        }
        // 80 random bits as 16 characters.
        var bits: UInt64 = 0
        var count = 0
        for byte in r {
            bits = (bits << 8) | UInt64(byte)
            count += 8
            while count >= 5 {
                count -= 5
                out.append(alphabet[Int((bits >> UInt64(count)) & 0x1f)])
            }
        }
        return String(decoding: out, as: UTF8.self)
    }

    public static func validPostID(_ s: String) -> Bool {
        validPrefixedID(s, prefix: "p_")
    }

    public static func validTagID(_ s: String) -> Bool {
        validPrefixedID(s, prefix: "t_")
    }

    private static func validPrefixedID(_ s: String, prefix: String) -> Bool {
        guard s.hasPrefix(prefix), s.utf8.count >= 4, s.utf8.count <= 64 else { return false }
        return s.utf8.dropFirst(prefix.utf8.count).allSatisfy { c in
            (c >= 48 && c <= 57) || (c >= 97 && c <= 122) || (c >= 65 && c <= 90) || c == 95 || c == 45
        }
    }

    static func newDeviceID() -> String { random(8).map { String(format: "%02x", $0) }.joined() }

    static func formatHLC(_ ms: Int64, _ counter: UInt16, _ device: String) -> String {
        let digits = String(ms)
        return String(repeating: "0", count: max(0, 15 - digits.count)) + digits + "-" + String(format: "%04x", counter) + "-" + device
    }

    static func parseHLC(_ s: String) -> (ms: Int64, counter: UInt16, device: String)? {
        let parts = s.split(separator: "-", maxSplits: 2, omittingEmptySubsequences: false)
        guard parts.count == 3, parts[0].count == 15, parts[1].count == 4, !parts[2].isEmpty,
              parts[0].allSatisfy(\.isASCII), parts[1].allSatisfy(\.isASCII),
              let ms = Int64(parts[0]), ms >= 0, let counter = UInt16(parts[1], radix: 16) else { return nil }
        return (ms, counter, String(parts[2]))
    }

    private static func lastHLC(_ db: Database) throws -> (Int64, UInt16)? {
        guard let raw = try db.one("SELECT value FROM sync_meta WHERE key='last_hlc'", map: { $0.string(0) }),
              let p = parseHLC(raw) else { return nil }
        return (p.ms, p.counter)
    }

    private static func save(_ db: Database, _ hlc: String) throws -> String {
        try db.run("INSERT OR REPLACE INTO sync_meta(key,value) VALUES('last_hlc',?)", hlc)
        return hlc
    }

    /// Advances the local clock for a local change.
    static func next(_ db: Database, device: String, now: Int64 = nowMs()) throws -> String {
        var ms = max(now, 0)
        var counter: UInt16 = 0
        if let (lastMs, lastCounter) = try lastHLC(db), ms <= lastMs {
            ms = lastMs
            if lastCounter == 0xffff { ms += 1 } else { counter = lastCounter + 1 }
        }
        return try save(db, formatHLC(ms, counter, device))
    }

    /// Advances the local clock past a remote value.
    static func observe(_ db: Database, device: String, remote: String, now: Int64 = nowMs()) throws -> String {
        guard let rem = parseHLC(remote) else { throw ToriError("invalid remote HLC \(remote)") }
        let last = try lastHLC(db)
        var ms = max(max(now, 0), rem.ms)
        if let last { ms = max(ms, last.0) }
        var counter: UInt16 = 0
        func bump(_ c: UInt16) { if c == 0xffff { ms += 1; counter = 0 } else { counter = c + 1 } }
        if let last, ms == last.0, ms == rem.ms {
            bump(max(last.1, rem.counter))
        } else if let last, ms == last.0 {
            bump(last.1)
        } else if ms == rem.ms {
            bump(rem.counter)
        }
        return try save(db, formatHLC(ms, counter, device))
    }
}
