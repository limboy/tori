/**
 * Whether a key press belongs to an input method (Chinese, Japanese…) whose
 * candidate panel is open. WebKit ends the composition before the Enter that
 * confirms it arrives, so that Enter has isComposing false; keyCode 229 still
 * marks it as the input method's.
 */
export const composing = (e: KeyboardEvent) => e.isComposing || e.keyCode === 229;
