import ImageIO
import SwiftUI
import ToriKit
import UIKit

/// What a post's pictures share with the viewer opened from one of them:
/// which picture is up, and where each thumbnail is on screen.
@MainActor @Observable
final class MediaGallery {
    /// The picture the viewer shows. Its thumbnail hides meanwhile, as the
    /// viewer's copy stands in for it.
    fileprivate(set) var viewing: String?
    @ObservationIgnored fileprivate var anchors: [String: WeakAnchor] = [:]

    fileprivate final class WeakAnchor {
        weak var view: ThumbnailAnchor.AnchorView?
        init(_ view: ThumbnailAnchor.AnchorView) { self.view = view }
    }

    /// Zooms a picture out of its thumbnail, with the post's others beside
    /// it. False when there is nothing to zoom, such as a kind of picture
    /// that can't be decoded.
    func open(_ attachment: Attachment, in attachments: [Attachment]) -> Bool {
        guard let url = attachment.url, Thumbnails.cached(url) != nil,
              let window = anchors[attachment.id]?.view?.window, let scene = window.windowScene else { return false }
        let pictures = attachments.filter { $0.kind == .image && $0.url != nil && $0.mime != "image/svg+xml" }
        guard let index = pictures.firstIndex(where: { $0.id == attachment.id }) else { return false }
        window.endEditing(true)
        return ImageViewerController.present(pictures, index: index, gallery: self, in: scene)
    }

    /// Where a thumbnail is, and how much of it shows: a strip cuts off the
    /// pictures at its ends, and the bars cover what is scrolled under them.
    fileprivate func source(_ id: String) -> MediaSource? {
        guard let view = anchors[id]?.view, let window = view.window else { return nil }
        let frame = view.convert(view.bounds, to: nil)
        var visible = frame.intersection(window.bounds)
        var ancestor = view.superview
        while let current = ancestor {
            if current.clipsToBounds {
                visible = visible.intersection(current.convert(current.bounds, to: nil))
            }
            // The page itself, rather than a strip of pictures in it.
            if let scroll = current as? UIScrollView, scroll.contentSize.width <= scroll.bounds.width {
                visible = visible.intersection(scroll.convert(scroll.bounds, to: nil).inset(by: scroll.adjustedContentInset))
            }
            ancestor = current.superview
        }
        guard visible.width > 0, visible.height > 0 else { return nil }
        return MediaSource(frame: frame, visible: visible, radius: view.radius)
    }
}

/// A thumbnail as it stands on screen: its whole frame, and the part of it
/// that isn't cut off, both in the window's coordinates.
private struct MediaSource {
    let frame: CGRect
    let visible: CGRect
    var radius: CGFloat = 0
}

/// Put behind a thumbnail, tells the gallery where it is.
struct ThumbnailAnchor: UIViewRepresentable {
    let id: String
    let radius: CGFloat
    let gallery: MediaGallery

    func makeUIView(context: Context) -> AnchorView {
        let view = AnchorView()
        view.isUserInteractionEnabled = false
        return view
    }

    func updateUIView(_ view: AnchorView, context: Context) {
        view.release()
        view.id = id
        view.radius = radius
        view.gallery = gallery
        gallery.anchors[id] = MediaGallery.WeakAnchor(view)
    }

    static func dismantleUIView(_ view: AnchorView, coordinator: ()) { view.release() }

    final class AnchorView: UIView {
        fileprivate var id = ""
        fileprivate var radius: CGFloat = 0
        fileprivate weak var gallery: MediaGallery?

        fileprivate func release() {
            if let gallery, gallery.anchors[id]?.view === self { gallery.anchors[id] = nil }
        }
    }
}

/// Full-screen pictures: one zooms out of its thumbnail; swipe between them,
/// pinch or double-tap to zoom, tap to show or hide the controls. Drag down
/// and the picture follows the finger while the black fades; let go and it
/// flies back into its thumbnail, or springs back if the drag was short.
///
/// It runs in a window of its own above the app, so the feed underneath
/// stays live: the strip can scroll to the picture being viewed, and the
/// thumbnail is where it should be for the trip back.
private final class ImageViewerController: UIViewController, UIScrollViewDelegate, UIGestureRecognizerDelegate {
    /// One viewer for each of the app's windows.
    private static var windows: [ObjectIdentifier: UIWindow] = [:]

