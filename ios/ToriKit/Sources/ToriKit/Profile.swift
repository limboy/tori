import Foundation

/// How the Mac's posts look on other devices: the user's name and avatar,
/// and the avatars of the agents that reply. The Mac uploads it to a zone of
/// its own; this library keeps the last one it fetched.
public struct Profile: Codable, Equatable, Sendable {
    /// Empty when the user set none: show "You".
    public var username = ""
    /// A small square PNG.
    public var avatar: Data?
    /// Agent avatars by name; agents without one aren't here.
    public var agentAvatars: [String: Data] = [:]

    public init() {}
}

/// The record's payload: avatars are indexes into its assets, -1 for none.
struct CloudProfile: Decodable {
    struct Agent: Decodable {
        var name: String
        var avatar: Int
    }
    var version: Int
    var username: String?
    var avatar: Int
    var agents: [Agent]?

    func profile(images: [URL]) throws -> Profile {
        guard version == 1 else { throw ToriError("Update Tori to show the Mac’s profile.") }
        func image(_ i: Int) -> Data? {
            guard images.indices.contains(i), let data = try? Data(contentsOf: images[i]), data.count <= 512 << 10 else { return nil }
            return data
        }
        var out = Profile()
        out.username = String((username ?? "").prefix(40))
        out.avatar = image(avatar)
        for agent in agents ?? [] {
            if let data = image(agent.avatar) { out.agentAvatars[agent.name] = data }
        }
        return out
    }
}

extension Store {
    /// The profile last fetched from the Mac, or an empty one.
    public func profile() -> Profile {
        (try? locked { try readMeta("profile", as: Profile.self) }) ?? Profile()
    }
}
