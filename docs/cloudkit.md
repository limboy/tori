# Optional iCloud sync

Tori defaults to local SQLite. A signed Mac build with the CloudKit entitlement
offers **Settings → Library → iCloud Sync → Turn On**. Each device keeps its
own library. Use a local directory, separate from any folder mirrored by a file
sync service.

Turning sync on merges the selected library into the signed-in user's **one
private Tori library** in this container and environment. This includes posts,
articles, replies (including agent replies), tags, favorites, pinned posts, tasks,
attachments and Trash. Unpublished attachments, settings, profiles, agents and
credentials stay local. Incoming posts never start an agent. A second local library that you
explicitly enable will also merge into that same cloud library.

While enabled, the Mac app syncs at startup, a couple of seconds after each
change (including CLI writes and agent replies, once the app sees them), once a
minute while open, and on **Sync Now**. CLI writes wait for the app. Failed changes stay queued. The
last successful sync time is for the current app session. **Turn Off** stops
future sync and leaves data in both places. A request already sent can still
finish. Export a backup before the initial merge. Deletions propagate too.

## Testing with `bun run dev`

MyGo adds `.dev` to the bundle ID and signs Tori Dev separately. The message
“This build doesn’t include iCloud access” appears when the app cannot
initialize the CloudKit bridge. Check signing first. A local copy of the
entitlements plist in the bundle’s resources doesn’t grant permissions.

