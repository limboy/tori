import CloudKit
import Foundation

/// Private zone transport shared by the Mac bridge and future iOS clients.
/// The caller persists system fields with each post and the token per library.
public final class ToriCloud {
    private let container: CKContainer
    private let scope: String
    private let zone = CKRecordZone(zoneName: "Tori")
    /// The Mac's profile and agents, for the other devices to show. A zone
    /// of its own, which clients that sync only posts never read; it reuses
    /// the post record type, so the schema needs nothing new.
    private let profileZone = CKRecordZone(zoneName: "ToriProfile")
    private let profileName = "profile"
    private let tagsZone = CKRecordZone(zoneName: "ToriTags")
    private let type = "ToriPost"

    public init(identifier: String, environment: String) {
        container = CKContainer(identifier: identifier)
        scope = identifier + "/" + environment + "/"
    }

    public func account() async throws -> String {
        guard try await container.accountStatus() == .available else {
            throw failure("Sign in to iCloud and allow Tori to use iCloud.")
        }
        return scope + (try await container.userRecordID()).recordName
    }

    private func database(_ expected: String) async throws -> CKDatabase {
        guard try await account() == expected else {
            throw failure("The iCloud account changed. Switch back to resume sync.")
        }
        try Task.checkCancellation()
        return container.privateCloudDatabase
    }

    public struct Entry {
        public let name: String
        public let payload: Data
        public let assets: [URL]
        public let system: Data
    }

    public struct Page {
        public let entries: [Entry]
        public let token: Data
        public let more: Bool
    }

    /// An expired token returns nil. Start again with an empty token.
    public func fetch(account: String, token: Data, directory: URL) async throws -> Page? {
        try await changes(in: zone, account: account, token: token, directory: directory)
    }

    /// The profile record when it changed since `token`; an expired token
    /// returns nil, as for posts.
    public func fetchProfile(account: String, token: Data, directory: URL) async throws -> Page? {
        try await changes(in: profileZone, account: account, token: token, directory: directory)
    }

    /// Tag records changed since `token`; an expired token returns nil.
    public func fetchTags(account: String, token: Data) async throws -> Page? {
        try await changes(in: tagsZone, account: account, token: token, directory: nil)
    }

    /// Replaces the profile record: the Mac is its only writer, so the last
    /// save wins and needs no record metadata.
    public func saveProfile(account: String, payload: Data, assets: [URL]) async throws {
        let db = try await database(account)
        _ = try await db.save(profileZone)
        let record = CKRecord(recordType: type, recordID: CKRecord.ID(recordName: profileName, zoneID: profileZone.zoneID))
        record["payload"] = payload
        record["files"] = assets.isEmpty ? nil : assets.map { CKAsset(fileURL: $0) }
        let result = try await db.modifyRecords(saving: [record], deleting: [], savePolicy: .allKeys)
        _ = try result.saveResults[record.recordID]?.get()
    }

    private func changes(in zone: CKRecordZone, account: String, token: Data, directory: URL?) async throws -> Page? {
        let db = try await database(account)
        var cursor: CKServerChangeToken?
        if token.isEmpty {
            _ = try await db.save(zone)
        } else {
            cursor = try NSKeyedUnarchiver.unarchivedObject(ofClass: CKServerChangeToken.self, from: token)
        }
        do {
            let page = try await db.recordZoneChanges(inZoneWith: zone.zoneID, since: cursor, resultsLimit: 25)
            // All clients use payload tombstones. A hard delete has no revision.
            guard page.deletions.isEmpty else {
                throw failure("Unexpected permanent removal from the Tori zone. Sync paused.")
            }
            var entries: [Entry] = []
            for result in page.modificationResultsByID.values {
                let record = try result.get().record
                guard record.recordType == type, let payload = record["payload"] as? Data else {
                    throw failure("Unrecognized Tori record. Check for an app update.")
                }
                let rawAssets = record["files"] as? [CKAsset] ?? []
                let files: [URL]
                if let directory {
                    files = try rawAssets.map { asset in
                        guard let source = asset.fileURL else { throw failure("Missing iCloud attachment.") }
                        let target = directory.appendingPathComponent(UUID().uuidString)
                        try FileManager.default.copyItem(at: source, to: target)
                        return target
                    }
                } else if !rawAssets.isEmpty {
                    throw failure("Unexpected attachment in record.")
                } else {
                    files = []
                }
                entries.append(Entry(name: record.recordID.recordName, payload: payload,
                                     assets: files, system: fields(record)))
            }
            try Task.checkCancellation()
            let next = try NSKeyedArchiver.archivedData(withRootObject: page.changeToken, requiringSecureCoding: true)
            return Page(entries: entries, token: next, more: page.moreComing)
        } catch let error as CKError where error.code == .changeTokenExpired && !token.isEmpty {
            return nil
        }
    }

    public func save(account: String, name: String, payload: Data, assets: [URL], system: Data) async throws -> Data {
        try await save(in: zone, account: account, name: name, payload: payload, assets: assets, system: system)
    }

    public func saveTag(account: String, name: String, payload: Data, system: Data) async throws -> Data {
        try await save(in: tagsZone, account: account, name: name, payload: payload, assets: [], system: system)
    }

    private func save(in zone: CKRecordZone, account: String, name: String, payload: Data, assets: [URL], system: Data) async throws -> Data {
        let db = try await database(account)
        if system.isEmpty && zone != self.zone {
            _ = try await db.save(zone)
        }
        let id = CKRecord.ID(recordName: name, zoneID: zone.zoneID)
        let record: CKRecord
        if system.isEmpty {
            record = CKRecord(recordType: type, recordID: id)
        } else {
            let coder = try NSKeyedUnarchiver(forReadingFrom: system)
            defer { coder.finishDecoding() }
            coder.requiresSecureCoding = true
            guard let decoded = CKRecord(coder: coder), decoded.recordID == id, decoded.recordType == type else {
                throw failure("Invalid CloudKit record metadata.")
            }
            record = decoded
        }
        record["payload"] = payload
        record["files"] = assets.isEmpty ? nil : assets.map { CKAsset(fileURL: $0) }
        // A racing edit fails the conditional write. The next pull merges it.
        let result = try await db.modifyRecords(saving: [record], deleting: [], savePolicy: .ifServerRecordUnchanged)
        guard let saved = result.saveResults[id] else { throw failure("Missing CloudKit save result.") }
        return fields(try saved.get())
    }

    private func fields(_ record: CKRecord) -> Data {
        let coder = NSKeyedArchiver(requiringSecureCoding: true)
        record.encodeSystemFields(with: coder)
        coder.finishEncoding()
        return coder.encodedData
    }

    private func failure(_ description: String) -> NSError {
        NSError(domain: "ToriCloud", code: 1, userInfo: [NSLocalizedDescriptionKey: description])
    }
}
