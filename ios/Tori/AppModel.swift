import CloudKit
import SwiftUI
import ToriKit
import UIKit

/// The font choices, matching the Mac's Settings › Text.
enum PostFontChoice: String, CaseIterable, Identifiable {
    case system, serif, rounded, mono

    var id: String { rawValue }

    var title: String {
        switch self {
        case .system: "System"
        case .serif: "Serif"
        case .rounded: "Rounded"
        case .mono: "Mono"
        }
    }

    var design: Font.Design {
        switch self {
        case .system: .default
        case .serif: .serif
        case .rounded: .rounded
        case .mono: .monospaced
        }
    }
}

/// The library, its counts and iCloud sync, shared by every screen.
@MainActor @Observable
final class AppModel {
    nonisolated static let minFontSize = 12.0
    nonisolated static let maxFontSize = 24.0
    nonisolated static let defaultFontSize = 15.0
    private static let fontKey = "postFont"
    private static let fontSizeKey = "postFontSize"

    let store: Store
    private(set) var counts = Counts()
    private(set) var tags: [Tag] = []
    private(set) var tagsByID: [String: Tag] = [:]
    private(set) var tagTree: [TagNode] = []
    /// The Mac's name and avatars, for showing who wrote what.
    private(set) var profile = Profile()
    /// The agents a post can mention, as far as this device knows: the
    /// built-in one, and those with an avatar in the Mac's profile.
    private(set) var agents: Set<String> = ["pi"]
    /// The font and text size of posts and the composer, set in Settings.
    private(set) var font: PostFontChoice
    private(set) var fontSize: Double
    /// Dynamic Type's size once it changes while the app is open, so posts on
    /// screen follow it.
    private var typeSize: UIContentSizeCategory?
    /// Bumped on every change, so open lists reload.
    private(set) var revision = 0
    var failure: String?

    let sync: SyncModel

