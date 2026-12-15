import Foundation
import MachO

/// What this build is signed for. CloudKit raises an exception, which no
/// Swift code can catch, when the app lacks the iCloud entitlement, and it
/// picks Development or Production from the signed entitlements alone.
enum CloudEntitlement {
    private static let signed = signedEntitlements()

    /// Whether this build may use the iCloud container.
    static let available: Bool = {
        guard let entitlements = signed else { return false }
        let value = entitlements["com.apple.developer.icloud-services"]
        let services = (value as? String).map { [$0] } ?? value as? [String] ?? []
        let containers = entitlements["com.apple.developer.icloud-container-identifiers"] as? [String] ?? []
        return (services.contains("CloudKit") || services.contains("*")) && containers.contains(SyncModel.container)
    }()

    /// The CloudKit environment the build is signed for: the one project.yml
    /// sets per configuration, else Development for builds signed for
    /// debugging and Production for the rest, as CloudKit decides.
    static let environment: String = {
        if let one = signed?["com.apple.developer.icloud-container-environment"] as? String {
            return one
        }
        return signed?["get-task-allow"] as? Bool == true ? "Development" : "Production"
    }()

    /// The entitlements the running executable is signed with.
    private static func signedEntitlements() -> [String: Any]? {
        guard let header = executableHeader() else { return nil }
        #if targetEnvironment(simulator)
        // A simulator build has no profile: Xcode links its entitlements into
        // the executable's __TEXT,__entitlements section.
        var size: UInt = 0
        guard let bytes = getsectiondata(header, "__TEXT", "__entitlements", &size), size > 0 else { return nil }
        return plist(Data(bytes: bytes, count: Int(size)))
        #else
        // A device build carries them in its code signature: a superblob of
        // big-endian blobs, one of which is the entitlements plist.
        guard let signature = codeSignature(header), let url = Bundle.main.executableURL,
              let file = try? FileHandle(forReadingFrom: url) else { return nil }
        defer { try? file.close() }
        guard (try? file.seek(toOffset: UInt64(signature.offset))) != nil,
              let blob = try? file.read(upToCount: Int(signature.size)), blob.count == Int(signature.size),
              word(blob, 0) == 0xfade0cc0 else { return nil }
        let count = Int(word(blob, 8))
        for i in 0..<count {
            let index = 12 + i * 8
            guard index + 8 <= blob.count else { return nil }
            let offset = Int(word(blob, index + 4))
            guard word(blob, index) == 5, offset + 8 <= blob.count, word(blob, offset) == 0xfade7171 else { continue }
            let end = offset + Int(word(blob, offset + 4))
            guard end <= blob.count else { return nil }
            return plist(blob.subdata(in: offset + 8..<end))
        }
        return nil
        #endif
    }

    private static func executableHeader() -> UnsafePointer<mach_header_64>? {
        for i in 0..<_dyld_image_count() {
            guard let header = _dyld_get_image_header(i), header.pointee.filetype == UInt32(MH_EXECUTE) else { continue }
            return UnsafeRawPointer(header).assumingMemoryBound(to: mach_header_64.self)
        }
        return nil
    }

    #if !targetEnvironment(simulator)
    /// Where LC_CODE_SIGNATURE puts the signature in the executable file.
    private static func codeSignature(_ header: UnsafePointer<mach_header_64>) -> (offset: UInt32, size: UInt32)? {
        var command = UnsafeRawPointer(header).advanced(by: MemoryLayout<mach_header_64>.size)
        for _ in 0..<header.pointee.ncmds {
            let load = command.load(as: load_command.self)
            if load.cmd == UInt32(LC_CODE_SIGNATURE) {
                let data = command.load(as: linkedit_data_command.self)
                return (data.dataoff, data.datasize)
            }
            command = command.advanced(by: Int(load.cmdsize))
        }
        return nil
    }

    private static func word(_ data: Data, _ offset: Int) -> UInt32 {
        data.subdata(in: offset..<offset + 4).withUnsafeBytes { UInt32(bigEndian: $0.loadUnaligned(as: UInt32.self)) }
    }
    #endif

    private static func plist(_ data: Data) -> [String: Any]? {
        (try? PropertyListSerialization.propertyList(from: data, format: nil)) as? [String: Any]
    }
}
