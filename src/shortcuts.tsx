import { useLayoutEffect, useRef } from "preact/hooks";

const GROUPS: { name: string; keys: [string[], string][] }[] = [
  {
    name: "Get around",
    keys: [
      [["⌘F"], "Search"],
      [["⌘0"], "Activities"],
      [["⌘1 – ⌘9"], "Your first nine tags"],
      [["↑", "↓"], "Move between posts"],
      [["Return"], "Open a post"],
      [["Esc", "⌘["], "Back to the list"],
      [["⌘\\"], "Show or hide the sidebar"],
    ],
  },
  {
    name: "Write",
    keys: [
      [["⌘N"], "New post"],
      [["⌥⌘N"], "New article"],
      [["⌘L"], "Write here: a post, or a comment in a thread"],
      [["Return"], "Post"],
      [["⇧Return"], "New line; continues a list"],
      [["Tab", "⇧Tab"], "Indent or nest a list item, and back"],
      [["⌘B", "⌘I", "⌘K"], "Bold, italic, link"],
      [["#", "@"], "Add a tag, ask an agent"],
    ],
  },
  {
    name: "Select",
    keys: [
      [["⌘click"], "Select a post"],
      [["⇧click"], "Select up to a post"],
      [["⌘⌫"], "Move the selected posts to Trash"],
    ],
  },
];

/** The keyboard shortcuts, from Help → Keyboard Shortcuts or ⌘/. */
export function Shortcuts({ onClose }: { onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const from = document.activeElement;
    ref.current?.focus();
    return () => {
      if (from instanceof HTMLElement && from.isConnected) from.focus({ preventScroll: true });
    };
  }, []);
  return (
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div
        ref={ref}
        class="dialog shortcuts"
        role="dialog"
        aria-modal="true"
        aria-label="Keyboard shortcuts"
        tabIndex={-1}
        onKeyDown={(e) => {
          if (e.key !== "Escape") return;
          e.preventDefault();
          onClose();
        }}
      >
        <strong class="shortcuts-title">Keyboard shortcuts</strong>
        {GROUPS.map((g) => (
          <section key={g.name}>
            <h2 class="label">{g.name}</h2>
            <dl>
              {g.keys.map(([keys, what]) => (
                <div key={what}>
                  <dt>{what}</dt>
                  <dd>
                    {keys.map((k) => (
                      <kbd key={k}>{k}</kbd>
                    ))}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
        <div class="dialog-actions">
          <div class="tag-save-actions">
            <button class="btn" onClick={onClose}>
              Done
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
