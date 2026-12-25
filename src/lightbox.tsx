import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { Glyph } from "./composer";
import { VideoControls, toggleVideoFullscreen, useFullscreenControls, type FullscreenVideo } from "./video";

export type MediaItem = {
  kind: "image" | "video";
  url: string;
  name?: string;
  /** Thumbnail element to zoom out from and back into. */
  source?: HTMLElement | null;
  /** Known frame dimensions, used before metadata loads. */
  width?: number;
  height?: number;
  /** Live inline video element to hand playback state off from/to. */
  video?: HTMLVideoElement | null;
  /** Start playing immediately when a video opens in the viewer. */
  autoplay?: boolean;
};

export type MediaView = { items: MediaItem[]; at: number };

const PAD = 32;
const TARGET_RADIUS = 8;
const DURATION = 280;
const EASE = "cubic-bezier(0.22, 1, 0.36, 1)";

type Rect = { left: number; top: number; width: number; height: number };
type SourceGeometry = { frame: Rect; visible: Rect; radius: number };
type LeavingSlide = { id: number; item: MediaItem; rect: Rect; dir: -1 | 1; frame: HTMLCanvasElement | null };

const reducedMotion = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

function fitRect(nw: number, nh: number, vw = window.innerWidth, vh = window.innerHeight): Rect {
  const availW = Math.max(1, vw - PAD * 2);
  const availH = Math.max(1, vh - PAD * 2);
  const w0 = nw > 0 ? nw : availW;
  const h0 = nh > 0 ? nh : availH;
  const scale = Math.min(availW / w0, availH / h0);
  const width = Math.max(1, Math.round(w0 * scale));
  const height = Math.max(1, Math.round(h0 * scale));
  return {
    left: Math.round((vw - width) / 2),
    top: Math.round((vh - height) / 2),
    width,
    height,
  };
}

function naturalSize(item: MediaItem): { w: number; h: number } | null {
  if (item.width && item.height) return { w: item.width, h: item.height };
  if (item.video && item.video.videoWidth && item.video.videoHeight) {
    return { w: item.video.videoWidth, h: item.video.videoHeight };
  }
  const img = item.source instanceof HTMLImageElement ? item.source : item.source?.querySelector("img");
  if (img && img.naturalWidth && img.naturalHeight) {
    return { w: img.naturalWidth, h: img.naturalHeight };
  }
  if (item.source) {
    const r = item.source.getBoundingClientRect();
    if (r.width > 0 && r.height > 0) return { w: r.width, h: r.height };
  }
  return null;
}

function measureSource(el: HTMLElement | null | undefined): SourceGeometry | null {
  if (!el || !el.isConnected) return null;
  const r = el.getBoundingClientRect();
  if (r.width <= 0 || r.height <= 0) return null;
  let visLeft = Math.max(0, r.left);
  let visTop = Math.max(0, r.top);
  let visRight = Math.min(window.innerWidth, r.right);
  let visBottom = Math.min(window.innerHeight, r.bottom);
  let p = el.parentElement;
  while (p && p !== document.body && p !== document.documentElement) {
    const st = getComputedStyle(p);
    if (st.overflowX !== "visible" || st.overflowY !== "visible") {
      const pr = p.getBoundingClientRect();
      visLeft = Math.max(visLeft, pr.left);
      visTop = Math.max(visTop, pr.top);
      visRight = Math.min(visRight, pr.right);
      visBottom = Math.min(visBottom, pr.bottom);
    }
    p = p.parentElement;
  }
  if (visRight <= visLeft || visBottom <= visTop) return null;
  const radius = parseFloat(getComputedStyle(el).borderRadius) || 0;
  return {
    frame: { left: r.left, top: r.top, width: r.width, height: r.height },
    visible: { left: visLeft, top: visTop, width: visRight - visLeft, height: visBottom - visTop },
    radius,
  };
}

/** Builds a pure-compositor transform (plus clip-path when the thumbnail is
 * cropped by aspect ratio or a scroll strip) mapping `target` onto `source`
 * without animating layout properties. */
