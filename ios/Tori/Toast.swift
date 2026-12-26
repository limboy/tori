import Combine
import SwiftUI

struct Toast: Identifiable {
    enum Kind { case done, failure }

    let id = UUID()
    let message: String
    var kind = Kind.done
    var undo: (() -> Void)?

    /// Longer when there is more to read, or something to tap.
    var duration: Duration { kind == .failure || undo != nil ? .seconds(5) : .seconds(2.4) }
}

/// Shows a short message that rises at the bottom and goes away on its own: a
/// dark capsule for something done, a wide red banner for something that
/// failed.
///
/// It has a window of its own, above the app's: drawn on the root view, it was
/// hidden under an open sheet, where a failure to post happens.
@MainActor @Observable
final class Toaster {
    private(set) var toast: Toast?
    @ObservationIgnored private var hiding: Task<Void, Never>?
    @ObservationIgnored private var window: ToastWindow?
    /// How far the keyboard comes up. Followed all along, as it is often up
    /// before the window is, which then isn't told.
    fileprivate private(set) var keyboard: CGFloat = 0
    @ObservationIgnored private var following: AnyCancellable?

    init() {
        following = NotificationCenter.default.publisher(for: UIResponder.keyboardWillChangeFrameNotification)
            .sink { [weak self] note in
                guard let end = note.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect else { return }
                MainActor.assumeIsolated {
                    let screen = (note.object as? UIScreen)?.bounds.height ?? end.maxY
                    self?.keyboard = max(0, screen - end.minY)
                }
            }
    }

    func show(_ next: Toast) {
        if next.kind == .failure { UINotificationFeedbackGenerator().notificationOccurred(.error) }
        AccessibilityNotification.Announcement(next.message).post()
        hiding?.cancel()
        hiding = Task {
            if raiseWindow() {
                // Drawn once empty, so the toast has somewhere to rise from.
                try? await Task.sleep(for: .milliseconds(50))
                guard !Task.isCancelled else { return }
            }
            toast = next
            try? await Task.sleep(for: next.duration)
            guard !Task.isCancelled else { return }
            await lower()
        }
    }

    func dismiss() {
        hiding?.cancel()
        hiding = Task { await lower() }
    }

    private func lower() async {
        toast = nil
        window?.touchable = .null
        // Gone once the toast has left, so it has no say in the status bar.
        try? await Task.sleep(for: .milliseconds(500))
        guard !Task.isCancelled else { return }
        window?.isHidden = true
    }

    /// Puts the window up, and says whether it was down.
    private func raiseWindow() -> Bool {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
            .filter { $0.activationState == .foregroundActive }
        // On iPad, the one last touched.
        guard let scene = scenes.first(where: { $0.keyWindow?.isKeyWindow == true }) ?? scenes.first else { return false }
        if let window, window.windowScene === scene {
            defer { window.isHidden = false }
            return window.isHidden
        }
        window?.isHidden = true
        let window = ToastWindow(windowScene: scene)
        let host = UIHostingController(rootView: ToastView(toaster: self) { [weak window] in window?.touchable = $0 })
        host.view.backgroundColor = .clear
        // Above the picture viewer, which is at + 1.
        window.windowLevel = .normal + 2
        window.backgroundColor = .clear
        window.rootViewController = host
        window.isHidden = false
        self.window = window
        return true
    }
}

/// Lets every touch through to the app, but for one on a toast with a button.
private final class ToastWindow: UIWindow {
    var touchable = CGRect.null

    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        touchable.contains(point) ? super.hitTest(point, with: event) : nil
    }
}

private struct ToastView: View {
    let toaster: Toaster
    let onFrame: (CGRect) -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        // The composer's toolbar is on the keyboard; without that, the feed's
        // own bar is at the bottom.
        let bottom = toaster.keyboard > 0 ? toaster.keyboard + 62 : 130
        Color.clear
            .overlay(alignment: .bottom) {
                if let toast = toaster.toast {
                    label(toast)
                        .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { frame in
                            onFrame(toaster.toast?.undo == nil ? .null : frame)
                        }
                        .padding(.horizontal, 16)
                        .padding(.bottom, bottom)
                        .transition(ToastTransition(moves: !reduceMotion))
                }
            }
            .animation(toaster.toast == nil ? .smooth(duration: 0.3) : .spring(duration: 0.45, bounce: 0.28), value: toaster.toast?.id)
            .animation(.smooth(duration: 0.3), value: bottom)
            .ignoresSafeArea()
    }

    /// A message replacing another cross-fades in the same shape, which
    /// resizes to fit.
    private func label(_ toast: Toast) -> some View {
        let failed = toast.kind == .failure
        let ink = failed ? Color.white : Color(uiColor: .systemBackground)
        return HStack(spacing: 10) {
            Image(systemName: failed ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                .font(failed ? .title2 : .title3)
                .foregroundStyle(failed ? Color.white : .green)
                .accessibilityHidden(true)
            Text(toast.message)
                .foregroundStyle(ink)
                .frame(maxWidth: failed ? .infinity : nil, alignment: .leading)
            if let undo = toast.undo {
                Button("Undo") {
                    toaster.dismiss()
                    undo()
                }
                .buttonStyle(.plain)
                .foregroundStyle(ink)
                .underline()
                .padding(12)
                .contentShape(Rectangle())
                .padding(-12)
                .padding(.leading, 6)
            }
        }
        .font(.subheadline.weight(.semibold))
        .contentTransition(.opacity)
        .padding(.horizontal, 18)
        .padding(.vertical, failed ? 16 : 13)
        .background(failed ? Color(red: 0.82, green: 0.14, blue: 0.16) : Color.primary)
        // Keeps a longer message inside while the shape grows.
        .clipShape(.rect(cornerRadius: 24))
        .shadow(color: .black.opacity(0.25), radius: 16, y: 6)
    }
}

/// Rises into focus with a slight bounce, and sinks back out of it.
private struct ToastTransition: Transition {
    /// Off with Reduce Motion: then it only fades.
    let moves: Bool

    func body(content: Content, phase: TransitionPhase) -> some View {
        let away = moves && !phase.isIdentity
        content
            .scaleEffect(away ? 0.85 : 1, anchor: .bottom)
            .blur(radius: away ? 8 : 0)
            .offset(y: away ? 24 : 0)
            .opacity(phase.isIdentity ? 1 : 0)
    }
}
