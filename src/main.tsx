import { render } from "preact";
import { App } from "./app";
import { SettingsPage } from "./settings";

// One page serves both windows: the Settings window opens /#settings.
const settings = location.hash === "#settings";
document.body.classList.toggle("settings-body", settings);
render(settings ? <SettingsPage /> : <App />, document.getElementById("app")!);