    static func present(_ pictures: [Attachment], index: Int, gallery: MediaGallery, in scene: UIWindowScene) -> Bool {
        windows = windows.filter { $0.value.windowScene != nil }
        guard windows[ObjectIdentifier(scene)] == nil else { return false }
        let viewer = ImageViewerController(pictures: pictures, index: index, gallery: gallery)
        viewer.previousKeyWindow = scene.keyWindow
        let window = UIWindow(windowScene: scene)
        window.windowLevel = .normal + 1
        window.backgroundColor = .clear
        window.rootViewController = viewer
        windows[ObjectIdentifier(scene)] = window
        window.makeKeyAndVisible()
        return true
    }

    private let pictures: [Attachment]
    private var index: Int
    private let gallery: MediaGallery
    private weak var previousKeyWindow: UIWindow?

    private let backdrop = UIView()
    private let pager = UIScrollView()
    private var pages: [ZoomingImageView] = []
    private let controls = UIView()
    private let counter = UILabel()
    private var shareButton = UIButton()
    private var controlsShown = true
    private var laidOutSize: CGSize = .zero
    private var layingOut = false
    private var opened = false
    private var closing = false
    private lazy var dismissPan = UIPanGestureRecognizer(target: self, action: #selector(dragged(_:)))

    /// Room between pictures while swiping.
    private let gap: CGFloat = 20

    init(pictures: [Attachment], index: Int, gallery: MediaGallery) {
        self.pictures = pictures
        self.index = index
        self.gallery = gallery
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) { fatalError() }

    override var prefersStatusBarHidden: Bool { true }

    override func viewDidLoad() {
        super.viewDidLoad()
        overrideUserInterfaceStyle = .dark
        view.backgroundColor = .clear
        view.accessibilityViewIsModal = true

        backdrop.backgroundColor = .black
        backdrop.alpha = 0
        view.addSubview(backdrop)

        pager.isPagingEnabled = true
        pager.showsHorizontalScrollIndicator = false
        pager.contentInsetAdjustmentBehavior = .never
        pager.clipsToBounds = false
        pager.delegate = self
        pager.isHidden = true
        view.addSubview(pager)

        for picture in pictures {
            let page = ZoomingImageView(url: picture.url!, name: picture.name)
            page.onTap = { [weak self] in self?.toggleControls() }
            page.panGestureRecognizer.require(toFail: dismissPan)
            pager.addSubview(page)
            pages.append(page)
        }
        pager.panGestureRecognizer.require(toFail: dismissPan)

        dismissPan.delegate = self
        view.addGestureRecognizer(dismissPan)

        buildControls()
        controls.alpha = 0
        loadLarge()
    }

    private func buildControls() {
        controls.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(controls)

        counter.font = .monospacedDigitSystemFont(ofSize: 15, weight: .medium)
        counter.textColor = .white
        counter.isHidden = pictures.count < 2
        counter.translatesAutoresizingMaskIntoConstraints = false
        controls.addSubview(counter)
        updateCounter()

        let close = controlButton("xmark", label: String(localized: "Close")) { [weak self] in self?.close() }
        shareButton = controlButton("square.and.arrow.up", label: String(localized: "Share")) { [weak self] in self?.share() }

        let safe = view.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            controls.topAnchor.constraint(equalTo: view.topAnchor),
            controls.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            controls.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            close.topAnchor.constraint(equalTo: safe.topAnchor, constant: 4),
            close.trailingAnchor.constraint(equalTo: safe.trailingAnchor, constant: -16),
            close.widthAnchor.constraint(equalToConstant: 44),
            close.heightAnchor.constraint(equalToConstant: 44),
            close.bottomAnchor.constraint(equalTo: controls.bottomAnchor),
            shareButton.trailingAnchor.constraint(equalTo: close.leadingAnchor, constant: -10),
            shareButton.centerYAnchor.constraint(equalTo: close.centerYAnchor),
            shareButton.widthAnchor.constraint(equalToConstant: 44),
            shareButton.heightAnchor.constraint(equalToConstant: 44),
            counter.leadingAnchor.constraint(equalTo: safe.leadingAnchor, constant: 20),
            counter.centerYAnchor.constraint(equalTo: close.centerYAnchor),
        ])
    }

    private func controlButton(_ symbol: String, label: String, action: @escaping () -> Void) -> UIButton {
        var config = UIButton.Configuration.glass()
        config.image = UIImage(systemName: symbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .semibold))
        config.baseForegroundColor = .white
        config.cornerStyle = .capsule
        let button = UIButton(configuration: config, primaryAction: UIAction { _ in action() })
        button.accessibilityLabel = label
        button.translatesAutoresizingMaskIntoConstraints = false
        controls.addSubview(button)
        return button
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        let size = view.bounds.size
        guard size != laidOutSize, size.width > 0 else { return }
        laidOutSize = size
        // Turning the device moves the pages; it doesn't turn to another.
        layingOut = true
        defer { layingOut = false }
        backdrop.frame = view.bounds
        pager.frame = CGRect(x: -gap / 2, y: 0, width: size.width + gap, height: size.height)
        for (offset, page) in pages.enumerated() {
            page.frame = CGRect(x: CGFloat(offset) * (size.width + gap) + gap / 2, y: 0, width: size.width, height: size.height)
        }
        pager.contentSize = CGSize(width: CGFloat(pages.count) * (size.width + gap), height: size.height)
        pager.contentOffset = CGPoint(x: CGFloat(index) * (size.width + gap), y: 0)
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        guard !opened else { return }
        opened = true
        openAnimation()
    }

    // MARK: Opening and closing

    private var currentPage: ZoomingImageView { pages[index] }

    /// The thumbnail to zoom from or back to, if any of it is on screen.
    private var source: MediaSource? {
        UIAccessibility.isReduceMotionEnabled ? nil : gallery.source(pictures[index].id)
    }

    private func openAnimation() {
        view.layoutIfNeeded()
        currentPage.layoutIfNeeded()
        let target = currentPage.imageFrame(in: view)
        let source = source
        // Only once this copy covers it, so opening doesn't flash.
        gallery.viewing = pictures[index].id
        guard let source, target.width > 0, let image = currentPage.image else {
            pager.isHidden = false
            pager.alpha = 0
            UIView.animate(withDuration: 0.2) {
                self.pager.alpha = 1
                self.backdrop.alpha = 1
                self.controls.alpha = 1
            }
            return
        }
        let flying = FlyingImageView(image: image)
        view.insertSubview(flying, aboveSubview: pager)
        flying.place(at: source)
        UIView.animate(withDuration: 0.3, delay: 0, usingSpringWithDamping: 1, initialSpringVelocity: 0) {
            flying.place(at: MediaSource(frame: target, visible: target))
            self.backdrop.alpha = 1
            self.controls.alpha = 1
        } completion: { _ in
            if !self.closing { self.pager.isHidden = false }
            flying.removeFromSuperview()
        }
    }

    private func close() {
        guard !closing else { return }
        closing = true
        let page = currentPage
        let from = page.imageFrame(in: view)
        guard from.width > 0, let image = page.image, let target = source else {
            // The thumbnail is off screen: shrink away where it is.
            UIView.animate(withDuration: 0.22) {
                if !UIAccessibility.isReduceMotionEnabled { page.transform = page.transform.scaledBy(x: 0.85, y: 0.85) }
                self.view.alpha = 0
            } completion: { _ in self.finish() }
            return
        }
        let flying = FlyingImageView(image: image)
        view.insertSubview(flying, aboveSubview: pager)
        // Carry on from the corners the drag left.
        flying.place(at: MediaSource(frame: from, visible: from, radius: page.cornerRadius * page.transform.a))
        pager.isHidden = true
        UIView.animate(withDuration: 0.3, delay: 0, usingSpringWithDamping: 1, initialSpringVelocity: 0) {
            flying.place(at: target)
            self.backdrop.alpha = 0
            self.controls.alpha = 0
        } completion: { _ in self.finish() }
    }

    /// Brings the thumbnail back first, and takes the viewer away only once
    /// SwiftUI has drawn it, so the hand-over doesn't flash.
    private func finish() {
        gallery.viewing = nil
        guard let window = view.window, let scene = window.windowScene else { return }
        window.isUserInteractionEnabled = false
        previousKeyWindow?.makeKey()
        Task {
            try? await Task.sleep(for: .milliseconds(80))
            UIView.animate(withDuration: 0.12) { window.alpha = 0 } completion: { _ in
                window.isHidden = true
                Self.windows[ObjectIdentifier(scene)] = nil
            }
        }
    }

    override func accessibilityPerformEscape() -> Bool {
        close()
        return true
    }

    override var canBecomeFirstResponder: Bool { true }

    override var keyCommands: [UIKeyCommand]? {
        [
            UIKeyCommand(input: UIKeyCommand.inputEscape, modifierFlags: [], action: #selector(escape)),
            UIKeyCommand(input: UIKeyCommand.inputLeftArrow, modifierFlags: [], action: #selector(previous)),
            UIKeyCommand(input: UIKeyCommand.inputRightArrow, modifierFlags: [], action: #selector(next as () -> Void)),
        ]
    }

    @objc private func escape() { close() }
    @objc private func previous() { turn(to: index - 1) }
    @objc private func next() { turn(to: index + 1) }

    private func turn(to page: Int) {
        guard pages.indices.contains(page), !closing else { return }
        pager.setContentOffset(CGPoint(x: CGFloat(page) * (laidOutSize.width + gap), y: 0), animated: true)
    }

    // MARK: Drag to close

    func gestureRecognizerShouldBegin(_ recognizer: UIGestureRecognizer) -> Bool {
        guard recognizer === dismissPan, !closing, !currentPage.isZoomed, !pager.isDragging, !pager.isDecelerating else { return false }
        var movement = dismissPan.translation(in: view)
        if movement == .zero { movement = dismissPan.velocity(in: view) }
        // Up to about 60° off straight down still counts.
        return movement.y > 0 && movement.y > abs(movement.x) * 0.58
    }

    @objc private func dragged(_ pan: UIPanGestureRecognizer) {
        let translation = pan.translation(in: view)
        let progress = min(1, max(0, translation.y) / (view.bounds.height * 0.5))
        switch pan.state {
        case .changed:
            let scale = 1 - progress * 0.25
            currentPage.transform = CGAffineTransform(translationX: translation.x, y: translation.y).scaledBy(x: scale, y: scale)
            // The corners round with the drag, up to the thumbnail's and on.
            currentPage.cornerRadius = (min(1, progress * 4) * 12 + progress * 12) / scale
            backdrop.alpha = 1 - progress
            controls.alpha = controlsShown ? max(0, 1 - progress * 3) : 0
        case .ended, .cancelled, .failed:
            if pan.state == .ended && (translation.y > 100 || pan.velocity(in: view).y > 800) {
                close()
            } else {
                UIView.animate(withDuration: 0.3, delay: 0, usingSpringWithDamping: 0.85, initialSpringVelocity: 0) {
                    self.currentPage.transform = .identity
                    self.currentPage.cornerRadius = 0
                    self.backdrop.alpha = 1
                    self.controls.alpha = self.controlsShown ? 1 : 0
                }
            }
        default:
            break
        }
    }

    // MARK: Paging

    func scrollViewDidScroll(_ scrollView: UIScrollView) {
        guard !layingOut, laidOutSize.width > 0 else { return }
        let page = min(max(Int((pager.contentOffset.x / (laidOutSize.width + gap)).rounded()), 0), pages.count - 1)
        guard page != index else { return }
        index = page
        updateCounter()
        loadLarge()
        if opened && !closing { gallery.viewing = pictures[page].id }
    }

    func scrollViewDidEndDecelerating(_ scrollView: UIScrollView) {
        for (offset, page) in pages.enumerated() where offset != index && page.isZoomed {
            page.setZoomScale(1, animated: false)
        }
    }

    private func loadLarge() {
        for offset in [index, index - 1, index + 1] where pages.indices.contains(offset) {
            pages[offset].loadLarge()
        }
    }

    private func updateCounter() {
        counter.text = "\(index + 1) / \(pictures.count)"
        counter.accessibilityLabel = String(localized: "\(index + 1) of \(pictures.count)")
    }

    private func share() {
        guard let url = pictures[index].url else { return }
        let sheet = UIActivityViewController(activityItems: [url], applicationActivities: nil)
        sheet.popoverPresentationController?.sourceView = shareButton
        present(sheet, animated: true)
    }

    private func toggleControls() {
        // Without the buttons, VoiceOver would have no way to share.
        guard !UIAccessibility.isVoiceOverRunning else { return }
        controlsShown.toggle()
        UIView.animate(withDuration: 0.2) { self.controls.alpha = self.controlsShown ? 1 : 0 }
    }
}

/// The picture on its way between a thumbnail and full screen. It is cut to
/// the part of the thumbnail that shows, so one half out of its strip opens
/// from that half, and closes back into it.
private final class FlyingImageView: UIView {
    private let picture = UIImageView()

    init(image: UIImage) {
        super.init(frame: .zero)
        clipsToBounds = true
        layer.cornerCurve = .continuous
        picture.image = image
        picture.contentMode = .scaleAspectFill
        picture.clipsToBounds = true
        picture.layer.cornerCurve = .continuous
        addSubview(picture)
    }

    required init?(coder: NSCoder) { fatalError() }

    func place(at source: MediaSource) {
        frame = source.visible
        picture.frame = source.frame.offsetBy(dx: -source.visible.minX, dy: -source.visible.minY)
        picture.layer.cornerRadius = source.radius
    }
}

/// One picture that pinches and pans like Photos, inside its own scroll view.
private final class ZoomingImageView: UIScrollView, UIScrollViewDelegate {
    private let imageView = UIImageView()
    private let url: URL
    private var fittedSize: CGSize = .zero
    private var requested = false
    var onTap: (() -> Void)?

    private(set) var image: UIImage? {
        get { imageView.image }
        set {
            let shape = imageView.image?.size
            imageView.image = newValue
            // The large picture has the thumbnail's shape, but more pixels.
            if zoomScale == 1, shape != newValue?.size { fittedSize = .zero }
            setNeedsLayout()
        }
    }

    var isZoomed: Bool { zoomScale > minimumZoomScale + 0.01 }

    var cornerRadius: CGFloat {
        get { imageView.layer.cornerRadius }
        set { imageView.layer.cornerRadius = newValue }
    }

    init(url: URL, name: String) {
        self.url = url
        super.init(frame: .zero)
        delegate = self
        maximumZoomScale = 4
        showsVerticalScrollIndicator = false
        showsHorizontalScrollIndicator = false
        contentInsetAdjustmentBehavior = .never
        decelerationRate = .fast
        imageView.contentMode = .scaleAspectFit
        imageView.clipsToBounds = true
        imageView.layer.cornerCurve = .continuous
        imageView.isAccessibilityElement = true
        imageView.accessibilityLabel = name
        imageView.accessibilityTraits = .image
        addSubview(imageView)
        image = Thumbnails.cached(url)

        let double = UITapGestureRecognizer(target: self, action: #selector(doubleTapped(_:)))
        double.numberOfTapsRequired = 2
        addGestureRecognizer(double)
        let single = UITapGestureRecognizer(target: self, action: #selector(tapped))
        single.require(toFail: double)
        addGestureRecognizer(single)
    }

    required init?(coder: NSCoder) { fatalError() }

    /// Shows the thumbnail until the picture itself is read. A moving one moves.
    func loadLarge() {
        guard !requested else { return }
        requested = true
        Task { [weak self, url] in
            let (large, moves) = await Task.detached(priority: .userInitiated) {
                (Thumbnails.decode(url, maxPixel: 4096), Thumbnails.moves(url))
            }.value
            guard let self else { return }
            if let large { image = large }
            guard moves else { return }
            CGAnimateImageAtURLWithBlock(url as CFURL, nil) { [weak self] _, frame, stop in
                guard let self, window != nil else { return stop.pointee = true }
                imageView.image = UIImage(cgImage: frame)
            }
        }
    }

    /// Where the picture is drawn, in another view's coordinates.
    func imageFrame(in view: UIView) -> CGRect { imageView.convert(imageView.bounds, to: view) }

    override func layoutSubviews() {
        super.layoutSubviews()
        if fittedSize != bounds.size {
            if zoomScale != 1 { zoomScale = 1 }
            fit()
        }
        center()
    }

    /// Sizes the picture to fit the screen, so panning stops at its edges.
    private func fit() {
        guard let shape = image?.size, shape.width > 0, shape.height > 0, bounds.width > 0 else { return }
        fittedSize = bounds.size
        let scale = min(bounds.width / shape.width, bounds.height / shape.height)
        let size = CGSize(width: shape.width * scale, height: shape.height * scale)
        imageView.frame = CGRect(origin: .zero, size: size)
        contentSize = size
    }

    private func center() {
        let dx = max(0, (bounds.width - contentSize.width) / 2)
        let dy = max(0, (bounds.height - contentSize.height) / 2)
        contentInset = UIEdgeInsets(top: dy, left: dx, bottom: dy, right: dx)
    }

    func viewForZooming(in scrollView: UIScrollView) -> UIView? { imageView }

    func scrollViewDidZoom(_ scrollView: UIScrollView) { center() }

    @objc private func tapped() { onTap?() }

    @objc private func doubleTapped(_ recognizer: UITapGestureRecognizer) {
        guard image != nil else { return }
        if isZoomed { return setZoomScale(1, animated: true) }
        let point = recognizer.location(in: imageView)
        let size = CGSize(width: bounds.width / 2.5, height: bounds.height / 2.5)
        zoom(to: CGRect(x: point.x - size.width / 2, y: point.y - size.height / 2, width: size.width, height: size.height), animated: true)
    }
}
