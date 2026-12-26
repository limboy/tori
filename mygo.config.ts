import { defineConfig } from "mygo-cli";
import pkg from "./package.json" with { type: "json" };

export default defineConfig(({ command }) => ({
  name: "Tori",
  identifier: "me.limboy.tori",
  // The version lives in package.json, so the release workflow can check
  // that a pushed tag matches it.
  version: pkg.version,
  // `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
  // buildCommand and embeds frontendDist into the app.
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  // Post links, tori://post/<id>, open the post in Tori. Pages also load
  // attachments from tori://localhost/, which only Tori's own pages see.
  urlSchemes: ["tori"],
  out: "build",
  // The build compiles it into Assets.car.
  resourcesExclude: ["AppIcon.icon"],
  macos: {
    // The iPhone app shares this Icon Composer document. resources/icon.png
    // is its flat rendering, for `mygo dev` and Macs without Xcode.
    icon: "resources/AppIcon.icon",
    // MyGo uses a separate .dev App ID. Never sign a release with its profile.
    ...(command === "dev" && process.env.TORI_CLOUDKIT_DEV_PROFILE && {
      provisioningProfile: process.env.TORI_CLOUDKIT_DEV_PROFILE,
      entitlements: process.env.TORI_CLOUDKIT_DEV_ENTITLEMENTS || "signing/cloudkit-dev.entitlements",
    }),
    ...(command === "build" && process.env.TORI_CLOUDKIT_PROFILE && {
      provisioningProfile: process.env.TORI_CLOUDKIT_PROFILE,
      entitlements: process.env.TORI_CLOUDKIT_ENTITLEMENTS || "resources/cloudkit.entitlements",
    }),
    signingIdentity: "Developer ID Application: LI ZHONG (5P9ZHW7578)",
    // CI stores the notary credentials in a keychain of its own and names
    // it in NOTARY_KEYCHAIN. Local builds are signed but not notarized.
    notarize: process.env.NOTARY_KEYCHAIN
      ? { keychainProfile: "notary", keychain: process.env.NOTARY_KEYCHAIN }
      : undefined,
  },
  // Installed apps check the latest GitHub release for a newer version and
  // show its section of CHANGELOG.md. `mygo build` signs the update with the
  // secret key in MYGO_UPDATER_PRIVATE_KEY.
  updates: {
    publicKey: "ArHF+Sa3ZVWl9vJ3OD0WvcRkUfHY2RbRkbe0xuyT6AM=",
    github: "limboy/tori",
  },
}));
