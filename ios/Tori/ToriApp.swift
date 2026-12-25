import CloudKit
import QuickLook
import SwiftUI
import ToriKit

@main
struct ToriApp: App {
    @UIApplicationDelegateAdaptor private var delegate: AppDelegate
    private var model: AppModel { delegate.model }
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            WindowView()
                .environment(model)
        }
        .onChange(of: phase) { _, phase in
            if phase == .active {
                model.importShared()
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

    /// Another device changed the Tori or ToriTags zone: sync now, in the background too.
    func application(_ application: UIApplication,
                     didReceiveRemoteNotification userInfo: [AnyHashable: Any]) async -> UIBackgroundFetchResult {
        let subID = CKNotification(fromRemoteNotificationDictionary: userInfo)?.subscriptionID
        guard subID == SyncModel.subscriptionID || subID == SyncModel.tagsSubscriptionID else {
            return .noData
        }
        await model.importShared().value
        return await model.sync.refresh() ? .newData : .noData
    }
}

enum Route: Hashable {
    case thread(String, replying: Bool = false)
}

/// What the composer is for.
struct Draft: Identifiable {
    enum Mode {
        case new(tagID: String? = nil)
        case edit(Post)
    }

    let id = UUID()
    var mode: Mode
}

struct TagEditorRequest: Identifiable {
    let id = UUID()
    var tag: Tag?
    var parent: Tag?
}

/// Where the detail column is, the composer and Quick Look, so any row can
/// open a thread, a reply, a tag or an attachment.
@MainActor @Observable
final class Navigator {
    var path: [Route] = []
    var draft: Draft?
    var tagEditor: TagEditorRequest?
    var preview: URL?
    var previewItems: [URL] = []
    /// The day, week or month every feed is filtered to, as on the Mac.
    var range: DateRange?
    var openTag: (String) -> Void = { _ in }
    private(set) var toast: Toast?
    @ObservationIgnored private var hideToast: Task<Void, Never>?

    func open(_ id: String, replying: Bool = false) { path.append(.thread(id, replying: replying)) }

    func compose(_ mode: Draft.Mode) { draft = Draft(mode: mode) }

    func show(_ attachment: Attachment, in attachments: [Attachment]) {
        guard let url = attachment.url else { return }
        previewItems = attachments.compactMap { $0.kind == .text ? nil : $0.url }
        preview = url
    }

    /// Says what was just done, for a moment, and offers to undo it.
    func say(_ message: LocalizedStringResource, undo: (() -> Void)? = nil) {
        let next = Toast(message: message, undo: undo)
        toast = next
        AccessibilityNotification.Announcement(String(localized: message)).post()
        hideToast?.cancel()
        hideToast = Task { [weak self] in
            // Longer when there is something to tap.
            try? await Task.sleep(for: .seconds(undo == nil ? 2 : 5))
            guard !Task.isCancelled else { return }
            self?.toast = nil
        }
    }

    func dismissToast() {
        hideToast?.cancel()
        toast = nil
    }
}

/// Each window on iPad has its own place in the library.
private struct WindowView: View {
    @State private var navigator = Navigator()

    var body: some View {
        RootView().environment(navigator)
    }
}

struct RootView: View {
    @Environment(AppModel.self) private var model
    @Environment(Navigator.self) private var navigator
    @State private var selection: FeedSource? = .library(.activities)
    /// The feed on screen. Going back to the sidebar on iPhone clears the
    /// selection; the list stays as it was, so picking it again shows the
    /// same live view rather than one SwiftUI left behind.
    @State private var shown: FeedSource = .library(.activities)
    @State private var column = NavigationSplitViewColumn.detail
    @State private var showSettings = false

    var body: some View {
        @Bindable var navigator = navigator
        NavigationSplitView(preferredCompactColumn: $column) {
            Sidebar(selection: $selection, showSettings: $showSettings)
        } detail: {
            NavigationStack(path: $navigator.path) {
                FeedView(source: shown)
                    .id(shown)
                    .navigationDestination(for: Route.self) { route in
                        switch route {
                        case .thread(let id, let replying): ThreadView(id: id, startReplying: replying)
                        }
                    }
            }
        }
        .onAppear {
            navigator.openTag = { id in
                selection = .tag(id)
                shown = .tag(id)
                navigator.path = []
                column = .detail
            }
        }
        .onChange(of: selection) {
            guard let selection, selection != shown else { return }
            shown = selection
            navigator.path = []
        }
        .onChange(of: model.revision) {
            if case .tag(let id) = shown, model.tagsByID[id] == nil {
                shown = .library(.activities)
                if selection == .tag(id) {
                    selection = .library(.activities)
                }
                navigator.path = []
            }
        }
        .sheet(item: $navigator.draft) { draft in
            ComposeView(draft: draft)
        }
        .sheet(item: $navigator.tagEditor) { request in
            TagEditorSheet(request: request)
        }
        .sheet(isPresented: $showSettings) {
            SettingsView()
        }
        .overlay(alignment: .bottom) { ToastView() }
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
