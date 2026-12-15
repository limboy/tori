import SwiftUI
import ToriKit

struct Sidebar: View {
    @Environment(AppModel.self) private var model
    @Binding var selection: Library?
    @Binding var showSettings: Bool

    var body: some View {
        List(selection: $selection) {
            Section {
                ForEach(Library.allCases.filter { $0 != .trash }) { library in
                    row(library)
                }
            }
            Section {
                row(.trash)
            }
        }
        .navigationTitle("Tori")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    showSettings = true
                } label: {
                    Label("Settings", systemImage: "gearshape")
                }
            }
            if #available(iOS 26, *) {
                ToolbarItem(placement: .status) { SyncStatus() }
                    .sharedBackgroundVisibility(.hidden)
            } else {
                ToolbarItem(placement: .status) { SyncStatus() }
            }
        }
    }

    private func row(_ library: Library) -> some View {
        NavigationLink(value: library) {
            HStack {
                Label {
                    Text(library.title)
                } icon: {
                    Image(systemName: library.symbol)
                        .foregroundStyle(.tint)
                }
                Spacer()
                if model.counts[library] > 0 {
                    Text(model.counts[library], format: .number)
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
            }
        }
    }
}

/// "Updated Just Now", as Mail says it, at the foot of a list.
/// A moment's notice when sync stops working. Settings has the rest.
struct SyncStatus: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        ZStack {
            switch model.sync.notice {
            case .paused:
                Label("Sync Paused", systemImage: "exclamationmark.icloud")
                    .labelStyle(.titleAndIcon)
                    .transition(.opacity)
            case nil:
                EmptyView()
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .lineLimit(1)
        .fixedSize()
        .animation(.easeInOut(duration: 0.3), value: model.sync.notice)
    }
}
