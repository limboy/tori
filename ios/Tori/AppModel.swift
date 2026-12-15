import CloudKit
import SwiftUI
import ToriKit

/// The library, its counts and iCloud sync, shared by every screen.
@MainActor @Observable
final class AppModel {
    let store: Store
    private(set) var counts = Counts()
    /// The Mac's name and avatars, for showing who wrote what.
    private(set) var profile = Profile()
    /// Bumped on every change, so open lists reload.
    private(set) var revision = 0
    var failure: String?

    let sync: SyncModel

    init() {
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
        sync.onRemoteChange = { [weak self] in self?.reload() }
    }

    func reload() {
        counts = (try? store.counts()) ?? counts
        let fetched = store.profile()
        if fetched != profile { profile = fetched }
        revision += 1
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

    /// Waits for a full pass, for pull to refresh.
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

    /// Asks CloudKit to wake the app when another device changes the zone,
    /// once a launch, after a sync has made sure the zone exists.
    private func subscribe() {
        guard !subscribed else { return }
        subscribed = true
        let subscription = CKRecordZoneSubscription(zoneID: CKRecordZone.ID(zoneName: "Tori"), subscriptionID: SyncModel.subscriptionID)
        let info = CKSubscription.NotificationInfo()
        info.shouldSendContentAvailable = true
        subscription.notificationInfo = info
        Task {
            do {
                _ = try await CKContainer(identifier: SyncModel.container).privateCloudDatabase
                    .modifySubscriptions(saving: [subscription], deleting: [])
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
