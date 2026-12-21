import type { JSX } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { CloudSync, type CloudStatus, Settings, events, type Appearance, type CLIStatus, type Font, type Profile, type SettingsInfo } from "./mygo";
import { sizeLabel } from "./composer";
import { DEFAULT_SIZE, FONTS, FONT_STACKS, MAX_SIZE, MIN_SIZE, applyLook } from "./look";
import { AvatarPicker } from "./avatar";
import { AgentsPane } from "./agents";

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

const LOOKS: { id: Appearance; label: string }[] = [
  { id: "system", label: "System" },
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
];

type Pane = "appearance" | "profile" | "library" | "agents" | "cli";

const PANES: { id: Pane; label: string; icon: JSX.Element }[] = [
  {
    id: "appearance",
    label: "Appearance",
    icon: (
      <svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true">
        <circle cx="11" cy="11" r="8.2" fill="none" stroke="currentColor" stroke-width="1.5" />
        <path d="M11 2.8a8.2 8.2 0 0 1 0 16.4z" fill="currentColor" />
      </svg>
    ),
  },
  {
    id: "profile",
    label: "Profile",
    icon: (
      <svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true" stroke="currentColor" stroke-width="1.5" fill="none">
        <circle cx="11" cy="11" r="8.5" />
        <circle cx="11" cy="8.5" r="2.8" />
        <path d="M5.2 17a6.4 6.4 0 0 1 11.6 0" />
      </svg>
    ),
  },
  {
    id: "library",
    label: "Library",
    icon: (
      <svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true">
        <path
          d="M2.8 6.2a2 2 0 0 1 2-2h3.6a2 2 0 0 1 1.5.7l1.1 1.3h6.2a2 2 0 0 1 2 2v8.6a2 2 0 0 1-2 2H4.8a2 2 0 0 1-2-2z"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
          stroke-linejoin="round"
        />
        <path d="M2.8 9.2h16.4" stroke="currentColor" stroke-width="1.5" />
      </svg>
    ),
  },
  {
    id: "agents",
    label: "Agents",
    icon: (
      <svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true">
        <path
          d="M11 3.2v2.3M6.2 7.2h9.6a2 2 0 0 1 2 2v6.4a2 2 0 0 1-2 2H6.2a2 2 0 0 1-2-2V9.2a2 2 0 0 1 2-2zM2.4 11.4v2.2M19.6 11.4v2.2"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
          stroke-linecap="round"
          stroke-linejoin="round"
        />
        <circle cx="8.6" cy="12.2" r="1.25" fill="currentColor" />
        <circle cx="13.4" cy="12.2" r="1.25" fill="currentColor" />
      </svg>
    ),
  },
  {
    id: "cli",
    label: "CLI",
    icon: (
      <svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true">
        <rect x="2.8" y="4" width="16.4" height="14" rx="2.5" fill="none" stroke="currentColor" stroke-width="1.5" />
        <path
          d="M6.8 8.8l3.2 2.4-3.2 2.4M11.4 13.6h4"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
          stroke-linecap="round"
          stroke-linejoin="round"
        />
      </svg>
    ),
  },
];

