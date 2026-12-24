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
                        Text("Posts, articles, replies, tags, favorites, pinned posts, tasks, attachments and the Trash sync with Tori on your Mac through your private iCloud database. Turning sync on merges this library with the one in iCloud.")
                    }
                }

                Section {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("Font")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                        Picker("Font", selection: Binding(get: { model.font }, set: { model.setFont($0) })) {
                            ForEach(PostFontChoice.allCases) { choice in
                                Text(choice.title).tag(choice)
                            }
                        }
                        .pickerStyle(.segmented)
                        .labelsHidden()
                    }
                    .padding(.vertical, 2)
                    VStack(alignment: .leading, spacing: 8) {
                        HStack {
                            Text("Text size")
                            Spacer()
                            if model.fontSize != AppModel.defaultFontSize {
                                Button("Reset") { model.setFontSize(AppModel.defaultFontSize) }
                                    .font(.footnote)
                            }
                            Text("\(Int(model.fontSize)) pt")
                                .font(.footnote.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                        Slider(value: Binding(get: { model.fontSize }, set: { model.setFontSize($0) }),
                               in: AppModel.minFontSize...AppModel.maxFontSize, step: 1)
                            .accessibilityLabel("Text size")
                            .accessibilityValue("\(Int(model.fontSize)) points")
                    }
                    .padding(.vertical, 2)
                    VStack(alignment: .leading, spacing: 4) {
                        Text("The best way to have a good idea is to have lots of ideas. Write them down before they get away.")
                            .font(model.postFont())
                            .lineSpacing(model.scaledSpacing(5))
                        Text("Ideas · 9:41")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 4)
                } header: {
                    Text("Text")
                } footer: {
                    Text("Font and text size are used for posts and the composer.")
                }

                Section("Library") {
                    LabeledContent("All Posts", value: model.counts.all, format: .number)
                    LabeledContent("Tags", value: model.tags.count, format: .number)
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
