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
            ToolbarItem(placement: .status) {
                SyncStatus()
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
struct SyncStatus: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        let sync = model.sync
        if sync.enabled || sync.running {
            VStack(spacing: 1) {
                if sync.running {
                    Text("Syncing…")
                } else if sync.error != nil {
                    Label("Sync Paused", systemImage: "exclamationmark.icloud")
                        .labelStyle(.titleAndIcon)
                } else if let last = sync.lastSync {
                    TimelineView(.periodic(from: last, by: 30)) { context in
                        if context.date.timeIntervalSince(last) < 60 {
                            Text("Updated Just Now")
                        } else {
                            Text("Updated \(last.formatted(date: .omitted, time: .shortened))")
                        }
                    }
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
        }
    }
}
