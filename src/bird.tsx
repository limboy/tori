import type { ComponentChildren } from "preact";
import { Glyph } from "./composer";

/** The bird of the app's icon (resources/icon.svg), on its own. It breathes, and blinks now and then. */
export function Bird({ size = 76 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="230 256 580 520" aria-hidden="true">
      <defs>
        <linearGradient id="bird-coral" gradientUnits="userSpaceOnUse" x1="330" y1="290" x2="640" y2="770">
          <stop offset="0" stop-color="#F7814F" />
          <stop offset="1" stop-color="#DC4526" />
        </linearGradient>
      </defs>
      <g class="body">
        <path d="M690 446 L798 488 L690 530 Z" fill="#F4AE3E" stroke="#F4AE3E" stroke-width="18" stroke-linejoin="round" />
        <path d="M330 650 L282 768 L432 712 Z" fill="url(#bird-coral)" stroke="url(#bird-coral)" stroke-width="22" stroke-linejoin="round" />
        <circle cx="500" cy="524" r="228" fill="url(#bird-coral)" />
        <g class="eye">
          <circle cx="612" cy="446" r="25" fill="#2A1A14" />
          <circle cx="620" cy="438" r="7.5" fill="#FFFFFF" />
        </g>
      </g>
    </svg>
  );
}

/** What a view with nothing in it says, under its icon, or the bird where writing starts. */
export function Empty(props: { icon?: string; title: string; children?: ComponentChildren }) {
  return (
    <div class="empty">
      {props.icon ? (
        <span class="empty-art"><Glyph d={props.icon} size={24} /></span>
      ) : (
        <span class="empty-art bird"><Bird /></span>
      )}
      <strong>{props.title}</strong>
      {props.children}
    </div>
  );
}
