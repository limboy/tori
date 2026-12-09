---
name: release
description: Ship a new version of Tori - bump the version, write its CHANGELOG.md section, tag it, and see the signed, notarized GitHub release through to installed apps. Use when the user asks to release, ship, publish or cut a version of Tori.
argument-hint: "[patch | minor | major | <version>]"
disable-model-invocation: true
---

# Release Tori

A release goes to every installed copy of Tori: the Release workflow publishes it as the latest GitHub release, and the updater in each app finds it within a day, showing the version's `CHANGELOG.md` section as its release notes. A pushed tag can't be taken back. Get the user's OK on the version and the notes before tagging.

How the pieces fit:

- `package.json` `version` is the app's version (`mygo.config.ts` reads it).
- `CHANGELOG.md` has a `## <version>` section per release. It becomes the update window's notes, so write it for people who use Tori, not for developers.
- Pushing a `v<version>` tag runs `.github/workflows/release.yml`. It checks that the tag matches `package.json` and that the changelog has the section, then builds for Apple silicon (`darwin/arm64` only), signs with the Developer ID certificate, notarizes with the App Store Connect API key, uploads the DMG, update archive and `update-darwin-arm64.json`, and publishes the release as latest.

## 1. Check the starting point

```bash
git status --short && git fetch origin --tags && git status -sb | head -1
git describe --tags --abbrev=0
gh run list --branch main --workflow CI --limit 1
```

Stop and tell the user if:

- the tree has uncommitted changes (ask whether they belong in the release),
- the branch isn't `main` or isn't level with `origin/main`,
- the latest CI run on `main` failed or is for an older commit than `HEAD`.

If nothing has been committed since the last tag, there's nothing to release. Say so.

## 2. Pick the version

Take it from the argument: `patch`, `minor` or `major` bumps the last tag's version, and an explicit `x.y.z` is used as given. With no argument, suggest one from the commits since the last tag (fixes only → patch, new features → minor) and ask.

The version must be plain `x.y.z` and greater than the last tag. Don't use prerelease versions such as `1.2.0-beta.1`: the workflow publishes every tag as the latest release, and Tori doesn't offer a beta channel.

## 3. Write the changelog section

Read what changed:

```bash
git log --no-merges --format='%h %s%n%b' "$(git describe --tags --abbrev=0)"..HEAD
```

Add a section under the intro paragraph of `CHANGELOG.md`, above the previous version's:

```markdown
## 0.2.0

- Short line per change someone using Tori would notice, in plain words.
```

- Describe what changed for the user, not how: "Threads show quotes beside replies", not "Refactor thread view".
- Leave out internal work (CI, refactors, tests, dependency bumps) unless it changes something people see.
- Group fixes in one "Fixes" line or a short list at the end when there are several.
- Match the tone of the earlier sections.

## 4. Bump, check and confirm

Set `"version"` in `package.json`. Then run the same checks CI runs:

```bash
bun run typecheck
CGO_ENABLED=0 go test ./...
```

Show the user the version and the changelog section, and ask before going on. Their yes is what allows the push in step 5.

## 5. Commit, tag and push

```bash
git add package.json CHANGELOG.md
git commit -m "Release <version>"
git push origin main
git tag v<version>
git push origin v<version>
```

End the commit message with the attribution lines the session asks for.

## 6. Watch the workflow

Find the run the tag started and wait for it in the background, not by polling:

```bash
gh run list --workflow Release --limit 1
gh run watch <run-id> --exit-status --interval 30
```

It takes about 4 minutes; macOS arm64 runners sometimes queue longer.

If it fails, read the failing step with `gh run view <run-id> --log-failed` and fix the cause:

| Failure | Cause and fix |
| --- | --- |
| "Check the tag matches package.json" | Tag and version differ. Delete the tag (`git push origin :refs/tags/v<version>` and `git tag -d v<version>`), fix, tag again. Nothing was published yet. |
| "Check CHANGELOG.md has the version" | Missing or misspelled `## <version>` heading. Same as above. |
| Import of the certificate, or codesign | The Developer ID certificate expires on 1 Feb 2027. A new one has to be exported as a `.p12` and set as `MACOS_CERTIFICATE` (base64). Tell the user. |
| Notarization | Usually Apple's service or the API key (`APPLE_API_KEY`, `APPLE_API_KEY_ID`, `APPLE_API_ISSUER`). Read the notarytool log in the output. |
| Transient (network, runner) | Re-run the failed jobs: `gh run rerun <run-id> --failed`. The draft release keeps its files and the build replaces them. |

Once the `publish` job has run, the release is live and apps are updating to it. Never move or force-push a tag after that: fix forward with a new patch version.

## 7. Verify

```bash
gh release view v<version> --json isDraft,assets --jq '.isDraft, [.assets[].name]'
curl -sL https://github.com/limboy/tori/releases/latest/download/update-darwin-arm64.json | jq '{version, url}'
```

Expect `isDraft` false, the DMG, `tori-<version>-darwin-arm64.tar.gz`, `update-darwin-arm64.json` and delta files from earlier versions, and the manifest naming the new version.

Then check the DMG passes Gatekeeper, in a new empty folder in the scratchpad:

```bash
gh release download v<version> -R limboy/tori -p '*.dmg'
spctl -a -vv -t install tori-<version>-arm64.dmg   # expect: accepted, source=Notarized Developer ID
```

Report the release link and what was verified.

## Keys

`MYGO_UPDATER_PRIVATE_KEY` signs updates. Installed apps accept only updates signed with it, and its local copy is in `~/Library/Application Support/mygo/update-keys/tori/`. Never print it, regenerate it or replace the secret: a new key would cut off every installed copy.
