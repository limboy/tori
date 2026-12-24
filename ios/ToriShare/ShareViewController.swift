import SwiftUI
import ToriKit
import UIKit

/// What the share sheet opens for Tori: a small composer holding what the
/// other app shared.
final class ShareViewController: UIViewController {
    private let draft = ShareDraft()

    override func viewDidLoad() {
        super.viewDidLoad()
        let host = UIHostingController(rootView: ShareView(draft: draft, onCancel: { [weak self] in
            self?.draft.discard()
            self?.extensionContext?.cancelRequest(withError: CocoaError(.userCancelled))
        }, onDone: { [weak self] in
            self?.draft.discard()
            self?.extensionContext?.completeRequest(returningItems: nil)
        }))
        addChild(host)
        host.view.frame = view.bounds
        host.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(host.view)
        host.didMove(toParent: self)
        // Swiping the sheet away would lose the text; Cancel asks for that.
        isModalInPresentation = true

        let items = extensionContext?.inputItems.compactMap { $0 as? NSExtensionItem } ?? []
        Task { await draft.load(items) }
    }
}

struct ShareView: View {
    @Bindable var draft: ShareDraft
    let onCancel: () -> Void
    let onDone: () -> Void
    @FocusState private var focused: Bool

    private var count: Int { draft.text.trimmingCharacters(in: .whitespacesAndNewlines).count }
    private var canPost: Bool {
        !draft.loading && count <= Limits.body && (count > 0 || !draft.files.isEmpty)
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                TextEditor(text: $draft.text)
                    .focused($focused)
                    .scrollContentBackground(.hidden)
                    .overlay(alignment: .topLeading) {
                        if draft.text.isEmpty && !draft.loading {
                            Text("Add a note")
                                .foregroundStyle(.tertiary)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 8)
                                .allowsHitTesting(false)
                        }
                    }
                    .padding(.horizontal, 11)
                if count > Limits.body - 500 {
                    Text("\(Limits.body - count)")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(count > Limits.body ? .red : .secondary)
                        .frame(maxWidth: .infinity, alignment: .trailing)
                        .padding(.horizontal)
                        .padding(.bottom, 8)
                }
                if !draft.files.isEmpty { files }
            }
            .overlay {
                if draft.loading { ProgressView() }
            }
            .navigationTitle("New Post")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel", action: onCancel)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Post") {
                        if draft.post() { onDone() }
                    }
                    .disabled(!canPost)
                }
            }
            .alert("Couldn’t Share", isPresented: Binding(get: { draft.failure != nil }, set: { if !$0 { draft.failure = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(draft.failure ?? "")
            }
        }
        .tint(Color(red: 0.878, green: 0.341, blue: 0.188))
        .onAppear { focused = true }
    }

    private var files: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(draft.files) { file in
                    ZStack(alignment: .topTrailing) {
                        Group {
                            if let preview = file.preview {
                                Image(uiImage: preview).resizable().scaledToFill()
                            } else {
                                VStack(spacing: 4) {
                                    Image(systemName: "doc").font(.title3)
                                    Text(file.name).font(.caption2).lineLimit(2).multilineTextAlignment(.center)
                                }
                                .padding(6)
                                .foregroundStyle(.secondary)
                            }
                        }
                        .frame(width: 72, height: 72)
                        .background(.fill.tertiary)
                        .clipShape(.rect(cornerRadius: 10))
                        Button {
                            withAnimation(.snappy) { draft.files.removeAll { $0.id == file.id } }
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .symbolRenderingMode(.palette)
                                .foregroundStyle(.white, .black.opacity(0.6))
                                .font(.title3)
                        }
                        .offset(x: 6, y: -6)
                        .accessibilityLabel("Remove \(file.name)")
                    }
                }
            }
            .padding(.horizontal)
            .padding(.vertical, 10)
        }
    }
}
