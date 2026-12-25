/** The heart that adds a post to Favorites. */
const LIKE_PATH =
  "M16.5 2c-1.666 0-3.278.707-4.5 1.937C10.778 2.707 9.166 2 7.5 2c-4.122 0-7 3.084-7 7.5 0 4.628 4.345 9.962 10.811 13.272a1.507 1.507 0 0 0 1.378 0C19.155 19.462 23.5 14.128 23.5 9.5c0-4.416-2.878-7.5-7-7.5zM12 20.876c-5.692-2.98-9.5-7.53-9.5-11.376 0-3.341 1.963-5.5 5-5.5 2 0 3.75 1.75 4.5 3.5.75-1.75 2.5-3.5 4.5-3.5 3.038 0 5 2.159 5 5.5 0 3.847-3.808 8.396-9.5 11.376z";
const LIKE_FILLED_PATH =
  "M16.5 2c-1.666 0-3.278.707-4.5 1.937C10.778 2.707 9.166 2 7.5 2c-4.122 0-7 3.084-7 7.5 0 4.628 4.345 9.962 10.811 13.272a1.507 1.507 0 0 0 1.378 0C19.155 19.462 23.5 14.128 23.5 9.5c0-4.416-2.878-7.5-7-7.5z";

export function LikeIcon({ size = 15, filled = false }: { size?: number; filled?: boolean }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
      <path d={filled ? LIKE_FILLED_PATH : LIKE_PATH} fill-rule="evenodd" clip-rule="evenodd" />
    </svg>
  );
}

/** A speech bubble for comments and replies. */
export function ReplyIcon({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true">
      <path d="M5.5 3h13A4.5 4.5 0 0 1 23 7.5v6.5a4.5 4.5 0 0 1-4.5 4.5H18v4L13.5 18.5h-8A4.5 4.5 0 0 1 1 14V7.5A4.5 4.5 0 0 1 5.5 3z" />
    </svg>
  );
}

/** An arrow turning back, for answering a comment. */
export function AnswerIcon({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true">
      <path d="M10.5 4.2v4.3c7 .4 11 4.4 11.5 11.3-2.5-3.5-6-5.1-11.5-5.1V19L2 11.6z" />
    </svg>
  );
}

/** A filled pushpin for the posts and articles kept at the top of a timeline. */
const PIN_PATH = "M7 1.5h10V3c0 .8-.6 1.3-1.4 1.6l.5 5.2c2 1 3.4 2.7 3.4 4.7 0 .6-.4 1-1 1H13v5L12 23l-1-2.5v-5H5.5c-.6 0-1-.4-1-1 0-2 1.4-3.7 3.4-4.7l.5-5.2C7.6 4.3 7 3.8 7 3z";

export function PinIcon({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
      <path d={PIN_PATH} />
    </svg>
  );
}

export function MoreIcon({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" aria-hidden="true" fill="currentColor">
      <circle cx="3.5" cy="8" r="1.25" />
      <circle cx="8" cy="8" r="1.25" />
      <circle cx="12.5" cy="8" r="1.25" />
    </svg>
  );
}
