import Foundation
import MachO

/// Whether this build may use the iCloud container. CloudKit raises an
/// exception, which no Swift code can catch, when the app lacks it.
enum CloudEntitlement {
    static let available: Bool = {
        guard let entitlements = signedEntitlements() else { return false }
        let value = entitlements["com.apple.developer.icloud-services"]
        let services = (value as? String).map { [$0] } ?? value as? [String] ?? []
        let containers = entitlements["com.apple.developer.icloud-container-identifiers"] as? [String] ?? []
        return (services.contains("CloudKit") || services.contains("*")) && containers.contains(SyncModel.container)
    }()

    /// A device build is signed with what its provisioning profile grants,
    /// which the bundle carries as embedded.mobileprovision. A simulator build
    /// has no profile: Xcode links its entitlements into the executable's
    /// __TEXT,__entitlements section.
    private static func signedEntitlements() -> [String: Any]? {
        #if targetEnvironment(simulator)
        for i in 0..<_dyld_image_count() {
            guard let header = _dyld_get_image_header(i), header.pointee.filetype == UInt32(MH_EXECUTE) else { continue }
            var size: UInt = 0
            let bytes = header.withMemoryRebound(to: mach_header_64.self, capacity: 1) {
                getsectiondata($0, "__TEXT", "__entitlements", &size)
            }
            guard let bytes, size > 0 else { return nil }
            return plist(Data(bytes: bytes, count: Int(size)))
        }
        return nil
        #else
        guard let url = Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision"),
              let signed = try? Data(contentsOf: url),
              // The profile is a property list in a CMS envelope.
              let start = signed.range(of: Data("<?xml".utf8)),
              let end = signed.range(of: Data("</plist>".utf8), in: start.lowerBound..<signed.endIndex),
              let profile = plist(signed[start.lowerBound..<end.upperBound]) else {
            // App Store builds carry no profile and are always signed for iCloud.
            return Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision") == nil
                ? ["com.apple.developer.icloud-services": ["CloudKit"],
                   "com.apple.developer.icloud-container-identifiers": [SyncModel.container]]
                : nil
        }
        return profile["Entitlements"] as? [String: Any]
        #endif
    }

    private static func plist(_ data: Data) -> [String: Any]? {
        (try? PropertyListSerialization.propertyList(from: data, format: nil)) as? [String: Any]
    }
}