1. In [Apple Developer](https://developer.apple.com/account/resources/identifiers/list),
   use the explicit **macOS** App ID `me.limboy.tori.dev`. Enable CloudKit and
   associate `iCloud.me.limboy.tori` with it. Both App IDs can use this same
   container. The development build uses the **Development** environment.
2. Create a [Mac App Development profile](https://developer.apple.com/help/account/provisioning-profiles/create-a-development-provisioning-profile/)
   for this ID, the Apple Development certificate and your registered Mac.
   Check it against [the development entitlements](../signing/cloudkit-dev.entitlements).
   Save a copy as `.mygo/ToriDev.provisionprofile` (ignored by Git).
3. Add the following to the project’s local `.env.local` file. For the signing
   identity use the SHA-1 fingerprint of the matching Apple Development
   certificate from `security find-identity -v -p codesigning`.

```dotenv
TORI_CLOUDKIT_DEV_PROFILE=.mygo/ToriDev.provisionprofile
TORI_DEV_SIGN=YOUR_DEVELOPMENT_CERTIFICATE_FINGERPRINT
```

Run `bun run dev`. MyGo needs the explicit signing identity when embedding a
profile. For a fork, set `TORI_CLOUDKIT_DEV_ENTITLEMENTS` to a plist matching
your team and container. Leave the development variables unset for local-only
development. Release builds use separate signing settings.

Open **Settings → Library** and use **Turn On** with disposable test data.
Development has a separate schema and records. Use the same development
environment on a test iPhone.

## Signing the release Mac app

1. In Apple Developer, enable CloudKit on the explicit Mac App ID
   `me.limboy.tori` and associate `iCloud.me.limboy.tori`. Register the
   container if needed. Create a **Developer ID** provisioning profile for
   that App ID and signing certificate. Keep the profile outside the repo.
2. In [CloudKit Console](https://icloud.developer.apple.com/), create the
   record type and fields from [Tori.ckdb](../resources/Tori.ckdb) in
   Development. For an existing container, merge the definition into its
   existing schema. No query indexes or public data are required. Review and
   deploy the schema to Production before using the release entitlements.
3. Check [cloudkit.entitlements](../resources/cloudkit.entitlements) against
   the profile's app identifier, team, container, service and environment.
   Build with the matching Developer ID identity in `mygo.config.ts`.

```sh
TORI_CLOUDKIT_PROFILE=/absolute/path/Tori.provisionprofile bun run build
```

For GitHub releases, set the optional **TORI_CLOUDKIT_PROFILE** repository
secret to the base64-encoded profile. Without it, the release remains local
only. An ad hoc Mac signature cannot authorize CloudKit. The app checks its
signed entitlements before creating a CloudKit client.

For a fork, use your own team, signing identity, bundle identifier and
container. Set `TORI_CLOUDKIT_ENTITLEMENTS` to a matching plist. For testing,
use a separate library and an environment authorized by the profile.
Development and Production have independent data. The library remembers its
first account, container and environment and refuses to sync if they change.
Switch back or open a fresh library to use another account.

See Apple's guides to [iCloud configuration](https://sosumi.ai/documentation/xcode/configuring-icloud-services)
and [schema deployment](https://sosumi.ai/documentation/cloudkit/deploying-an-icloud-container-s-schema).

## The iPhone app

[ios/](../ios) is a native SwiftUI app for iPhone (iOS 26 or later) and
iPad (iPadOS 26 or later).
It keeps its own library on the device and syncs it with the Mac through the
same private zone:

- **ToriKit** ([ios/ToriKit](../ios/ToriKit)) is its store and sync engine: a
  SQLite library in the Mac's layout, and Swift ports of
  [cloud_records.go](../cloud_records.go), [cloud_engine.go](../cloud_engine.go)
  and the IDs and clocks of [sync_util.go](../sync_util.go). It sends records
  through the same **ToriCloud** transport as the Mac, so both sides write the
  same payloads and resolve conflicts the same way.
- The app has Activities, Posts, Articles, Favorites, Tasks, Untagged, Tags and
  Trash; threads and replies; articles with placed media; photos, videos and
  files; tasks you tick; search; a filter by day, week or month on the Mac’s
  activity heatmap; context menus; drafts of posts and replies not sent yet.
  Agents, the CLI and choosing a library location stay on the Mac.
- **ToriShare** ([ios/ToriShare](../ios/ToriShare)) puts Tori in other apps’
  share sheets, for text, links, photos, videos and files. The extension
  can’t open the library, so it leaves each post in an inbox in the app group
  `group.me.limboy.tori`; the app adds it, dated when it was shared, when it
  next opens or a sync wakes it.
- With sync on, it syncs when another device changes the zone (a silent
  CloudKit notification from a zone subscription, also while it is in the
  background), when it opens or comes back, once a minute while open, a
  moment after each change, and on pull to refresh.
- Posts look as they do on the Mac: your name and avatar from the Mac’s
  profile, agents’ avatars, and comments grouped under the comment they
  answer. The Mac uploads its profile (name, avatar and each agent’s avatar)
  after a sync whenever it changed, as one record named `profile` in a zone
  of its own, `ToriProfile`. It is a `ToriPost` record too, so the schema
  needs nothing new; its payload is
  `{"version":1,"username":…,"avatar":0,"agents":[{"name":…,"avatar":1}]}`,
  where an avatar is an index into the record’s `files`, or -1 for none.
  Clients that sync only posts never read that zone. Without the record, the
  phone shows “You” and lettered avatars in the Mac’s colors.

To run it, open `ios/Tori.xcodeproj` in Xcode (regenerate it with `xcodegen`
in `ios/` after changing `project.yml`). Under **Signing & Capabilities**,
choose your team. With automatic signing Xcode registers the App ID
`me.limboy.tori.ios` with iCloud and the `iCloud.me.limboy.tori` container,
and `me.limboy.tori.ios.share` for the share extension, both in the app group
`group.me.limboy.tori`.
Until it has, the app runs without sync: Settings says the build isn’t signed
for iCloud rather than crashing in CloudKit. A newly registered App ID can
get “Invalid bundle ID for container” from CloudKit for a quarter of an hour
or so; it clears on its own.

The build configuration picks the environment: `TORI_CLOUD_ENVIRONMENT` in
`project.yml` signs **Debug** builds for **Development**, as `bun run dev`
does on the Mac, and **Release** builds, including archives for TestFlight and
the App Store, for **Production**, as the release Mac app does. To run against
your real library from Xcode, edit the scheme and set Run’s build
configuration to Release. The app reads the environment from its own
signature and the library remembers it, so it refuses to sync a library made
under the other one; delete the app to start over. Deploy the schema to
Production before shipping, as for the Mac.

```sh
cd ios/ToriKit && swift test   # store, clocks, tasks and two-device sync
```

## Sync protocol for other clients

Add the local Swift package [modules/cloudsync/swift](../modules/cloudsync/swift)
and import its **ToriCloud** product. The **Cloudsync** product is the MyGo
bridge. [ToriKit](../ios/ToriKit) is a complete client to start from. Provision the iOS target for the same container and select the same
environment as the Mac. Use the same iCloud account on the two devices.
The Swift transport handles the CloudKit requests. Each client implements its
own local store, scheduling, revision tracking and conflict policy.

- Use the **private** database, custom zone `Tori` owned by the current user.
  Use `ToriPost` with record name equal to the post ID. One conditional save
  commits a post and all its ordered attachments together.
- `payload` is UTF-8 JSON in a Bytes field. `files` is a List of Asset, one
  per attachment in matching order. Omit the field with no attachments.
  Pasted text uses a UTF-8 asset too. There are no device paths in the payload.
- The v1 fields are defined by [cloudPost and cloudFile](../cloud_records.go).
  Times are Unix milliseconds. Generate independent IDs as `p_` or `a_` and
  a lowercase ULID. A post with a title is an article. Tasks are Markdown in
  the body. Article media uses `tori://file/<attachment-id>`. Optional fields
  are omitted when empty.

```json
{
  "version": 1,
  "id": "p_01m9wf9crsyp3t61tr0qtqnr0d",
  "hlc": "001797325632281-0000-aabbccddeeff0011",
  "createdAt": 1797325632281,
  "updatedAt": 1797325632281,
  "favorite": false,
  "body": "Field notes",
  "attachments": [{
    "id": "a_01m9wf9crsyp3t61tr0qtqnr0c",
    "kind": "text",
    "name": "Pasted text",
    "mime": "text/plain",
    "size": 3,
    "sha256": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    "createdAt": 1797325632281
  }]
}
```

The example asset is the three bytes `abc`. Other attachment kinds are
`image` and `file`. Optional `width` and `height` are pixels. Post fields
`title`, `author` and `replyTo` are strings. Optional `pinned` marks a post or
article shown first in the timeline and is omitted when false; older records
without it read as false. Optional `tags` lists active tag IDs (`t_…`) on the
post; an empty array `[]` means the post is explicitly untagged, while omitting
the key (older clients or purged records) leaves local tags untouched. The
special reply target `deleted` means the parent was purged. Set `deletedAt` for
Trash and clear it to restore. For permanent removal retain `deletedAt`, add
`purgedAt`, clear title, body, favorite, pinned, tags and assets, and update
affected replies. Never hard-delete CloudKit records. A purge is terminal for
that ID.

Tags sync in a separate private custom zone, `ToriTags`, reusing the `ToriPost`
record type with record name equal to the tag ID (`t_…`) and no `files` assets.
Its payload is
`{"version":1,"id":"t_…","hlc":"…","name":"Reading/Books","icon":"📚","color":"#3f9b5c","position":"a","createdAt":…,"updatedAt":…}`
plus optional `deletedAt` when tombstoned. Deletions are terminal for a tag ID;
concurrent duplicate active names resolve deterministically (starter tags win,
then the lexicographically smaller ID) while remapping post assignments.

### Sync loop

1. Serialize runs. Check `ToriCloud.account()` against the library binding.
   Use a distinct random 16-hex-digit device ID per local store. For every
   mutation advance the hybrid logical clock, including changes to attachments.
   The format is 15 decimal milliseconds, a hyphen, four lowercase hex counter
   digits, a hyphen and the device ID. See [sync_util.go](../sync_util.go).
2. Call `fetch` with an empty token initially, then the saved token. Supply a
   fresh temporary directory for assets. Validate the payload version, IDs,
   sizes and SHA-256 before committing each record and its opaque system
   fields. Observe remote clocks. Save the returned token only after the
   entire page is durable, then repeat while `more` is true. A nil page means
   restart from an empty token. Replays must be idempotent.
3. Compare local and remote with the last synced version. Merge favorite,
   pinned and trash changes separately. When both edited the content differently,
   keep the server version under the original ID and publish a separate local
   copy with new IDs and rewritten article media references.
4. Call `save` for dirty posts. Pass empty system data for a new record and
   the last server system fields for an update. Keep the staged files until
   the request finishes. Persist the returned system fields. Clear dirty
   state only if the local revision still matches the sent revision. A stale
   write fails and is retried after another pull.

### Verification

Use two disposable libraries with separate device IDs and the same test
account. Create a post with a file and a reply, sync in both directions,
edit the same post offline on each device, then test Trash, restore and purge.
Sign out and check that sync pauses. Check a build without a profile separately.
`go test -run TestCloud ./...` covers the local protocol using an in-memory
transport with real temporary attachment files. Live testing needs a
provisioned build and the deployed schema.
