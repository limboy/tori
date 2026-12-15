import Foundation
import SQLite3

public struct ToriError: LocalizedError, Equatable {
    public let message: String
    public init(_ message: String) { self.message = message }
    public var errorDescription: String? { message }
}

private let transient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)

/// A row of a query, read by column index.
struct Row {
    let stmt: OpaquePointer

    func int64(_ i: Int32) -> Int64 { sqlite3_column_int64(stmt, i) }
    func int(_ i: Int32) -> Int { Int(sqlite3_column_int64(stmt, i)) }
    func bool(_ i: Int32) -> Bool { sqlite3_column_int64(stmt, i) != 0 }
    func string(_ i: Int32) -> String {
        guard let text = sqlite3_column_text(stmt, i) else { return "" }
        return String(cString: text)
    }
    func optionalInt64(_ i: Int32) -> Int64? {
        sqlite3_column_type(stmt, i) == SQLITE_NULL ? nil : sqlite3_column_int64(stmt, i)
    }
}

/// One SQLite connection. The store serializes every use of it.
final class Database {
    private var handle: OpaquePointer?

    init(path: String) throws {
        let flags = SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX
        guard sqlite3_open_v2(path, &handle, flags, nil) == SQLITE_OK else {
            let message = handle.map { String(cString: sqlite3_errmsg($0)) } ?? "cannot open the library"
            sqlite3_close(handle)
            throw ToriError(message)
        }
        sqlite3_busy_timeout(handle, 5000)
        // Counted in SQL for the Tasks view, as the Mac app does.
        sqlite3_create_function_v2(handle, "open_tasks", 1, SQLITE_UTF8 | SQLITE_DETERMINISTIC, nil, { ctx, _, args in
            guard let value = args?[0], let text = sqlite3_value_text(value) else {
                sqlite3_result_int64(ctx, 0)
                return
            }
            sqlite3_result_int64(ctx, Int64(Tasks.openCount(String(cString: text))))
        }, nil, nil, nil)
        try exec("PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA synchronous=NORMAL;")
    }

    deinit { sqlite3_close_v2(handle) }

    private func error() -> ToriError { ToriError(String(cString: sqlite3_errmsg(handle))) }

    func exec(_ sql: String) throws {
        guard sqlite3_exec(handle, sql, nil, nil, nil) == SQLITE_OK else { throw error() }
    }

    private func prepare(_ sql: String, _ args: [Any?]) throws -> OpaquePointer {
        var stmt: OpaquePointer?
        guard sqlite3_prepare_v2(handle, sql, -1, &stmt, nil) == SQLITE_OK, let stmt else { throw error() }
        for (index, value) in args.enumerated() {
            let i = Int32(index + 1)
            switch value {
            case nil: sqlite3_bind_null(stmt, i)
            case let v as Int: sqlite3_bind_int64(stmt, i, Int64(v))
            case let v as Int64: sqlite3_bind_int64(stmt, i, v)
            case let v as Bool: sqlite3_bind_int64(stmt, i, v ? 1 : 0)
            case let v as String: sqlite3_bind_text(stmt, i, v, -1, transient)
            case let v as Double: sqlite3_bind_double(stmt, i, v)
            default:
                sqlite3_finalize(stmt)
                throw ToriError("unsupported SQL value \(String(describing: value))")
            }
        }
        return stmt
    }

    /// Runs a statement and returns the number of rows it changed.
    @discardableResult
    func run(_ sql: String, _ args: Any?...) throws -> Int {
        try run(sql, args: args)
    }

    @discardableResult
    func run(_ sql: String, args: [Any?]) throws -> Int {
        let stmt = try prepare(sql, args)
        defer { sqlite3_finalize(stmt) }
        var code = sqlite3_step(stmt)
        while code == SQLITE_ROW { code = sqlite3_step(stmt) }
        guard code == SQLITE_DONE else { throw error() }
        return Int(sqlite3_changes(handle))
    }

    func query<T>(_ sql: String, _ args: Any?..., map: (Row) throws -> T) throws -> [T] {
        try query(sql, args: args, map: map)
    }

    func query<T>(_ sql: String, args: [Any?], map: (Row) throws -> T) throws -> [T] {
        let stmt = try prepare(sql, args)
        defer { sqlite3_finalize(stmt) }
        var out: [T] = []
        while true {
            let code = sqlite3_step(stmt)
            if code == SQLITE_DONE { break }
            guard code == SQLITE_ROW else { throw error() }
            out.append(try map(Row(stmt: stmt)))
        }
        return out
    }

    func one<T>(_ sql: String, _ args: Any?..., map: (Row) throws -> T) throws -> T? {
        try query(sql, args: args, map: map).first
    }

    /// Commits what body does, or rolls it all back if it throws.
    func transaction<T>(_ body: () throws -> T) throws -> T {
        try exec("BEGIN IMMEDIATE")
        do {
            let result = try body()
            try exec("COMMIT")
            return result
        } catch {
            try? exec("ROLLBACK")
            throw error
        }
    }
}

func placeholders(_ n: Int) -> String {
    Array(repeating: "?", count: n).joined(separator: ",")
}
