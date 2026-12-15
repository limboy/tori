import { useEffect, useState } from "preact/hooks";
import { isCallError } from "mygo-runtime";
import { Agents, events, type Agent, type AgentConfig, type AgentRun, type PiModel, type PiModels, type PiStatus } from "./mygo";

const message = (e: unknown) => (isCallError(e) || e instanceof Error ? e.message : String(e));

const AGENT_COLORS = ["#6b5bd0", "#2f7f8f", "#b5532f", "#3a7d5c", "#93601b", "#5f7fa8", "#a8457a", "#4b6b2f"];

/** Each agent keeps one colour, picked by its name. */
export function agentColor(name: string) {
  let h = 0;
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return name === "pi" ? "#1b1b1d" : AGENT_COLORS[h % AGENT_COLORS.length]!;
}

export function AgentAvatar(props: { name: string; size?: number }) {
  const n = props.size ?? 20;
  return (
    <span
      class="agent-avatar"
      aria-hidden="true"
      style={{ width: `${n}px`, height: `${n}px`, borderRadius: `${Math.round(n * 0.3)}px`, fontSize: `${Math.round(n * 0.55)}px`, background: agentColor(props.name) }}
    >
      {props.name === "pi" ? "π" : props.name.slice(0, 1).toUpperCase()}
    </span>
  );
}

/** The agents posts can mention, kept up to date. */
export function useAgents() {
  const [list, setList] = useState<Agent[]>([]);
  useEffect(() => {
    Agents.list().then((l) => setList(l ?? []), () => {});
    return events.toriAgents.on(setList);
  }, []);
  return list;
}

/** The agents writing replies, and those that couldn't, kept up to date. */
export function useAgentRuns() {
  const [runs, setRuns] = useState<AgentRun[]>([]);
  useEffect(() => {
    Agents.runs().then((r) => setRuns(r ?? []), () => {});
    return events.toriAgentRuns.on(setRuns);
  }, []);
  return runs;
}

const THINKING = ["", "off", "minimal", "low", "medium", "high", "xhigh", "max"];
const EMPTY: AgentConfig = { name: "", description: "", model: "", thinking: "", tools: "", prompt: "" };

/** A thinking level a model supports, nearest the one asked for, as pi clamps it. */
function clampThinking(level: string, levels: string[]) {
  if (!level || levels.includes(level)) return level;
  const all = THINKING.slice(1);
  const at = all.indexOf(level);
  return all.slice(at + 1).find((l) => levels.includes(l)) ?? all.slice(0, Math.max(at, 0)).reverse().find((l) => levels.includes(l)) ?? levels[0] ?? "";
}

/** How an agent runs, in a few words. */
function summary(a: Agent, models: PiModel[]) {
  const parts = [a.model ? (models.find((m) => m.id === a.model)?.name ?? a.model) : "Default model"];
  if (a.thinking) parts.push(`thinking ${a.thinking}`);
  parts.push(!a.tools ? "no tools" : a.tools === "*" ? "all tools" : a.tools.split(",").join(", "));
  return parts.join(" · ");
}

