import { useEffect, useRef, useState } from "preact/hooks";
import { firstFrame } from "./composer";
import type { MediaItem } from "./lightbox";

export const PLAY = "M5.5 3.8v8.4a.6.6 0 0 0 .9.5l6.6-4.2a.6.6 0 0 0 0-1L6.4 3.3a.6.6 0 0 0-.9.5z";
export const PAUSE = "M4.5 3h2.2v10H4.5zM9.3 3h2.2v10H9.3z";
export const EXPAND = "M9.5 2.5h4v4M13.5 2.5L9 7M6.5 13.5h-4v-4M2.5 13.5L7 9";
export const VOLUME_ON = "M2.8 6h2.4L8.6 3.2v9.6L5.2 10H2.8zM10.9 5.6a3.4 3.4 0 0 1 0 4.8M12.6 3.8a6 6 0 0 1 0 8.4";
export const VOLUME_OFF = "M2.8 6h2.4L8.6 3.2v9.6L5.2 10H2.8zM11 6.1l3.4 3.8M14.4 6.1L11 9.9";

export type FullscreenVideo = HTMLVideoElement & {
  webkitEnterFullscreen?: () => void;
  webkitExitFullscreen?: () => void;
};

/** Uses the standard Fullscreen API first so WKWebView promotes the window to
 * true macOS fullscreen and fires fullscreenchange; falls back to
 * webkitEnterFullscreen only when requestFullscreen is unavailable or fails. */
export function toggleVideoFullscreen(v: FullscreenVideo) {
  if (document.fullscreenElement) {
    document.exitFullscreen().catch(() => {});
    return;
  }
  if (v.requestFullscreen) {
    v.requestFullscreen().catch(() => v.webkitEnterFullscreen?.());
  } else {
    v.webkitEnterFullscreen?.();
  }
}

/** Keeps a video element's native controls shown only while it is fullscreen. */
export function useFullscreenControls(ref: { current: FullscreenVideo | null }, key?: unknown) {
  useEffect(() => {
    const v = ref.current;
    if (!v) return;
    const sync = () => {
      v.controls = document.fullscreenElement === v;
    };
    const onWebkitBegin = () => {
      v.controls = true;
    };
    const onWebkitEnd = () => {
      v.controls = document.fullscreenElement === v;
    };
    document.addEventListener("fullscreenchange", sync);
    v.addEventListener("webkitbeginfullscreen", onWebkitBegin);
    v.addEventListener("webkitendfullscreen", onWebkitEnd);
    return () => {
      document.removeEventListener("fullscreenchange", sync);
      v.removeEventListener("webkitbeginfullscreen", onWebkitBegin);
      v.removeEventListener("webkitendfullscreen", onWebkitEnd);
    };
  }, [ref, key]);
}

export function VideoControls(props: {
  playing: boolean;
  time: number;
  duration: number;
  muted: boolean;
  hidden?: boolean;
  onTogglePlay: () => void;
  onSeek: (time: number) => void;
  onToggleMute: () => void;
  onFullscreen: () => void;
}) {
  const playLabel = props.playing ? "Pause" : "Play";
  const muteLabel = props.muted ? "Unmute" : "Mute";
  const stop = (fn: () => void) => (e: Event) => {
    e.stopPropagation();
    fn();
  };
  return (
    <div class="vc" hidden={props.hidden} onClick={(e) => e.stopPropagation()}>
      <button type="button" aria-label={playLabel} title={playLabel} onClick={stop(props.onTogglePlay)}>
        <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
          <path d={props.playing ? PAUSE : PLAY} fill="currentColor" stroke="currentColor" stroke-width="0.6" stroke-linejoin="round" />
        </svg>
      </button>
      {props.duration > 0 ? (
        <input
          type="range"
          aria-label="Seek"
          min={0}
          max={props.duration}
          step="any"
          value={props.time}
          style={{ "--p": `${Math.min(100, (props.time / props.duration) * 100)}%` }}
          onClick={(e) => e.stopPropagation()}
          onInput={(e) => {
            e.stopPropagation();
            props.onSeek(Number(e.currentTarget.value));
          }}
        />
      ) : null}
      <button
        type="button"
        class="mute"
        aria-label={muteLabel}
        title={muteLabel}
        aria-pressed={props.muted}
        onClick={stop(props.onToggleMute)}
      >
        <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
          <path
            d={props.muted ? VOLUME_OFF : VOLUME_ON}
            stroke="currentColor"
            stroke-width="1.5"
            fill="none"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>
      <button type="button" class="full" aria-label="Full screen" title="Full screen" onClick={stop(props.onFullscreen)}>
        <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true">
          <path d={EXPAND} stroke="currentColor" stroke-width="1.6" fill="none" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
    </div>
  );
}

