import { useRef, useState } from "preact/hooks";

const COLORS = ["#6b5bd0", "#2f7f8f", "#b5532f", "#93601b", "#3a7d5c", "#5f7fa8", "#a8457a", "#4b6b2f"];

function agentColor(name: string) {
  let h = 0;
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return name === "pi" ? "#1b1b1d" : COLORS[h % COLORS.length]!;
}

type Identity = { name: string; avatar?: string; agent?: boolean };

export function Avatar({ name, avatar, agent, size = 36 }: Identity & { size?: number }) {
  const style = { width: `${size}px`, height: `${size}px`, fontSize: `${Math.round(size * 0.49)}px` };
  if (avatar?.startsWith("data:image/png;base64,")) return <img class="avatar" style={style} src={avatar} alt="" />;
  return (
    <span class="avatar" aria-hidden="true" style={{ ...style, background: agent ? agentColor(name) : "#426c91" }}>
      {agent && name === "pi" ? "π" : Array.from(name.trim())[0]?.toUpperCase() || (agent ? "@" : "Y")}
    </span>
  );
}

// Keep just a small, centre-cropped image in settings, independent of the original file.
async function thumbnail(file: File) {
  const image = new Image();
  image.src = URL.createObjectURL(file);
  try {
    await image.decode();
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 128;
    const ctx = canvas.getContext("2d")!;
    const w = image.naturalWidth, h = image.naturalHeight, side = Math.min(w, h);
    ctx.imageSmoothingQuality = "high";
    ctx.drawImage(image, (w - side) / 2, (h - side) / 2, side, side, 0, 0, 128, 128);
    return canvas.toDataURL("image/png");
  } finally {
    URL.revokeObjectURL(image.src);
  }
}

export function AvatarPicker(props: Identity & { disabled: boolean; onChange: (value: string) => void; onBusy: (busy: boolean) => void }) {
  const input = useRef<HTMLInputElement>(null);
  const [error, setError] = useState(false);
  const choose = async (file: File) => {
    props.onBusy(true);
    setError(false);
    try {
      const data = await thumbnail(file);
      if (input.current) props.onChange(data);
    } catch {
      setError(true);
    } finally {
      props.onBusy(false);
    }
  };
  return (
    <div class="set-row">
      <Avatar {...props} size={props.agent ? 42 : 60} />
      <span class="set-text">
        <span class="set-label">Avatar</span>
        {error ? <span role="alert" class="settings-error">Couldn’t read this image.</span> : null}
      </span>
      <input
        hidden
        ref={input}
        type="file"
        accept="image/*"
        aria-label="Avatar image"
        onChange={(e) => {
          const file = e.currentTarget.files?.[0];
          e.currentTarget.value = "";
          if (file) choose(file);
        }}
      />
      {props.avatar ? (
        <button class="push" type="button" disabled={props.disabled} onClick={() => { setError(false); props.onChange(""); }}>
          Remove
        </button>
      ) : null}
      <button class="push" type="button" disabled={props.disabled} onClick={() => input.current?.click()}>
        {props.avatar ? "Change Image…" : "Choose Image…"}
      </button>
    </div>
  );
}