function sourceKeyframe(source: SourceGeometry, target: Rect): { keyframe: Keyframe; usesClip: boolean } {
  const s = Math.max(source.frame.width / target.width, source.frame.height / target.height);
  const fx = source.frame.left + source.frame.width / 2;
  const fy = source.frame.top + source.frame.height / 2;
  const tx = target.left + target.width / 2;
  const ty = target.top + target.height / 2;
  const dx = fx - tx;
  const dy = fy - ty;
  const transform = `translate3d(${dx.toFixed(2)}px, ${dy.toFixed(2)}px, 0) scale(${s.toFixed(5)})`;

  const scaledW = target.width * s;
  const scaledH = target.height * s;
  const imgLeft = fx - scaledW / 2;
  const imgTop = fy - scaledH / 2;
  const clipTop = Math.max(0, (source.visible.top - imgTop) / s);
  const clipRight = Math.max(0, (imgLeft + scaledW - (source.visible.left + source.visible.width)) / s);
  const clipBottom = Math.max(0, (imgTop + scaledH - (source.visible.top + source.visible.height)) / s);
  const clipLeft = Math.max(0, (source.visible.left - imgLeft) / s);
  const scaledRadius = source.radius / s;
  const usesClip = clipTop > 0.5 || clipRight > 0.5 || clipBottom > 0.5 || clipLeft > 0.5;

  if (usesClip) {
    return {
      usesClip: true,
      keyframe: {
        transform,
        clipPath: `inset(${clipTop.toFixed(1)}px ${clipRight.toFixed(1)}px ${clipBottom.toFixed(1)}px ${clipLeft.toFixed(1)}px round ${scaledRadius.toFixed(1)}px)`,
      },
    };
  }
  return {
    usesClip: false,
    keyframe: {
      transform,
      borderRadius: `${scaledRadius.toFixed(1)}px`,
    },
  };
}

function targetKeyframe(usesClip: boolean): Keyframe {
  if (usesClip) {
    return {
      transform: "translate3d(0px, 0px, 0) scale(1)",
      clipPath: `inset(0px 0px 0px 0px round ${TARGET_RADIUS}px)`,
    };
  }
  return {
    transform: "translate3d(0px, 0px, 0) scale(1)",
    borderRadius: `${TARGET_RADIUS}px`,
  };
}

function isInViewport(el: HTMLElement): boolean {
  const r = el.getBoundingClientRect();
  return r.top >= 0 && r.left >= 0 && r.bottom <= window.innerHeight && r.right <= window.innerWidth;
}

/** The media viewer over the whole window. Photos and videos zoom out from
 * their thumbnail and back into it on close; arrows slide between items, Esc
 * or clicking the backdrop closes it. */
