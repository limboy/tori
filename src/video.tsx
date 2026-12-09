import { useEffect, useRef, useState } from "preact/hooks";
import { firstFrame } from "./composer";

const PLAY = "M5.5 3.8v8.4a.6.6 0 0 0 .9.5l6.6-4.2a.6.6 0 0 0 0-1L6.4 3.3a.6.6 0 0 0-.9.5z";
const PAUSE = "M4.5 3h2.2v10H4.5zM9.3 3h2.2v10H9.3z";
const EXPAND = "M9.5 2.5h4v4M13.5 2.5L9 7M6.5 13.5h-4v-4M2.5 13.5L7 9";

type FullscreenVideo = HTMLVideoElement & { webkitEnterFullscreen?: () => void };

/** A video in a post: its first frame until played, with a round play
 * button at the bottom left, a seek bar while it plays, and a fullscreen
 * button at the bottom right. WebKit's own controls can't be moved or
 * restyled, so these stand in for them; fullscreen uses the system's. */
export function Video(props: { src: string; name: string; onError: () => void }) {
  const ref = useRef<FullscreenVideo>(null);
  const [playing, setPlaying] = useState(false);
  const [started, setStarted] = useState(false);
  const [time, setTime] = useState(0);
  const [duration, setDuration] = useState(0);

  // Out of fullscreen, the page's controls; in it, the system's.
  useEffect(() => {
    const v = ref.current;
    if (!v) return;
    const sync = () => (v.controls = document.fullscreenElement === v);
    document.addEventListener("fullscreenchange", sync);
    return () => document.removeEventListener("fullscreenchange", sync);
  }, []);

  const toggle = () => {
    const v = ref.current;
    if (!v) return;
    if (v.paused || v.ended) v.play().catch(() => {});
    else v.pause();
  };
  const fullscreen = () => {
    const v = ref.current;
    if (!v) return;
    if (v.webkitEnterFullscreen) v.webkitEnterFullscreen();
    else v.requestFullscreen().catch(() => {});
  };
  const label = playing ? "Pause" : "Play";

  return (
    <div class={"video" + (playing ? " playing" : "")}>
      <video
        ref={ref}
        src={firstFrame(props.src)}
        preload="metadata"
        playsInline
        aria-label={props.name}
        onClick={toggle}
        onPlay={() => {
          setPlaying(true);
          setStarted(true);
        }}
        onPause={() => setPlaying(false)}
        onTimeUpdate={(e) => setTime(e.currentTarget.currentTime)}
        onDurationChange={(e) => setDuration(e.currentTarget.duration || 0)}
        onError={props.onError}
      />
      <div class="vc">
        <button aria-label={label} title={label} onClick={toggle}>
          <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
            <path d={playing ? PAUSE : PLAY} fill="currentColor" stroke="currentColor" stroke-width="0.6" stroke-linejoin="round" />
          </svg>
        </button>
        {started && duration ? (
          <input
            type="range"
            aria-label="Seek"
            min={0}
            max={duration}
            step="any"
            value={time}
            style={{ "--p": `${(time / duration) * 100}%` }}
            onInput={(e) => {
              const v = ref.current;
              if (v) v.currentTime = Number(e.currentTarget.value);
            }}
          />
        ) : null}
        <button class="full" aria-label="Full screen" title="Full screen" onClick={fullscreen}>
          <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true">
            <path d={EXPAND} stroke="currentColor" stroke-width="1.6" fill="none" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
      </div>
    </div>
  );
}
