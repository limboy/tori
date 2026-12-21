import Foundation
import Security
import ToriCloud

// CKContainer can raise an Objective-C exception in unprovisioned builds.
// Inspect the signed process before constructing anything from CloudKit.
func makeCloud() throws -> any Cloud {
    #if os(macOS)
    guard let task = SecTaskCreateFromSelf(nil) else { throw NativeError.unsupported }
    func entitlement(_ key: String) -> Any? {
        SecTaskCopyValueForEntitlement(task, ("com.apple.developer." + key) as CFString, nil)
    }
    guard let services = entitlement("icloud-services") as? [String], services.contains("CloudKit"),
          let ids = entitlement("icloud-container-identifiers") as? [String], let id = ids.first,
          let environment = entitlement("icloud-container-environment") as? String else {
        throw NativeError.unsupported
    }
    return Bridge(id: id, environment: environment)
    #else
    throw NativeError.unsupported
    #endif
}

final class Bridge: Cloud {
    private let id: String
    private let environment: String
    // The Go service serializes calls and only asks for an account after opt-in.
    private lazy var client = ToriCloud(identifier: id, environment: environment)

    init(id: String, environment: String) {
        self.id = id
        self.environment = environment
    }

    func account() async throws -> String { try await client.account() }

    func fetch(account: String, token: Data, directory: String) async throws -> Page {
        guard let page = try await client.fetch(account: account, token: token, directory: URL(fileURLWithPath: directory)) else {
            return Page(more: false, expired: true)
        }
        let records = page.entries.map {
            Record(name: $0.name, payload: $0.payload, assets: $0.assets.map(\.path), system: $0.system)
        }
        return Page(records: records, token: page.token, more: page.more, expired: false)
    }

    func saveProfile(account: String, record: Record) async throws {
        try await client.saveProfile(account: account, payload: record.payload,
                                     assets: record.assets.map { URL(fileURLWithPath: $0) })
    }

    func save(account: String, record: Record) async throws -> Data {
        try await client.save(account: account, name: record.name, payload: record.payload,
                              assets: record.assets.map { URL(fileURLWithPath: $0) }, system: record.system)
    }

    func fetchTags(account: String, token: Data) async throws -> Page {
        guard let page = try await client.fetchTags(account: account, token: token) else {
            return Page(more: false, expired: true)
        }
        let records = page.entries.map {
            Record(name: $0.name, payload: $0.payload, assets: [], system: $0.system)
        }
        return Page(records: records, token: page.token, more: page.more, expired: false)
    }

    func saveTag(account: String, record: Record) async throws -> Data {
        try await client.saveTag(account: account, name: record.name, payload: record.payload, system: record.system)
    }
}
