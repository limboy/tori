import { Settings, events, type Font, type Look } from "./mygo";

/** The font stack of each font choice. */
export const FONT_STACKS: Record<Font, string> = {
  system: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", Inter, system-ui, sans-serif',
  serif: 'ui-serif, "New York", "Iowan Old Style", Charter, Georgia, serif',
  rounded: 'ui-rounded, "SF Pro Rounded", -apple-system, system-ui, sans-serif',
  mono: 'ui-monospace, "SF Mono", Menlo, Consolas, monospace',
};

export const FONTS: { id: Font; label: string }[] = [
  { id: "system", label: "System" },
  { id: "serif", label: "Serif" },
  { id: "rounded", label: "Rounded" },
  { id: "mono", label: "Mono" },
];

export const MIN_SIZE = 12;
export const MAX_SIZE = 24;
export const DEFAULT_SIZE = 15;

/** applyLook sets the font and size of posts and the composer, through
 * the --post-font and --post-size CSS variables. The appearance needs
 * nothing here: the app sets it natively and pages follow it. */
export function applyLook(look: Pick<Look, "font" | "fontSize">) {
  const root = document.documentElement.style;
  root.setProperty("--post-font", FONT_STACKS[look.font] ?? FONT_STACKS.system);
  root.setProperty("--post-size", `${look.fontSize || DEFAULT_SIZE}px`);
}

/** followLook applies the saved look and every change to it. */
export function followLook() {
  Settings.look().then(applyLook).catch(() => {});
  return events.toriLook.on(applyLook);
}
