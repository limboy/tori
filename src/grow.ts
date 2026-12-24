/**
 * Makes a textarea as tall as its text. Measuring collapses it for a moment,
 * and whatever scrolls around it would shrink and lose its scroll, so `holder`,
 * an element around the textarea, keeps its height meanwhile.
 */
export function growToText(el: HTMLTextAreaElement, holder: HTMLElement | null = el.parentElement) {
  if (holder) holder.style.height = holder.getBoundingClientRect().height + "px";
  el.style.height = "auto";
  el.style.height = el.scrollHeight + "px";
  if (holder) holder.style.height = "";
}
