import SwiftUI

struct Toast: Identifiable {
    let id = UUID()
    let message: LocalizedStringResource
    let undo: (() -> Void)?
}

/// A short message that rises at the bottom and goes away on its own.
struct ToastView: View {
    @Environment(Navigator.self) private var navigator
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        ZStack {
            if let toast = navigator.toast {
                label(toast)
                    .id(toast.id)
                    .transition(ToastTransition(moves: !reduceMotion))
            }
        }
        .padding(.horizontal)
        // Clear of the bar at the bottom.
        .padding(.bottom, 72)
        .animation(navigator.toast == nil ? .smooth(duration: 0.3) : .spring(duration: 0.45, bounce: 0.25), value: navigator.toast?.id)
    }

    private func label(_ toast: Toast) -> some View {
        HStack(spacing: 10) {
            Image(systemName: "checkmark.circle.fill")
                .foregroundStyle(.green)
                .accessibilityHidden(true)
            Text(toast.message)
                .foregroundStyle(Color(uiColor: .systemBackground))
            if let undo = toast.undo {
                Button("Undo") {
                    navigator.dismissToast()
                    undo()
                }
                .buttonStyle(.plain)
                .foregroundStyle(Color(uiColor: .systemBackground))
                .underline()
                .padding(12)
                .contentShape(Rectangle())
                .padding(-12)
                .padding(.leading, 6)
            }
        }
        .font(.subheadline.weight(.semibold))
        .padding(.horizontal, 18)
        .padding(.vertical, 13)
        .background(Color.primary, in: .rect(cornerRadius: 24))
        .shadow(color: .black.opacity(0.2), radius: 16, y: 6)
    }
}

/// Rises into focus, and sinks back out of it.
private struct ToastTransition: Transition {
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
