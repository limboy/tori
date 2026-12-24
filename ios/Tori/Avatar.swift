import SwiftUI
import ToriKit

/// Who wrote a post, as the Mac shows it: the user's name and avatar from
/// the Mac's profile, or an agent's.
struct Identity {
    let name: String
    let image: Data?
    let agent: Bool

    init(_ post: Post, profile: Profile) {
        agent = !post.author.isEmpty
        if agent {
            name = post.author
            image = profile.agentAvatars[post.author]
        } else {
            name = profile.username.isEmpty ? String(localized: "You") : profile.username
            image = profile.avatar
        }
    }

    /// The feed distinguishes comments on a post from replies to a comment.
    static func headline(_ post: Post, profile: Profile) -> String {
        if !post.author.isEmpty { return "@" + post.author }
        if post.isReply {
            return post.ref?.isReply == false ? String(localized: "Comment") : String(localized: "Reply")
        }
        return profile.username.isEmpty ? String(localized: "You") : profile.username
    }
}

/// A round avatar: the picture when there is one, else the name's first
/// letter on a color, the Mac's for the same name.
struct Avatar: View {
    let identity: Identity
    var size: CGFloat = 28
    /// Grows a little with the text beside it.
    @ScaledMetric private var scale = 1.0
    private static let pictures = NSCache<NSData, UIImage>()

    private static let colors: [Color] = [0x6b5bd0, 0x2f7f8f, 0xb5532f, 0x93601b, 0x3a7d5c, 0x5f7fa8, 0xa8457a, 0x4b6b2f].map(Color.init(hex:))

    private var color: Color {
        guard identity.agent else { return Color(hex: 0x426c91) }
        if identity.name == "pi" { return Color(hex: 0x1b1b1d) }
        // The Mac's string hash, over UTF-16 code units, so both agree.
        var h: UInt32 = 0
        for unit in identity.name.utf16 { h = h &* 31 &+ UInt32(unit) }
        return Self.colors[Int(h % UInt32(Self.colors.count))]
    }

    /// The picture, decoded once however many posts show it.
    private var picture: UIImage? {
        guard let data = identity.image as NSData? else { return nil }
        if let cached = Self.pictures.object(forKey: data) { return cached }
        guard let image = UIImage(data: data as Data) else { return nil }
        Self.pictures.setObject(image, forKey: data)
        return image
    }

    private var letter: String {
        if identity.agent && identity.name == "pi" { return "π" }
        let trimmed = identity.name.trimmingCharacters(in: .whitespaces)
        return trimmed.first.map { String($0).uppercased() } ?? (identity.agent ? "@" : "Y")
    }

    var body: some View {
        let size = size * min(max(scale, 1), 1.5)
        Group {
            if let image = picture {
                Image(uiImage: image)
                    .resizable()
                    .scaledToFill()
            } else {
                color.overlay {
                    Text(letter)
                        .font(.system(size: size * 0.49, weight: .semibold))
                        .foregroundStyle(.white)
                }
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .overlay(Circle().strokeBorder(.primary.opacity(0.1), lineWidth: 1))
        .accessibilityHidden(true)
    }
}

extension Color {
    init(hex: Int) {
        self.init(red: Double((hex >> 16) & 0xff) / 255, green: Double((hex >> 8) & 0xff) / 255, blue: Double(hex & 0xff) / 255)
    }
}