    init() {
        let defaults = UserDefaults.standard
        font = PostFontChoice(rawValue: defaults.string(forKey: Self.fontKey) ?? "") ?? .system
        let savedSize = defaults.double(forKey: Self.fontSizeKey)
        fontSize = (Self.minFontSize...Self.maxFontSize).contains(savedSize) ? savedSize : Self.defaultFontSize
        do {
            store = try Store.standard()
        } catch {
            fatalError("Tori can't open its library: \(error.localizedDescription)")
        }
        sync = SyncModel(store: store)
        try? store.cleanup()
        reload()
        NotificationCenter.default.addObserver(forName: Store.didChange, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.reload()
                self?.sync.soon()
            }
        }
        NotificationCenter.default.addObserver(forName: UIContentSizeCategory.didChangeNotification, object: nil, queue: .main) { [weak self] note in
            let size = note.userInfo?[UIContentSizeCategory.newValueUserInfoKey] as? UIContentSizeCategory
            MainActor.assumeIsolated { self?.typeSize = size }
        }
        sync.onRemoteChange = { [weak self] in self?.reload() }
        // The share extension runs beside an open app on iPad.
        CFNotificationCenterAddObserver(CFNotificationCenterGetDarwinNotifyCenter(), nil, { _, _, _, _, _ in
            NotificationCenter.default.post(name: AppModel.shared, object: nil)
        }, ShareInbox.notification as CFString, nil, .deliverImmediately)
        NotificationCenter.default.addObserver(forName: AppModel.shared, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.importShared() }
        }
    }

    private nonisolated static let shared = Notification.Name("ToriShared")
    @ObservationIgnored private var importing: Task<Void, Never>?
    /// Shared posts that couldn't be added. They stay in the inbox, but are
    /// reported once a launch.
    @ObservationIgnored private var failedShares: Set<String> = []

    /// Adds what other apps shared with the extension to the library.
    @discardableResult
    func importShared() -> Task<Void, Never> {
        let before = importing
        let task = Task { [store] in
            await before?.value
            guard let inbox = ShareInbox.standard() else { return }
            for id in inbox.pending() {
                do {
                    try await Task.detached(priority: .userInitiated) {
                        try inbox.move(id, to: store, attachment: NewAttachment.shared)
                    }.value
                } catch {
                    if failedShares.insert(id).inserted { failure = error.localizedDescription }
                }
            }
        }
        importing = task
        return task
    }

    func reload() {
        counts = (try? store.counts()) ?? counts
        tags = (try? store.tags()) ?? tags
        tagsByID = Dictionary(tags.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        tagTree = Tags.tree(tags)
        let fetched = store.profile()
        if fetched != profile {
            profile = fetched
            agents = Set(fetched.agentAvatars.keys.map { $0.lowercased() }).union(["pi"])
        }
        revision += 1
    }

    func nestedCount(of tag: Tag) -> Int {
        tags.filter { Tags.isNested($0.name, under: tag.name) }.count
    }

    func setFont(_ choice: PostFontChoice) {
        guard choice != font else { return }
        font = choice
        UserDefaults.standard.set(choice.rawValue, forKey: Self.fontKey)
    }

    func setFontSize(_ size: Double) {
        let next = min(max(size.rounded(), Self.minFontSize), Self.maxFontSize)
        guard next != fontSize else { return }
        fontSize = next
        UserDefaults.standard.set(next, forKey: Self.fontSizeKey)
    }

    /// A post or composer font, scaled with the text size setting and
    /// Dynamic Type. `offset` and `scale` mirror the Mac's CSS sizes.
    func postFont(offset: CGFloat = 0, scale: CGFloat = 1, weight: Font.Weight = .regular, code: Bool = false) -> Font {
        let base = max(1, (CGFloat(fontSize) + offset) * scale)
        return .system(size: scaled(base), weight: weight, design: code ? .monospaced : font.design)
    }

    /// Extra line spacing proportional to the chosen text size.
    func scaledSpacing(_ value: CGFloat) -> CGFloat {
        let ratio = CGFloat(fontSize) / Self.defaultFontSize
        return scaled(value * ratio)
    }

    private func scaled(_ value: CGFloat) -> CGFloat {
        UIFontMetrics(forTextStyle: .body)
            .scaledValue(for: value, compatibleWith: typeSize.map { UITraitCollection(preferredContentSizeCategory: $0) })
    }

    /// Runs a change and shows what went wrong, if anything.
    func perform(_ action: () throws -> Void) {
        do {
            try action()
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// Keeps this library in step with iCloud while sync is on: when the app
/// opens or comes back, once a minute while it is open, and soon after
/// every change made here.
@MainActor @Observable
final class SyncModel {
    private let store: Store
    private(set) var enabled: Bool
    private(set) var running = false
    private(set) var lastSync: Date?
    private(set) var error: String?
    /// A few words for the toolbar, shown for a moment when sync starts
    /// failing; syncs that work say nothing.
    private(set) var notice: Notice?
    @ObservationIgnored private var hideNotice: Task<Void, Never>?
    @ObservationIgnored private var remoteChanges = 0
    @ObservationIgnored private var subscribed = false
    var onRemoteChange: () -> Void = {}

    @ObservationIgnored private var transport: CloudTransport?
    @ObservationIgnored private var pending: Task<Void, Never>?
    @ObservationIgnored private var timer: Timer?
    @ObservationIgnored private var again = false

    private static let enabledKey = "iCloudSyncEnabled"
    nonisolated static let container = "iCloud.me.limboy.tori"
    nonisolated static let subscriptionID = "tori-zone-changes"
    nonisolated static let tagsSubscriptionID = "tori-tags-zone-changes"
    /// Development or Production, as this build is signed. The library
    /// remembers it with the account, so a build signed for the other one
    /// won't mix the two.
    static let environment = CloudEntitlement.environment

    /// Whether this build is signed for iCloud.
    let available = CloudEntitlement.available

    init(store: Store) {
        self.store = store
        enabled = available && UserDefaults.standard.bool(forKey: SyncModel.enabledKey)
    }

    private var cloud: CloudTransport {
        // CloudKit is only touched once the user turns sync on.
        if let transport { return transport }
        let made = ICloudTransport(container: SyncModel.container, environment: SyncModel.environment)
        transport = made
        return made
    }

    func setEnabled(_ on: Bool) {
        if on {
            run(enable: true)
        } else {
            enabled = false
            UserDefaults.standard.set(false, forKey: SyncModel.enabledKey)
            error = nil
            lastSync = nil
        }
    }

    /// The app is in front: sync now, then every minute.
    func activate() {
        now()
        timer?.invalidate()
        timer = Timer.scheduledTimer(withTimeInterval: 60, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.now() }
        }
    }

    func deactivate() {
        timer?.invalidate()
        timer = nil
    }

    func now() {
        if enabled { run(enable: false) }
    }

    /// Syncs a moment after a local change, once typing settles.
    func soon() {
        guard enabled else { return }
        pending?.cancel()
        pending = Task { [weak self] in
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled else { return }
            self?.now()
        }
    }

    /// Waits for a full pass, for pull to refresh and change notifications;
    /// says whether it brought in changes.
    @discardableResult
    func refresh() async -> Bool {
        guard enabled else { return false }
        let before = remoteChanges
        now()
        while running { try? await Task.sleep(for: .milliseconds(150)) }
        return remoteChanges != before
    }

    /// Asks CloudKit to wake the app when another device changes either zone,
    /// once a launch, after a sync has made sure the zones exist.
    private func subscribe() {
        guard !subscribed else { return }
        subscribed = true
        let postsSub = CKRecordZoneSubscription(zoneID: CKRecordZone.ID(zoneName: "Tori"), subscriptionID: SyncModel.subscriptionID)
        let postsInfo = CKSubscription.NotificationInfo()
        postsInfo.shouldSendContentAvailable = true
        postsSub.notificationInfo = postsInfo

        let tagsSub = CKRecordZoneSubscription(zoneID: CKRecordZone.ID(zoneName: "ToriTags"), subscriptionID: SyncModel.tagsSubscriptionID)
        let tagsInfo = CKSubscription.NotificationInfo()
        tagsInfo.shouldSendContentAvailable = true
        tagsSub.notificationInfo = tagsInfo

        Task {
            do {
                _ = try await CKContainer(identifier: SyncModel.container).privateCloudDatabase
                    .modifySubscriptions(saving: [postsSub, tagsSub], deleting: [])
            } catch {
                // The minute timer still syncs; try again next launch.
                subscribed = false
            }
        }
    }

    private func run(enable: Bool) {
        guard available else { return }
        if running {
            again = true
            return
        }
        running = true
        let wasFailing = error != nil
        error = nil
        let run = SyncRun(store: store, cloud: cloud)
        Task {
            do {
                try await run.sync(enable: enable ? { [weak self] in
                    // Linked to the account: remember sync is on.
                    DispatchQueue.main.async {
                        self?.enabled = true
                        UserDefaults.standard.set(true, forKey: SyncModel.enabledKey)
                    }
                } : nil)
                lastSync = Date()
                subscribe()
            } catch {
                self.error = error.localizedDescription
                if !wasFailing { announce(.paused) }
            }
            running = false
            if run.changed {
                remoteChanges += 1
                onRemoteChange()
            }
            if again {
                again = false
                now()
            }
        }
    }

    private func announce(_ notice: Notice) {
        self.notice = notice
        hideNotice?.cancel()
        hideNotice = Task { [weak self] in
            try? await Task.sleep(for: .seconds(3))
            guard !Task.isCancelled else { return }
            self?.notice = nil
        }
    }

    enum Notice {
        case paused
    }
}