/** Settings › Agents: where pi is, and the agents posts can mention. */
export function AgentsPane() {
  const agents = useAgents();
  const [pi, setPi] = useState<PiStatus | null>(null);
  // What's typed in pi's path field, saved when it's done.
  const [piPath, setPiPath] = useState("");
  const [models, setModels] = useState<PiModels | null>(null);
  const [modelsError, setModelsError] = useState("");
  const [loadingModels, setLoadingModels] = useState(false);
  // The agent being edited, by its saved name: "" for a new one.
  const [editing, setEditing] = useState<{ previous: string; form: AgentConfig; builtIn?: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const loadModels = async (refresh: boolean) => {
    setLoadingModels(true);
    setModelsError("");
    try {
      setModels(await Agents.models(refresh));
    } catch (e) {
      setModels(null);
      setModelsError(message(e));
    } finally {
      setLoadingModels(false);
    }
  };

  useEffect(() => {
    Agents.pi().then(
      (st) => {
        setPi(st);
        setPiPath(st.setting);
      },
      (e) => setError(message(e)),
    );
    loadModels(false);
  }, []);

  // A new path for pi is saved when the field is done with, and the models
  // are those of that pi.
  const savePiPath = async () => {
    if (!pi) return;
    if (piPath.trim() === pi.setting) return;
    setError("");
    try {
      const st = await Agents.setPiPath(piPath);
      setPi(st);
      setPiPath(st.setting);
      loadModels(true);
    } catch (e) {
      setError(message(e));
    }
  };

  const modelList = models?.models ?? [];
  const byModel = new Map(modelList.map((m) => [m.id, m]));
  const providers = [...new Set(modelList.map((m) => m.provider))];
  const defaultModel = models?.default ? byModel.get(models.default) : undefined;
  // The thinking levels of the model the form names, or of pi's default; all of them for a model pi doesn't list.
  const levelsOf = (id: string) => (id ? byModel.get(id) : defaultModel)?.thinking ?? THINKING.slice(1);
  const thinks = (levels: string[]) => !(levels.length === 1 && levels[0] === "off");
  // Another model keeps the thinking level, or the nearest one it supports.
  const pickModel = (id: string) =>
    setEditing((ed) => {
      if (!ed) return ed;
      const levels = levelsOf(id);
      return { ...ed, form: { ...ed.form, model: id, thinking: thinks(levels) ? clampThinking(ed.form.thinking ?? "", levels) : "" } };
    });

  const save = async () => {
    if (!editing) return;
    setBusy(true);
    setError("");
    try {
      await Agents.save(editing.previous, editing.form);
      setEditing(null);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = async (a: Agent) => {
    setError("");
    try {
      await Agents.delete(a.name);
      if (editing?.previous === a.name) setEditing(null);
    } catch (e) {
      setError(message(e));
    }
  };

  const set = (k: keyof AgentConfig) => (e: { currentTarget: { value: string } }) =>
    setEditing((ed) => ed && { ...ed, form: { ...ed.form, [k]: e.currentTarget.value } });

  const form = editing ? (
    <div class="group agent-form">
      <div class="set-row">
        <label class="set-label" for="agent-name">
          Name
        </label>
        <span class="agent-handle">
          @
          <input
            id="agent-name"
            value={editing.form.name}
            disabled={editing.builtIn}
            placeholder="writer"
            autoFocus={!editing.builtIn}
            spellcheck={false}
            onInput={set("name")}
          />
        </span>
      </div>
      <div class="set-row">
        <label class="set-label" for="agent-desc">
          Description
        </label>
        <input id="agent-desc" class="field" value={editing.form.description} placeholder="What it's for" onInput={set("description")} />
      </div>
      <div class="set-row">
        <label class="set-text" for="agent-model">
          <span class="set-label">Model</span>
          <span class={"set-desc" + (modelsError ? " err" : "")}>
            {modelsError ? modelsError : loadingModels ? "Asking pi for its models…" : "The models pi can use with your keys and logins"}
          </span>
        </label>
        <span class="field-row">
          {models ? (
            <select id="agent-model" class="field" value={editing.form.model} onChange={(e) => pickModel(e.currentTarget.value)}>
              <option value="">{defaultModel ? `pi's default (${defaultModel.name})` : "pi's default"}</option>
              {editing.form.model && !byModel.has(editing.form.model) ? <option value={editing.form.model}>{editing.form.model} (not available)</option> : null}
              {providers.map((p) => (
                <optgroup key={p} label={p}>
                  {modelList
                    .filter((m) => m.provider === p)
                    .map((m) => (
                      <option key={m.id} value={m.id}>
                        {m.name}
                      </option>
                    ))}
                </optgroup>
              ))}
            </select>
          ) : (
            // Without pi's list, a model is typed as pi --model takes it.
            <input id="agent-model" class="field" value={editing.form.model} placeholder={loadingModels ? "Loading…" : "provider/model"} spellcheck={false} onInput={set("model")} />
          )}
          <button class="icon-push" title="Ask pi for its models again" aria-label="Reload models" disabled={loadingModels} onClick={() => loadModels(true)}>
            <svg width="13" height="13" viewBox="0 0 16 16" aria-hidden="true">
              <path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </button>
        </span>
      </div>
      <div class="set-row">
        <label class="set-text" for="agent-thinking">
          <span class="set-label">Thinking</span>
          <span class="set-desc">The levels this model supports</span>
        </label>
        {(() => {
          const levels = levelsOf(editing.form.model ?? "");
          if (!thinks(levels))
            return (
              <select id="agent-thinking" class="field short" disabled>
                <option>Doesn’t think</option>
              </select>
            );
          const fallback = clampThinking(models?.defaultThinking ?? "", levels);
          return (
            <select id="agent-thinking" class="field short" value={editing.form.thinking} onChange={set("thinking")}>
              <option value="">{fallback ? `Default (${fallback})` : "pi's default"}</option>
              {levels.map((t) => (
                <option key={t} value={t}>
                  {t}
                </option>
              ))}
            </select>
          );
        })()}
      </div>
      <div class="set-row">
        <label class="set-text" for="agent-tools">
          <span class="set-label">Tools</span>
          <span class="set-desc">
            Empty for none, <code class="code-inline">*</code> for all of pi's
          </span>
        </label>
        <input id="agent-tools" class="field" value={editing.form.tools} placeholder="read, bash" spellcheck={false} onInput={set("tools")} />
      </div>
      <div class="set-row column">
        <label class="set-text" for="agent-prompt">
          <span class="set-label">Instructions</span>
          <span class="set-desc">Who it is and how it answers. Tori already tells it that it's replying to a post.</span>
        </label>
        <textarea id="agent-prompt" class="field area" rows={5} value={editing.form.prompt} placeholder="You are a patient editor. Point out what's unclear…" onInput={set("prompt")} />
      </div>
      <div class="set-row end">
        <button class="push" onClick={() => setEditing(null)}>
          Cancel
        </button>
        <button class="push primary" disabled={busy || !editing.form.name.trim()} onClick={save}>
          {editing.previous ? "Save" : "Add Agent"}
        </button>
      </div>
    </div>
  ) : null;

  return (
    <div class="set-body" role="tabpanel" aria-label="Agents">
      <div class="group">
        <div class="set-row pi-row">
          <span class="pi-icon" aria-hidden="true">
            π
          </span>
          <span class="set-text">
            <label class="library-path" for="pi-path">
              pi
              {pi ? pi.error && !pi.version ? <span class="badge warn">Not Found</span> : <span class="badge ok">{pi.version || "Found"}</span> : null}
            </label>
            <input
              id="pi-path"
              class="field wide"
              value={piPath}
              placeholder={pi?.found || "~/.local/bin/pi"}
              aria-describedby="pi-path-hint"
              spellcheck={false}
              onInput={(e) => setPiPath(e.currentTarget.value)}
              onBlur={savePiPath}
              onKeyDown={(e) => {
                if (e.key === "Enter") e.currentTarget.blur();
                else if (e.key === "Escape") setPiPath(pi?.setting ?? "");
              }}
            />
            <span id="pi-path-hint" class={"set-desc" + (pi?.error ? " err" : "")}>
              {!pi
                ? " "
                : pi.error
                  ? pi.error
                  : pi.found
                    ? `Leave it empty to use the default path, ${pi.found}.`
                    : "Leave it empty to find pi on your PATH."}
            </span>
          </span>
        </div>
      </div>

      <div class="group">
        {agents.map((a) =>
          editing?.previous === a.name ? null : (
            <div key={a.name} class="set-row">
              <AgentAvatar name={a.name} size={28} />
              <span class="set-text">
                <span class="library-path">
                  @{a.name}
                  {a.builtIn ? <span class="badge">Built-in</span> : null}
                </span>
                <span class="set-desc">{a.description ? `${a.description} · ${summary(a, modelList)}` : summary(a, modelList)}</span>
              </span>
              {a.builtIn && a.custom ? (
                <button class="push" onClick={() => remove(a)}>
                  Reset
                </button>
              ) : null}
              {!a.builtIn ? (
                <button class="push" onClick={() => remove(a)}>
                  Delete
                </button>
              ) : null}
              <button
                class="push"
                onClick={() => {
                  setError("");
                  setEditing({ previous: a.name, builtIn: a.builtIn, form: { ...EMPTY, ...a } });
                }}
              >
                Edit
              </button>
            </div>
          ),
        )}
        {editing?.previous === "" ? null : (
          <div class="set-row">
            <span class="set-text">
              <span class="set-label">Add an agent</span>
              <span class="set-desc">Its own model, tools and instructions, under a name of its own.</span>
            </span>
            <button
              class="push"
              onClick={() => {
                setError("");
                setEditing({ previous: "", form: { ...EMPTY } });
              }}
            >
              Add Agent…
            </button>
          </div>
        )}
      </div>
      {form}
      {error ? <p class="settings-error">{error}</p> : null}
      <p class="set-foot">
        Mention an agent like <code class="code-inline">@pi</code> or reply to its answer to ask it a question. Pi runs on this Mac with your logins and API keys.
        Your post and thread history go to the configured model provider, which may be remote. Even with tools off, this can include linked post excerpts,
        attached text, file paths and recent images. Agents with tools can use them on your Mac and may read other posts through the{" "}
        <code class="code-inline">tori</code> command.
      </p>
    </div>
  );
}
