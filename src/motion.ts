/**
 * Plays a short animation in answer to a click, and only then: a CSS
 * animation on a state (a filled heart, say) would play again each time the
 * list shows it. Does nothing when the user prefers less motion.
 */
export function play(el: Element | null | undefined, frames: Keyframe[], duration: number, easing = "ease-out") {
  if (!el || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  el.animate(frames, { duration, easing });
}