/** The most a video takes in a post, in CSS pixels. */
const MAX_W = 460;
const MAX_H = 340;

/** A video in a post: clicking the frame plays or pauses it inline; the
 * bottom bar holds play/pause, seek, mute, and an expand/fullscreen button
 * that zooms the video into the in-window viewer (when `onOpen` is given)
 * or falls back to system fullscreen.
 *
 * Until a video loads, the box it will fill is laid out from width and
 * height, its frame size. A video whose size isn't known yet stays folded
 * until it is, rather than showing a box of the wrong size, and onSize
 * gets it to keep. */
export function Video(props: {
  src: string;
  name: string;
  width?: number;
  height?: number;
  /** The most it takes, in CSS pixels; a post's limits by default. */
  maxW?: number;
  maxH?: number;
  onError: () => void;
  onSize?: (width: number, height: number) => void;
  onOpen?: (item: MediaItem) => void;
}) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const ref = useRef<FullscreenVideo>(null);
  const [size, setSize] = useState(() => (props.width && props.height ? { w: props.width, h: props.height } : null));
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [muted, setMuted] = useState(false);

  useFullscreenControls(ref);

  const toggle = () => {
    const v = ref.current;
    if (!v) return;
    if (v.paused || v.ended) v.play().catch(() => {});
    else v.pause();
  };
  const toggleMute = () => {
    const v = ref.current;
    if (!v) return;
    v.muted = !v.muted;
    setMuted(v.muted);
  };
  const fullscreen = () => {
    const v = ref.current;
    if (!v) return;
    if (!props.onOpen) {
      toggleVideoFullscreen(v);
      return;
    }
    props.onOpen({
      kind: "video",
      url: props.src,
      name: props.name,
      source: wrapRef.current,
      width: size?.w || v.videoWidth || undefined,
      height: size?.h || v.videoHeight || undefined,
      video: v,
      autoplay: !v.paused && !v.ended,
    });
  };

  // As wide as the column, the most width, the frame and the most height allow, never upscaled.
  const maxW = props.maxW ?? MAX_W;
  const maxH = props.maxH ?? MAX_H;
  const box = size ? { width: `min(100%, ${maxW}px, ${size.w}px, ${(maxH * size.w) / size.h}px)` } : undefined;

  return (
    <div ref={wrapRef} class={"video" + (playing ? " playing" : "") + (size ? " sized" : " sizing")} style={box}>
      <video
        ref={ref}
        style={size ? { aspectRatio: `${size.w} / ${size.h}` } : undefined}
        onLoadedMetadata={(e) => {
          const { videoWidth: w, videoHeight: h } = e.currentTarget;
          if (!w || !h) return;
          if (!size) setSize({ w, h });
          if (w !== props.width || h !== props.height) props.onSize?.(w, h);
        }}
        src={firstFrame(props.src)}
        preload="metadata"
        playsInline
        aria-label={props.name}
        onClick={toggle}
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onTimeUpdate={(e) => setTime(e.currentTarget.currentTime)}
        onSeeked={(e) => setTime(e.currentTarget.currentTime)}
        onDurationChange={(e) => setDuration(e.currentTarget.duration || 0)}
        onVolumeChange={(e) => setMuted(e.currentTarget.muted)}
        onError={props.onError}
      />
      <VideoControls
        playing={playing}
        time={time}
        duration={duration}
        muted={muted}
        onTogglePlay={toggle}
        onSeek={(t) => {
          const v = ref.current;
          if (v) v.currentTime = t;
        }}
        onToggleMute={toggleMute}
        onFullscreen={fullscreen}
      />
    </div>
  );
}
