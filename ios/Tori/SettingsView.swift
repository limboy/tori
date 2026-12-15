import SwiftUI
import ToriKit

struct SettingsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var bytes: Int64 = 0

    var body: some View {
        let sync = model.sync
        NavigationStack {
            Form {
                Section {
                    Toggle(isOn: Binding(get: { sync.enabled || (sync.running && !sync.enabled) }, set: { sync.setEnabled($0) })) {
                        Label {
                            Text("iCloud Sync")
                        } icon: {
                            Image(systemName: "icloud.fill")
                                .foregroundStyle(.white)
                                .font(.footnote)
                                .frame(width: 28, height: 28)
                                .background(.blue.gradient, in: .rect(cornerRadius: 7))
                        }
                    }
                    .disabled(sync.running || !sync.available)
                    if sync.enabled {
                        LabeledContent("Last Synced") {
                            if sync.running {
                                ProgressView()
                            } else if let last = sync.lastSync {
                                Text(last, format: .relative(presentation: .named))
                            } else {
                                Text("Not Yet")
                            }
                        }
                        Button("Sync Now") { sync.now() }
                            .disabled(sync.running)
                    }
                } footer: {
                    if !sync.available {
                        Text("This build of Tori isn’t signed for iCloud. Build it with a team whose App ID has iCloud and the iCloud.me.limboy.tori container.")
                    } else if let error = sync.error {
                        Label(error, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.red)
                    } else {
                        Text("Posts, articles, replies, favorites, tasks, attachments and the Trash sync with Tori on your Mac through your private iCloud database. Turning sync on merges this library with the one in iCloud.")
                    }
                }

                Section("Library") {
                    LabeledContent("All Posts", value: model.counts.all, format: .number)
                    LabeledContent("Open Tasks", value: model.counts.tasks, format: .number)
                    LabeledContent("Attachments", value: byteCount(bytes))
                }

                Section {
                    LabeledContent("Version", value: Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
                } footer: {
                    Text("Tori keeps your timeline on your devices. Nothing leaves them unless you turn on iCloud Sync.")
                }
            }
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
            .task(id: model.revision) {
                let store = model.store
                bytes = await Task.detached { store.attachmentBytes() }.value
            }
        }
    }
}
