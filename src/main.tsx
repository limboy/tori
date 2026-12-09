import { render } from "preact";
import { App } from "./app";
import { SettingsPage } from "./settings";
import { followLook } from "./look";

// One page serves both windows: the Settings window opens /#settings.
const settings = location.hash === "#settings";
document.documentElement.classList.toggle("settings-page", settings);
followLook();
render(settings ? <SettingsPage /> : <App />, document.getElementById("app")!);
