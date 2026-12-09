import { useEffect, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Settings, events, type Appearance, type SettingsInfo } from "./mygo";
import { sizeLabel } from "./composer";

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

const LOOKS: { id: Appearance; label: string }[] = [
  { id: "system", label: "System" },
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
];

/** The Settings window: appearance and where the library lives. */
export function SettingsPage() {
  const [info, setInfo] = useState<SettingsInfo | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const load = () =>
    Settings.get()
      .then(setInfo)
      .catch((e) => setError(message(e)));

  useEffect(() => {
    document.title = "Settings";
    load();
    // Counts change as posts come and go in the main window.
    return events.toriChanged.on(load);
  }, []);

  const setLook = async (a: Appearance) => {
    if (!info || info.appearance === a) return;
    setInfo({ ...info, appearance: a });
    try {
      await Settings.setAppearance(a);
    } catch (e) {
      setError(message(e));
      load();
    }
  };

  const relocate = async (fn: () => Promise<SettingsInfo>) => {
    setBusy(true);
    setError("");
    try {
      setInfo(await fn());
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <main class="settings">
      <section>
        <h2>Appearance</h2>
        <div class="looks" role="radiogroup" aria-label="Appearance">
          {LOOKS.map((l) => (
            <button
              key={l.id}
              class="look"
              role="radio"
              aria-checked={info?.appearance === l.id}
              onClick={() => setLook(l.id)}
            >
              <span class={"look-preview " + l.id} aria-hidden="true">
                <Mini theme="light" />
                {l.id === "system" ? <Mini theme="dark" half /> : null}
                {l.id === "dark" ? <Mini theme="dark" /> : null}
              </span>
              <span class="look-label">{l.label}</span>
            </button>
          ))}
        </div>
      </section>

      <section>
        <h2>Library</h2>
        <div class="library">
          <span class="folder" aria-hidden="true">
            <svg width="30" height="26" viewBox="0 0 30 26">
              <path d="M2 5a3 3 0 0 1 3-3h6.2a3 3 0 0 1 2.3 1.1L15 5h10a3 3 0 0 1 3 3v13a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3z" fill="#7fb0e8" />
              <path d="M2 9a2 2 0 0 1 2-2h22a2 2 0 0 1 2 2v12a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3z" fill="#5d97dc" />
            </svg>
          </span>
          <span class="library-text">
            <span class="library-path" title={info?.library}>
              {info?.library ?? " "}
              {info?.isDefault ? <span class="badge">Default</span> : null}
            </span>
            <span class="library-meta">
              {info
                ? `${count(info.posts, "post")} · ${count(info.attachments, "attachment")} · ${sizeLabel(info.size)}`
                : " "}
            </span>
          </span>
        </div>
        <div class="library-actions">
          <button class="btn" disabled={busy} onClick={() => Settings.revealLibrary()}>
            Show in Finder
          </button>
          <span style={{ flex: 1 }} />
          {info && !info.isDefault ? (
            <button class="btn" disabled={busy} onClick={() => relocate(Settings.useDefaultLibrary)}>
              Use Default Location
            </button>
          ) : null}
          <button class="btn primary" disabled={busy} onClick={() => relocate(Settings.chooseLibrary)}>
            {busy ? "Moving…" : "Change…"}
          </button>
        </div>
        {error ? <p class="settings-error">{error}</p> : null}
        <p class="settings-hint">
          Your posts, tags and attachments live in this folder. Changing it moves them there. To use a library on
          more than one Mac, move it into a synced folder such as iCloud Drive, then choose that folder on the other
          Mac.
        </p>
      </section>
    </main>
  );
}

function count(n: number, word: string) {
  return `${n.toLocaleString()} ${word}${n === 1 ? "" : "s"}`;
}

/** A tiny drawing of the Tori window in one theme. */
function Mini(props: { theme: "light" | "dark"; half?: boolean }) {
  return (
    <span class={"mini " + props.theme + (props.half ? " half" : "")}>
      <span class="mini-side">
        <i />
        <i />
        <i />
      </span>
      <span class="mini-main">
        <i />
        <i class="short" />
        <i />
        <b />
      </span>
    </span>
  );
}