export function Lightbox({ items, at, onMove, onClose }: MediaView & { onMove: (at: number) => void; onClose: () => void }) {
  const item = items[at]!;
  const rootRef = useRef<HTMLDivElement>(null);
  const backdropRef = useRef<HTMLDivElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const leavingRef = useRef<HTMLDivElement>(null);
  const controlsRef = useRef<HTMLDivElement>(null);
  const videoRef = useRef<FullscreenVideo>(null);
  const anims = useRef<Animation[]>([]);
  const slideTimer = useRef<number | undefined>(undefined);
  const slideSeq = useRef(0);
  const slideDir = useRef<-1 | 1 | 0>(0);
  const closing = useRef(false);
  const hiddenSource = useRef<HTMLElement | null>(null);
  const opened = useRef(false);
  const [leaving, setLeaving] = useState<LeavingSlide | null>(null);
  const [size, setSize] = useState<{ w: number; h: number } | null>(() => naturalSize(item));
  const [viewport, setViewport] = useState(() => ({ w: window.innerWidth, h: window.innerHeight }));

  // Video state inside the viewer.
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [muted, setMuted] = useState(false);

  useFullscreenControls(videoRef, at);

  const revealHiddenSource = () => {
    if (hiddenSource.current) {
      hiddenSource.current.style.visibility = "";
      hiddenSource.current = null;
    }
  };

  // Closing gives the keyboard back to what opened it.
  useLayoutEffect(() => {
    const from = document.activeElement;
    rootRef.current?.focus();
    return () => {
      clearTimeout(slideTimer.current);
      revealHiddenSource();
      if (from instanceof HTMLElement && from.isConnected) from.focus({ preventScroll: true });
    };
  }, []);

  // Track window resizes while open.
  useEffect(() => {
    const onResize = () => setViewport({ w: window.innerWidth, h: window.innerHeight });
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  // Sync size and hidden thumbnail when the active item changes.
  useLayoutEffect(() => {
    setSize(naturalSize(item));
    const src = item.source && item.source.isConnected ? item.source : null;
    if (opened.current && src && !isInViewport(src)) src.scrollIntoView({ block: "nearest", inline: "nearest" });
    if (hiddenSource.current !== src) {
      revealHiddenSource();
      if (src) {
        src.style.visibility = "hidden";
        hiddenSource.current = src;
      }
    }
  }, [item]);

  // Hand off playback state from inline video to viewer video, and back when leaving it.
  useEffect(() => {
    if (item.kind !== "video") {
      setPlaying(false);
      setTime(0);
      setDuration(0);
      setMuted(false);
      return;
    }
    const viewer = videoRef.current;
    const inline = item.video ?? null;
    if (!viewer) return;
    let initialTime = 0;
    let initialMuted = false;
    if (inline) {
      initialTime = inline.currentTime || 0;
      initialMuted = inline.muted;
      inline.pause();
    }
    viewer.muted = initialMuted;
    setMuted(initialMuted);
    setTime(initialTime);
    const applyTime = () => {
      if (initialTime > 0 && Math.abs(viewer.currentTime - initialTime) > 0.05) {
        try {
          viewer.currentTime = initialTime;
        } catch {
          // Ignore seek before buffer is ready.
        }
      }
      setDuration(viewer.duration || 0);
    };
    if (viewer.readyState >= 1) applyTime();
    else viewer.addEventListener("loadedmetadata", applyTime, { once: true });
    if (item.autoplay) viewer.play().catch(() => {});

    return () => {
      viewer.removeEventListener("loadedmetadata", applyTime);
      syncBackToInline(viewer, inline);
      viewer.pause();
    };
  }, [item]);

  const target = fitRect(size?.w ?? viewport.w, size?.h ?? viewport.h, viewport.w, viewport.h);

  // Zoom in from thumbnail on initial open using GPU-only transform + clip/radius.
  useLayoutEffect(() => {
    if (opened.current) return;
    opened.current = true;
    const stage = stageRef.current;
    const backdrop = backdropRef.current;
    const controls = controlsRef.current;
    if (!stage || !backdrop) return;
    const from = reducedMotion() ? null : measureSource(item.source);
    if (!from) {
      if (!reducedMotion()) {
        anims.current.push(backdrop.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 180, easing: "ease-out" }));
        anims.current.push(stage.animate([{ opacity: 0, transform: "scale(0.94)" }, { opacity: 1, transform: "scale(1)" }], { duration: 220, easing: EASE }));
        if (controls) anims.current.push(controls.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 180, easing: "ease-out" }));
      }
      return;
    }
    const { keyframe: startKf, usesClip } = sourceKeyframe(from, target);
    const endKf = targetKeyframe(usesClip);
    if (usesClip) stage.style.borderRadius = "0px";
    const zoom = stage.animate([startKf, endKf], { duration: DURATION, easing: EASE });
    zoom.onfinish = () => {
      if (usesClip) stage.style.borderRadius = "";
    };
    anims.current.push(zoom);
    anims.current.push(backdrop.animate([{ opacity: 0 }, { opacity: 1 }], { duration: DURATION, easing: EASE }));
    if (controls) {
      anims.current.push(controls.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 200, easing: "ease-out" }));
    }
  }, []);

  // Slide incoming and outgoing items horizontally when stepping prev/next.
  useLayoutEffect(() => {
    const dir = slideDir.current;
    if (!dir || !opened.current || closing.current) return;
    slideDir.current = 0;
    if (reducedMotion()) {
      setLeaving(null);
      return;
    }
    const dist = viewport.w;
    const stage = stageRef.current;
    const out = leavingRef.current;
    const running: Animation[] = [];
    if (stage) {
      running.push(
        stage.animate(
          [{ transform: `translate3d(${dir * dist}px, 0, 0)` }, { transform: "translate3d(0, 0, 0)" }],
          { duration: DURATION, easing: EASE },
        ),
      );
    }
    if (out) {
      running.push(
        out.animate(
          [{ transform: "translate3d(0, 0, 0)" }, { transform: `translate3d(${-dir * dist}px, 0, 0)` }],
          { duration: DURATION, easing: EASE, fill: "forwards" },
        ),
      );
    }
    anims.current.push(...running);
    const id = leaving?.id;
    clearTimeout(slideTimer.current);
    const done = () => {
      if (id !== undefined) setLeaving((cur) => (cur?.id === id ? null : cur));
    };
    if (running[0]) running[0].onfinish = done;
    slideTimer.current = window.setTimeout(done, DURATION + 40);
  }, [at]);

  const finishClose = () => {
    clearTimeout(slideTimer.current);
    revealHiddenSource();
    onClose();
  };

  const requestClose = () => {
    if (closing.current) return;
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => {});
      return;
    }
    closing.current = true;
    clearTimeout(slideTimer.current);
    setLeaving(null);
    if (item.kind === "video") {
      syncBackToInline(videoRef.current, item.video ?? null);
      videoRef.current?.pause();
    }
    const stage = stageRef.current;
    const backdrop = backdropRef.current;
    const controls = controlsRef.current;
    if (!stage || !backdrop) {
      finishClose();
      return;
    }
    // Capture in-flight compositor state before canceling active animations.
    const liveStyle = getComputedStyle(stage);
    const liveTransform = liveStyle.transform && liveStyle.transform !== "none" ? liveStyle.transform : "translate3d(0px, 0px, 0) scale(1)";
    const liveClip = liveStyle.clipPath;
    const liveRadius = liveStyle.borderRadius || `${TARGET_RADIUS}px`;
    for (const a of anims.current) a.cancel();
    anims.current = [];
    stage.style.borderRadius = "";

    if (item.source && item.source.isConnected && !isInViewport(item.source)) {
      item.source.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
    const to = reducedMotion() ? null : measureSource(item.source);
    let done = false;
    const finish = () => {
      if (done) return;
      done = true;
      finishClose();
    };
    if (!to) {
      if (reducedMotion()) {
        finish();
        return;
      }
      const anim = stage.animate(
        [{ opacity: 1, transform: liveTransform }, { opacity: 0, transform: "scale(0.92)" }],
        { duration: 180, easing: "ease-out", fill: "forwards" },
      );
      backdrop.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 180, easing: "ease-out", fill: "forwards" });
      controls?.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 120, easing: "ease-out", fill: "forwards" });
      anim.onfinish = finish;
      setTimeout(finish, 240);
      return;
    }
    const { keyframe: endKf, usesClip } = sourceKeyframe(to, target);
    const startKf: Keyframe = usesClip
      ? {
          transform: liveTransform,
          clipPath: liveClip && liveClip !== "none" ? liveClip : `inset(0px 0px 0px 0px round ${TARGET_RADIUS}px)`,
        }
      : {
          transform: liveTransform,
          borderRadius: liveRadius,
        };
    if (usesClip) stage.style.borderRadius = "0px";
    const anim = stage.animate([startKf, endKf], { duration: DURATION, easing: EASE, fill: "forwards" });
    backdrop.animate([{ opacity: 1 }, { opacity: 0 }], { duration: DURATION, easing: EASE, fill: "forwards" });
    controls?.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 140, easing: "ease-out", fill: "forwards" });
    anim.onfinish = finish;
    setTimeout(finish, DURATION + 80);
  };

  const togglePlay = () => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused || v.ended) v.play().catch(() => {});
    else v.pause();
  };
  const toggleMute = () => {
    const v = videoRef.current;
    if (!v) return;
    v.muted = !v.muted;
    setMuted(v.muted);
  };
  const toggleFullscreen = () => {
    const v = videoRef.current;
    if (v) toggleVideoFullscreen(v);
  };

  const many = items.length > 1;
  const step = (by: -1 | 1) => {
    if (closing.current || !many) return;
    for (const a of anims.current) a.cancel();
    anims.current = [];
    clearTimeout(slideTimer.current);
    let frame: HTMLCanvasElement | null = null;
    if (item.kind === "video" && videoRef.current && videoRef.current.videoWidth > 0) {
      try {
        const c = document.createElement("canvas");
        c.width = videoRef.current.videoWidth;
        c.height = videoRef.current.videoHeight;
        c.getContext("2d")?.drawImage(videoRef.current, 0, 0, c.width, c.height);
        frame = c;
      } catch {
        frame = null;
      }
    }
    slideDir.current = by;
    setLeaving(reducedMotion() ? null : { id: ++slideSeq.current, item, rect: target, dir: by, frame });
    onMove((at + by + items.length) % items.length);
  };
  const press = (f: () => void) => (e: Event) => {
    e.stopPropagation();
    f();
  };

  return (
    <div
      ref={rootRef}
      class="lightbox"
      role="dialog"
      aria-modal="true"
      aria-label={
        item.kind === "video"
          ? many
            ? `Video ${at + 1} of ${items.length}`
            : "Video"
          : many
            ? `Image ${at + 1} of ${items.length}`
            : "Image"
      }
      tabIndex={-1}
      onClick={requestClose}
      onKeyDown={(e) => {
        if (document.fullscreenElement) return;
        if (e.key === "Escape") {
          e.preventDefault();
          requestClose();
        } else if (many && (e.key === "ArrowRight" || e.key === "ArrowLeft")) {
          e.preventDefault();
          step(e.key === "ArrowRight" ? 1 : -1);
        } else if (item.kind === "video" && !(e.target instanceof HTMLInputElement)) {
          if (e.key === " ") {
            e.preventDefault();
            togglePlay();
          } else if (e.key === "m" || e.key === "M") {
            e.preventDefault();
            toggleMute();
          } else if (e.key === "f" || e.key === "F") {
            e.preventDefault();
            toggleFullscreen();
          }
        }
      }}
    >
      <div ref={backdropRef} class="lightbox-backdrop" aria-hidden="true" />
      {leaving ? (
        <div
          key={`leaving-${leaving.id}`}
          ref={leavingRef}
          class={"lightbox-stage lightbox-leaving" + (leaving.item.kind === "video" ? " video" : "")}
          aria-hidden="true"
          style={{
            left: `${leaving.rect.left}px`,
            top: `${leaving.rect.top}px`,
            width: `${leaving.rect.width}px`,
            height: `${leaving.rect.height}px`,
          }}
        >
          {leaving.item.kind === "video" ? (
            leaving.frame ? (
              <div
                class="lightbox-frame"
                ref={(el) => {
                  if (el && leaving.frame && el.firstChild !== leaving.frame) {
                    el.replaceChildren(leaving.frame);
                  }
                }}
              />
            ) : null
          ) : (
            <img src={leaving.item.url} alt="" />
          )}
        </div>
      ) : null}
      <div
        key={at}
        ref={stageRef}
        class={"lightbox-stage" + (item.kind === "video" ? " video" : "") + (playing ? " playing" : "")}
        style={{
          left: `${target.left}px`,
          top: `${target.top}px`,
          width: `${target.width}px`,
          height: `${target.height}px`,
        }}
        onClick={(e) => {
          if (item.kind === "video") {
            e.stopPropagation();
            togglePlay();
          }
        }}
      >
        {item.kind === "video" ? (
          <>
            <video
              key={item.url}
              ref={videoRef}
              src={item.url}
              playsInline
              aria-label={item.name ?? "Video"}
              onLoadedMetadata={(e) => {
                const { videoWidth: w, videoHeight: h, duration: d } = e.currentTarget;
                if (w && h) setSize({ w, h });
                setDuration(d || 0);
              }}
              onPlay={() => setPlaying(true)}
              onPause={() => setPlaying(false)}
              onTimeUpdate={(e) => setTime(e.currentTarget.currentTime)}
              onDurationChange={(e) => setDuration(e.currentTarget.duration || 0)}
              onVolumeChange={(e) => setMuted(e.currentTarget.muted)}
            />
            <VideoControls
              playing={playing}
              time={time}
              duration={duration}
              muted={muted}
              onTogglePlay={togglePlay}
              onSeek={(t) => {
                const v = videoRef.current;
                if (v) v.currentTime = t;
              }}
              onToggleMute={toggleMute}
              onFullscreen={toggleFullscreen}
            />
          </>
        ) : (
          <img
            key={item.url}
            src={item.url}
            alt={item.name ?? ""}
            onLoad={(e) => {
              const { naturalWidth: w, naturalHeight: h } = e.currentTarget;
              if (w && h) setSize({ w, h });
            }}
          />
        )}
      </div>
      <div ref={controlsRef} class="lightbox-controls">
        <button type="button" class="lightbox-btn close" aria-label="Close" title="Close (Esc)" onClick={press(requestClose)}>
          <Glyph d="M4 4l8 8M12 4l-8 8" size={16} />
        </button>
        {many ? (
          <>
            <button type="button" class="lightbox-btn prev" aria-label="Previous" title="Previous (←)" onClick={press(() => step(-1))}>
              <Glyph d="M10 3L5 8l5 5" size={18} />
            </button>
            <button type="button" class="lightbox-btn next" aria-label="Next" title="Next (→)" onClick={press(() => step(1))}>
              <Glyph d="M6 3l5 5-5 5" size={18} />
            </button>
            <span class="lightbox-count">
              {at + 1} / {items.length}
            </span>
          </>
        ) : null}
      </div>
    </div>
  );
}

function syncBackToInline(viewer: HTMLVideoElement | null, inline: HTMLVideoElement | null) {
  if (!viewer || !inline) return;
  inline.muted = viewer.muted;
  const t = viewer.currentTime;
  if (Number.isFinite(t) && t >= 0 && Math.abs(inline.currentTime - t) > 0.05) {
    try {
      inline.currentTime = t;
    } catch {
      // Ignore if the inline video hasn't loaded metadata yet.
    }
  }
}
