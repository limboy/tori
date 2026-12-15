import CloudKit
import QuickLook
import SwiftUI
import ToriKit

@main
struct ToriApp: App {
    @UIApplicationDelegateAdaptor private var delegate: AppDelegate
    @State private var navigator = Navigator()
    private var model: AppModel { delegate.model }
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(model)
                .environment(navigator)
        }
        .onChange(of: phase) { _, phase in
            if phase == .active {
                model.sync.activate()
            } else {
                model.sync.deactivate()
            }
        }
    }
}

/// Owns the library, so CloudKit's change notifications reach it even when
/// no window is open.
final class AppDelegate: NSObject, UIApplicationDelegate {
    let model = AppModel()

    func application(_ application: UIApplication,
                     didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        // Silent notifications need no permission from the user.
        application.registerForRemoteNotifications()
        return true
    }

    /// Another device changed the Tori zone: sync now, in the background too.
    func application(_ application: UIApplication,
                     didReceiveRemoteNotification userInfo: [AnyHashable: Any]) async -> UIBackgroundFetchResult {
        guard CKNotification(fromRemoteNotificationDictionary: userInfo)?.subscriptionID == SyncModel.subscriptionID else {
            return .noData
        }
        return await model.sync.refresh() ? .newData : .noData
    }
}

enum Route: Hashable {
    case thread(String, replying: Bool = false)
}

/// What the composer is for.
struct Draft: Identifiable {
    enum Mode {
        case new(article: Bool)
        case edit(Post)
    }

    let id = UUID()
    var mode: Mode
}

/// Where the detail column is, the composer and Quick Look, so any row can
/// open a thread, a reply or an attachment.
@MainActor @Observable
final class Navigator {
    var path: [Route] = []
    var draft: Draft?
    var preview: URL?
    var previewItems: [URL] = []

    func open(_ id: String, replying: Bool = false) { path.append(.thread(id, replying: replying)) }

    func compose(_ mode: Draft.Mode) { draft = Draft(mode: mode) }

    func show(_ attachment: Attachment, in attachments: [Attachment]) {
        guard let url = attachment.url else { return }
        previewItems = attachments.compactMap { $0.kind == .text ? nil : $0.url }
        preview = url
    }
}

struct RootView: View {
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @State private var library: Library? = .activities
    /// The library on screen. Going back to the sidebar on iPhone clears the
    /// selection; the list stays as it was, so picking it again shows the
    /// same live view rather than one SwiftUI left behind.
    @State private var shown = Library.activities
    @State private var column = NavigationSplitViewColumn.detail
    @State private var showSettings = false

    var body: some View {
        @Bindable var navigator = navigator
        NavigationSplitView(preferredCompactColumn: $column) {
            Sidebar(selection: $library, showSettings: $showSettings)
        } detail: {
            NavigationStack(path: $navigator.path) {
                FeedView(library: shown)
                    .id(shown)
                    .navigationDestination(for: Route.self) { route in
                        switch route {
                        case .thread(let id, let replying): ThreadView(id: id, startReplying: replying)
                        }
                    }
            }
        }
        .onChange(of: library) {
            guard let library, library != shown else { return }
            shown = library
            navigator.path = []
        }
        .sheet(item: $navigator.draft) { draft in
            ComposeView(draft: draft)
        }
        .sheet(isPresented: $showSettings) {
            SettingsView()
        }
        .quickLookPreview($navigator.preview, in: navigator.previewItems)
        .environment(\.openURL, OpenURLAction { url in
            guard url.scheme == "tori" else { return .systemAction }
            let id = url.lastPathComponent
            if url.host() == "post", ToriClock.validPostID(id) {
                navigator.open(id)
            } else if url.host() == "file", let a = try? model.store.attachment(id) {
                navigator.show(a, in: [a])
            }
            return .handled
        })
        .alert("Couldn’t Do That", isPresented: Binding(get: { model.failure != nil }, set: { if !$0 { model.failure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(model.failure ?? "")
        }
    }
}
