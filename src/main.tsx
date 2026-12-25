import { render } from "preact";
import { App } from "./app";
import { SettingsPage } from "./settings";
import { followLook } from "./look";

// One page serves both windows: the Settings window opens /#settings.
const settings = location.hash === "#settings";
document.documentElement.classList.toggle("settings-page", settings);
// The main window opens /#material where it has a material to show through
// the sidebar (main.go); elsewhere the sidebar paints its own background.
document.documentElement.classList.toggle("material", location.hash === "#material");
followLook();

// The web view's own right-click menu (Reload, Inspect Element…) isn't
// for an app. It stays where it's useful: in text fields, for spelling,
// cut and paste, and over selected text, for Copy and Look Up.
document.addEventListener("contextmenu", (e) => {
  const target = e.target as Element | null;
  if (target?.closest?.("input, textarea, [contenteditable]:not([contenteditable='false'])")) return;
  if (!getSelection()?.isCollapsed) return;
  e.preventDefault();
});

render(settings ? <SettingsPage /> : <App />, document.getElementById("app")!);