/** The Settings window: appearance, text, library, agents, and CLI. */
export function SettingsPage() {
  const [tab, setTab] = useState<Pane>("appearance");
  const [info, setInfo] = useState<SettingsInfo | null>(null);
  const [cli, setCli] = useState<CLIStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [cliBusy, setCliBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState("");
  const copyTimer = useRef<number | undefined>(undefined);

  const load = () =>
    Settings.get()
      .then(setInfo)
      .catch((e) => setError(message(e)));

  // The window takes the page's height, as the content changes. It opens
  // hidden and shows once told its height, so the first one is measured
  // right after the first render: a hidden window may not run
  // ResizeObserver until it shows.
  const page = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    const el = page.current;
    if (!el) return;
    let last = 0;
    const fit = () => {
      const h = Math.ceil(el.getBoundingClientRect().height);
      if (h !== last) Settings.fitWindow((last = h)).catch(() => {});
    };
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // The window's title is the pane's, as in macOS's own Settings windows.
  useEffect(() => {
    document.title = PANES.find((p) => p.id === tab)!.label;
  }, [tab]);

  useEffect(() => {
    load();
    // Counts change as posts come and go in the main window.
    return events.toriChanged.on(load);
  }, []);

  useEffect(() => {
    Settings.cliStatus()
      .then(setCli)
      .catch(() => {});
    const off = events.toriCli.on(setCli);
    return () => {
      off();
      clearTimeout(copyTimer.current);
    };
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

  // Font and size show at once here; saving follows, one save at a time
  // with the latest values, so a dragged slider can't end on an older one.
  // Other windows change as each save broadcasts.
  const wanted = useRef<{ font: Font; fontSize: number } | null>(null);
  const saving = useRef(false);
  const setText = async (font: Font, fontSize: number) => {
    if (!info) return;
    setInfo({ ...info, font, fontSize });
    applyLook({ font, fontSize });
    wanted.current = { font, fontSize };
    if (saving.current) return;
    saving.current = true;
    try {
      let saved = { font: info.font, fontSize: info.fontSize };
      while (wanted.current) {
        const w = wanted.current;
        wanted.current = null;
        if (w.font !== saved.font) await Settings.setFont(w.font);
        if (w.fontSize !== saved.fontSize) await Settings.setFontSize(w.fontSize);
        saved = w;
      }
    } catch (e) {
      wanted.current = null;
      setError(message(e));
      load();
    } finally {
      saving.current = false;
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

  const runCLIAction = async (fn: () => Promise<CLIStatus>) => {
    setCliBusy(true);
    setError("");
    try {
      setCli(await fn());
    } catch (e) {
      setError(message(e));
    } finally {
      setCliBusy(false);
    }
  };

  const copyCommand = () => {
    navigator.clipboard?.writeText("tori schema").catch(() => {});
    clearTimeout(copyTimer.current);
    setCopied(true);
    copyTimer.current = window.setTimeout(() => setCopied(false), 1500);
  };

  const pane = PANES.find((p) => p.id === tab)!;
  const cliState = cli?.state;
  const cliBadge =
    cliState === "installed"
      ? { label: "Installed", cls: "badge ok" }
      : cliState === "outdated"
        ? { label: "Update Available", cls: "badge warn" }
        : cliState === "conflict"
          ? { label: "Conflict", cls: "badge warn" }
          : cliState === "not_installed"
            ? { label: "Not Installed", cls: "badge" }
            : null;
  const cliDesc = !cli
    ? " "
    : cli.state === "installed"
      ? `Linked at ${cli.path}`
      : cli.state === "outdated"
        ? `Currently points to ${cli.target ?? "another copy of Tori"}`
        : cli.state === "conflict"
          ? `${cli.path} already exists and does not belong to Tori`
          : `Installs a link at ${cli.path}`;

  return (
    <main class="settings" ref={page}>
      <header class="set-toolbar">
        <h1 class="set-title">{pane.label}</h1>
        <nav class="set-tabs" role="tablist" aria-label="Settings">
          {PANES.map((p) => (
            <button
              key={p.id}
              class="set-tab"
              role="tab"
              aria-selected={tab === p.id}
              onClick={() => {
                setTab(p.id);
                setError("");
              }}
            >
              {p.icon}
              <span>{p.label}</span>
            </button>
          ))}
        </nav>
      </header>

      {tab === "appearance" ? (
        <div class="set-body" role="tabpanel" aria-label="Appearance">
          <div class="group">
            <div class="set-row">
              <span class="set-label">Appearance</span>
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
            </div>
          </div>

          <div class="group">
            <div class="set-row">
              <span class="set-label">Font</span>
              <div class="segmented" role="radiogroup" aria-label="Font">
                {FONTS.map((f) => (
                  <button
                    key={f.id}
                    role="radio"
                    aria-checked={info?.font === f.id}
                    style={{ fontFamily: FONT_STACKS[f.id] }}
                    onClick={() => info && setText(f.id, info.fontSize)}
                  >
                    {f.label}
                  </button>
                ))}
              </div>
            </div>
            <div class="set-row">
              <span class="set-label">Text size</span>
              <div class="size-row">
                {info && info.fontSize !== DEFAULT_SIZE ? (
                  <button class="link-btn" onClick={() => setText(info.font, DEFAULT_SIZE)}>
                    Reset
                  </button>
                ) : null}
                <span class="size-a small" aria-hidden="true">
                  A
                </span>
                <input
                  type="range"
                  min={MIN_SIZE}
                  max={MAX_SIZE}
                  step={1}
                  value={info?.fontSize ?? DEFAULT_SIZE}
                  aria-label="Text size"
                  aria-valuetext={`${info?.fontSize ?? DEFAULT_SIZE} pixels`}
                  onInput={(e) => info && setText(info.font, Number(e.currentTarget.value))}
                />
                <span class="size-a large" aria-hidden="true">
                  A
                </span>
                <span class="size-value">{info?.fontSize ?? DEFAULT_SIZE} px</span>
              </div>
            </div>
            <div class="set-row preview-row">
              <div class="text-preview" aria-label="Preview">
                <div class="md">
                  <p>
                    The best way to have a good idea is to have lots of ideas. Write them down{" "}
                    <strong>before</strong> they get away.
                  </p>
                </div>
                <span class="text-preview-meta">Ideas · 9:41</span>
              </div>
            </div>
          </div>
          <p class="set-foot">Font and text size are used for posts and the composer.</p>
        </div>
      ) : tab === "profile" ? (
        <ProfilePane />
      ) : tab === "library" ? (
        <div class="set-body" role="tabpanel" aria-label="Library">
          <div class="group">
            <div class="set-row">
              <span class="folder" aria-hidden="true">
                <svg width="30" height="26" viewBox="0 0 30 26">
                  <path d="M2 5a3 3 0 0 1 3-3h6.2a3 3 0 0 1 2.3 1.1L15 5h10a3 3 0 0 1 3 3v13a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3z" fill="#7fb0e8" />
                  <path d="M2 9a2 2 0 0 1 2-2h22a2 2 0 0 1 2 2v12a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3z" fill="#5d97dc" />
                </svg>
              </span>
              <span class="set-text">
                <span class="library-path" title={info?.library}>
                  {info?.library ?? " "}
                  {info?.isDefault ? <span class="badge">Default</span> : null}
                </span>
                <span class="set-desc">
                  {info
                    ? `${count(info.posts, "post")} · ${count(info.attachments, "attachment")} · ${sizeLabel(info.size)}`
                    : " "}
                </span>
              </span>
              <button class="push" disabled={busy} onClick={() => Settings.revealLibrary()}>
                Show in Finder
              </button>
            </div>
            <div class="set-row">
              <span class="set-text">
                <span class="set-label">Location</span>
                <span class="set-desc">Changing it moves your posts, tags and attachments there.</span>
              </span>
              {info && !info.isDefault ? (
                <button class="push" disabled={busy} onClick={() => relocate(Settings.useDefaultLibrary)}>
                  Use Default
                </button>
              ) : null}
              <button class="push" disabled={busy} onClick={() => relocate(Settings.chooseLibrary)}>
                {busy ? "Moving…" : "Change…"}
              </button>
            </div>
          </div>
          {error ? <p class="settings-error">{error}</p> : null}
          <CloudSettings key={info?.library} busy={busy} />
        </div>
      ) : tab === "agents" ? (
        <AgentsPane />
      ) : (
        <div class="set-body" role="tabpanel" aria-label="CLI">
          <div class="group">
            <div class="set-row">
              <span class="cli-icon" aria-hidden="true">
                <svg width="28" height="24" viewBox="0 0 28 24">
                  <rect x="1.5" y="2" width="25" height="20" rx="4.5" fill="light-dark(#2c2c30, #3a3a40)" />
                  <path
                    d="M7 8.5l4 3.5-4 3.5M13.5 15.5h5.5"
                    fill="none"
                    stroke="#ffffff"
                    stroke-width="1.8"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </span>
              <span class="set-text">
                <span class="library-path">
                  <code class="code-inline">tori</code>
                  {cliBadge ? <span class={cliBadge.cls}>{cliBadge.label}</span> : null}
                </span>
                <span class="set-desc" title={cli?.path}>
                  {cliDesc}
                </span>
              </span>
              {cliState === "not_installed" ? (
                <button class="push" disabled={cliBusy} onClick={() => runCLIAction(Settings.installCLI)}>
                  {cliBusy ? "Installing…" : "Install"}
                </button>
              ) : null}
              {cliState === "outdated" ? (
                <>
                  <button class="push" disabled={cliBusy} onClick={() => runCLIAction(Settings.uninstallCLI)}>
                    Uninstall
                  </button>
                  <button class="push" disabled={cliBusy} onClick={() => runCLIAction(Settings.installCLI)}>
                    {cliBusy ? "Updating…" : "Update"}
                  </button>
                </>
              ) : null}
              {cliState === "installed" ? (
                <button class="push" disabled={cliBusy} onClick={() => runCLIAction(Settings.uninstallCLI)}>
                  {cliBusy ? "Removing…" : "Uninstall"}
                </button>
              ) : null}
            </div>
            <div class="set-row">
              <span class="set-text">
                <span class="set-label">AI agents</span>
                <span class="set-desc">
                  Outputs JSON by default. Point an agent at <code class="code-inline">tori schema</code> for the full command list.
                </span>
              </span>
              <button class="push" onClick={copyCommand}>
                {copied ? "Copied" : "Copy Command"}
              </button>
            </div>
          </div>
          {error ? <p class="settings-error">{error}</p> : null}
          <p class="set-foot">
            Installing into <code class="code-inline">/usr/local/bin</code> may ask for your administrator password. Changes made with the CLI appear in open Tori windows right away.
          </p>
        </div>
      )}
      {tab === "appearance" && error ? <p class="settings-error pad">{error}</p> : null}
    </main>
  );
}

function ProfilePane() {
  const [saved, setSaved] = useState<Profile | null>(null);
  const [draft, setDraft] = useState<Profile>({ username: "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    Settings.profile().then((p) => {
      setSaved(p);
      setDraft(p);
    }, (e) => setError(message(e)));
  }, []);
  const changed = saved && (draft.username !== saved.username || (draft.avatar ?? "") !== (saved.avatar ?? ""));
  const save = async () => {
    if (!changed || busy) return;
    setBusy(true);
    setError("");
    try {
      const profile = await Settings.setProfile(draft);
      setSaved(profile);
      setDraft(profile);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div class="set-body" role="tabpanel" aria-label="Profile">
      <form class="group" onSubmit={(e) => { e.preventDefault(); save(); }}>
        <AvatarPicker
          name={draft.username}
          avatar={draft.avatar}
          disabled={!saved || busy}
          onBusy={setBusy}
          onChange={(avatar) => setDraft((p) => ({ ...p, avatar }))}
        />
        <div class="set-row">
          <label class="set-label" for="username">Username</label>
          <input
            id="username"
            class="field"
            value={draft.username}
            placeholder="You"
            maxLength={40}
            disabled={!saved || busy}
            spellcheck={false}
            onInput={(e) => setDraft({ ...draft, username: e.currentTarget.value })}
          />
        </div>
        <div class="set-row end">
          <button class="push" type="button" disabled={!changed || busy} onClick={() => { setDraft(saved!); setError(""); }}>Cancel</button>
          <button class="push primary" type="submit" disabled={!changed || busy}>Save</button>
        </div>
      </form>
      {error ? <p class="settings-error" role="alert">{error}</p> : null}
      <p class="set-foot">Your name and avatar appear on your posts, comments and replies across all libraries on this Mac.</p>
    </div>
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

function CloudSettings({ busy }: { busy: boolean }) {
  const [status, setStatus] = useState<CloudStatus>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (pending) return;
    let disposed = false;
    let timer: number | undefined;
    const refresh = async () => {
      try {
        const current = await CloudSync.status();
        if (disposed) return;
        setStatus(current);
        if (current.running || current.enabled) {
          timer = window.setTimeout(refresh, current.running ? 750 : 5000);
        }
      } catch (e) {
        if (!disposed) setError(message(e));
      }
    };
    refresh();
    return () => {
      disposed = true;
      clearTimeout(timer);
    };
  }, [pending]);

  const act = async (action: () => Promise<void>) => {
    setPending(true);
    setError("");
    try {
      await action();
      setStatus(await CloudSync.status());
    } catch (e) {
      setError(message(e));
    } finally {
      setPending(false);
    }
  };

  const description = !status ? "Checking availability…"
    : !status.available ? "This build doesn’t include iCloud access."
    : status.running ? "Syncing…"
    : !status.enabled ? "Off"
    : status.error ? "Sync paused"
    : status.lastSync ? `Last synced ${new Date(status.lastSync).toLocaleString()}`
    : "On";
  return (
    <>
      <div class="group">
        <div class="set-row">
          <span class="set-text">
            <span class="set-label">iCloud Sync</span>
            <span class="set-desc" aria-live="polite">{description}</span>
          </span>
          {status?.enabled && status.available && (
            <button class="push" disabled={busy || pending || status.running} onClick={() => act(CloudSync.now)}>
              Sync Now
            </button>
          )}
          {(status?.available || status?.enabled) && (
            <button class="push" disabled={busy || pending || (status.running && !status.enabled)}
              onClick={() => act(() => CloudSync.setEnabled(!status.enabled))}>
              {status.enabled ? "Turn Off" : "Turn On"}
            </button>
          )}
        </div>
      </div>
      {(error || status?.error) && <p class="settings-error" role="alert">{error || status?.error}</p>}
      <p class="set-foot">
        {status?.enabled
          ? "Tori syncs while open. Turning sync off keeps existing data on this Mac and in iCloud."
          : status?.available
            ? "Turning this on merges this library with your private Tori library in iCloud, including tags, attachments and Trash."
            : "Your library stays on this Mac."}
      </p>
    </>
  );
}
