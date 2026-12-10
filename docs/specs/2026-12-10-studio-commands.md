# Studio commands

This is the studio upload surface in haiven-cli, built on `main` at `bc3f223cd55e450e20c7a7b9297035e8be772ec0`. It follows [ADR 0067](https://github.com/haiven-dev/haiven-docs/blob/main/decisions/0067-studio-upload-cli-and-mcp.md) for the CLI and the upload skill. This change does not add `haiven mcp serve`.

The identifiers below are the ones the tests use. A studio's own ids differ.

## What exists at bc3f223

At `bc3f223` the public CLI registers `version`, `help`, `capabilities`, `schema`, `explain`, the `sdk` group and the `api` group in `internal/cli/commands.go`. `CommandInfo` has name, group, usage, summary, network and `reads_project`. Results use `haiven.dev/cli-result/v1` from `internal/result`. There is no `studio` group, no upload description and no `skills/` tree. `scripts/boundary_test.go` already walks the tree and fails a build that names a private repository dependency.

## The change

`internal/cli/studio.go`, `studio_game.go` and `studio_media.go` register the `studio` group and the nine commands below. `internal/studio` holds the embedded description, the HTTP client, request checks, file sniffing and provenance. The CLI may import `internal/studio`. `internal/studio` does not import `internal/cli`.

`CommandInfo` in `internal/cli/commands.go` gains `inputs`, `writes` and `destructive`. `haiven capabilities` publishes them. `inputs` is a JSON Schema object of flags and arguments (`additionalProperties` false). `writes` is true when the command changes remote or local state. `destructive` is true for `studio game update` and `studio media remove`, and false for every other command, including the ones that already existed. Among those, `writes` is true for `sdk fake-server`, `sdk demo open`, `sdk demo build`, `sdk demo register`, `sdk starter create`, `sdk starter integrate` and `sdk starter run`.

`internal/result/codes.go` adds the nine diagnostic codes in the table below. The Go commands have no `--apply` flag. `--preview` plans and sends no write. `--yes` sends. The skill scripts use `--apply` for the same choice.

## Shared rules

The base URL comes from `--base-url`, then `HAIVEN_API_URL`. The value is trimmed of one trailing slash and rebuilt without a raw query or fragment. It must be `https`, or `http` with hostname `localhost` or `127.0.0.1` (any port, any path, case-insensitive host). `https://127.0.0.1` is allowed. `http://[::1]` is `studio-target-insecure`. A URL with userinfo, or a scheme other than `http` or `https`, is `invalid-flag` and `data` stays `{}`.

The key comes only from `HAIVEN_STUDIO_KEY` and must start with `haiven_sk_`. These commands do not read `HAIVEN_TOKEN`. The process never prints the key, never writes it to a file, and replaces it with `[redacted]` in preview text and diagnostic messages.

The client joins `strings.TrimRight(base, "/")` with the route, so a base that already ends in `/v0` calls `/v0/studios/...`. Paths stored in `data.requests` omit `/v0`. The user agent is `haiven-cli/` plus the binary version. API calls time out after 60 seconds (`studio.APITimeout`). An S3 part PUT times out after 10 minutes (`studio.PutTimeout`). The command context cancels an in-flight request. Redirects are not followed.

Every command calls `GET /studios/keys/self` before a later route, except a media file whose type or size is refused first: that check happens before any request, including the key check. A 401 on any studio route is `studio-key-refused` (`api-error`, exit 1). A 403, a missing permission, a key bound to a different game, or a bound key used to create a game, is `studio-forbidden` (`api-error`, exit 1). A later API error stays `api-http-error` with `data.response.status` and `data.response.code`. An unreachable host, a timeout or a cancel is `api-unreachable` (`runner-unavailable`, exit 3). A failed non-GET appends `; answered METHOD PATH -> STATUS` to the message. A failed GET does not, so a 401 from the key check reads `HTTP 401 from GET /studios/keys/self: unauthorized` when the body code is `unauthorized`.

A write that fails or times out is not repeated. The command stops and lists the writes that were answered in `data.requests`. GETs are not listed there. S3 PUTs are not listed there. An S3 part PUT of the same bytes to the same URL is tried up to three times. A 403 on a part is treated as an expired URL and renewed once with `POST .../media/parts`. That POST is not retried. After a renewal the new URL gets three tries. A later 403 counts as a failed attempt. When the tries are used up the file fails with `{path}: part upload failed` and the presigned URL is absent from the result. A single image or thumbnail PUT is not retried. Its HTTP error is `{path}: PUT returned {code}` and the command continues with the next file. A transport error on an image PUT stops the command as `api-unreachable`. A transport error on a part, after the three tries, fails that file as `api-http-error` and continues. `POST /media` itself, and a complete that is a transport error, a 5xx or an unexpected 4xx, stops the command. Complete answers 202, 422 and 409 are per file.

| Code | Outcome | Exit | When |
|---|---|---|---|
| `studio-target-missing` | `usage` | 2 | neither `--base-url` nor `HAIVEN_API_URL` is set |
| `studio-target-insecure` | `usage` | 2 | plain HTTP to a host other than `localhost` or `127.0.0.1` |
| `studio-key-missing` | `usage` | 2 | `HAIVEN_STUDIO_KEY` is unset or lacks the `haiven_sk_` prefix |
| `studio-key-refused` | `api-error` | 1 | the API answered 401 |
| `studio-forbidden` | `api-error` | 1 | 403, or the key lacks the permission or the game |
| `studio-confirmation-required` | `usage` | 2 | a write with neither `--preview` nor `--yes` |
| `studio-game-required` | `usage` | 2 | a studio-wide key and no game id |
| `studio-game-file-invalid` | `invalid-manifest` | 1 | the game file, its schema, an unknown tag, or an overwrite |
| `studio-media-file-invalid` | `usage` | 2 | type, size, or a provenance file that cannot be read or written |

`whoami` needs no permission. `game import-steam` accepts any studio key. `game create` needs `studio.manage_app` and refuses a key that is already bound to a game. The other game and media commands need `app.edit`.

The game id is `--game`, or `game_id` in the file for `game update`. A bound key uses its game when `--game` is absent. A `--game` or file `game_id` that differs from the bound game is `studio-forbidden` before a write. A studio-wide key without a game id is `studio-game-required`. A malformed UUID, an unknown `game set` field, a bad requirements level, or an empty `--name` is `invalid-flag` (usage, exit 2) before a request, and `data` stays `{}`.

```mermaid
flowchart TD
  parse[Parse flags and local files]
  confirm{Write, and neither preview nor yes?}
  target[Resolve base URL and key]
  self[GET /studios/keys/self]
  perm{Permission and game match?}
  writes[Send only the writes the plan listed]
  parse --> confirm
  confirm -->|yes| stopConfirm[studio-confirmation-required]
  confirm -->|no| target
  target --> self
  self -->|401| refused[studio-key-refused]
  self -->|ok| perm
  perm -->|no| forbidden[studio-forbidden]
  perm -->|yes| writes
```

For `media upload`, a file that fails the type or size check leaves this diagram before the target step. `--preview` still runs the GETs and records the writes it would send with `applied` false. If both `--preview` and `--yes` are set, preview wins.

## Contract identity

`internal/studio/upload-v0.openapi.json` is revision `0.1.0`, surface `upload/v0`. It was written by hand from the route table in this document, plus `GET /apps/tags` with no security, because the commands and the skill read the public tag catalog with no key. `studio.Contract()` reports that surface, the revision, and `sha256:` plus the SHA-256 of the embedded file. On this file the digest is `sha256:188ae64d883d27df8936608da6bafbe43d401ef85a9e541a38002b04ad462a97`.

Every studio result that assigns `data` includes `data.contract`. A flag-parse failure and an `invalid-flag` raised before that assignment keep `data` as `{}`. Request bodies are typed Go structs. `Client.Do` checks each one with `studio.ValidateRequest` before it is sent. `TestStudioRequestsMatchUploadDescription` checks the requests the commands record.

`kit_version` is the version the running binary reports. `version.txt` at this base is `0.0.1`. The golden files use `1.2.3` because `internal/cli/cli_test.go` sets `testVersion` to that string.

## Commands

| Command | Permission | Requests | Writes |
|---|---|---|---|
| `haiven studio whoami` | none | `GET /studios/keys/self` | no |
| `haiven studio game create --name` | `studio.manage_app` | `POST /studios/{studio_id}/apps` | yes |
| `haiven studio game import-steam --steam-id --out` | none | `GET /studios/apps/steam/import?steamID=` | a new local TOML file |
| `haiven studio game update --file` | `app.edit` | GET app, tags, links, requirements, and `GET /apps/tags`; then the diff below | yes, destructive |
| `haiven studio game set <field>` | `app.edit` | `GET` app, `PATCH` that field when it differs | yes |
| `haiven studio game requirements set` | `app.edit` | `GET` and `POST .../requirements` | yes |
| `haiven studio media list` | `app.edit` | `GET .../media` | no |
| `haiven studio media upload --kind <file>...` | `app.edit` | `GET .../media`, `POST .../media`, S3 `PUT`, `POST .../media/parts`, `POST .../media/complete` | yes |
| `haiven studio media remove <media-id>...` | `app.edit` | `GET .../media`, `DELETE .../media` | yes, destructive |

`<field>` is `name`, `publishers`, `short-description` or `long-description`. `--value` may be repeated. For publishers each repetition is one name and is not split on commas. For the other fields one `--value` is accepted. `--from-file` is a path or `-` for stdin, and it excludes `--value`. Publishers from a file are one trimmed non-empty line each. Other text drops only a trailing CR or LF. An equal value sends no PATCH and leaves `applied` false.

`game create` posts `{"name":"..."}`. The response is the app object with HTTP 200. A second run creates a second draft and prints the new id. A preview leaves `game_id` empty.

`import-steam` requires a positive integer `--steam-id` and `--out`. It writes with `O_EXCL` and does not create parent directories. `--yes` against an existing path is `studio-game-file-invalid` before any request, outcome `invalid-manifest`, exit 1, fix `Choose a path that does not exist.` A preview does not write and does not fail when the file exists. The file leaves `game_id` empty, sets `[source]` to `kind = "steam_store"` and `ref = "https://store.steampowered.com/app/{id}"`, and lists non-empty Steam image and video URLs as comments after the document. It downloads nothing. There are no tags and no release date. `data.requests` is empty. The preview `next` is still `Repeat with --yes to send these requests.`

`requirements set` maps `--platform` to `osCode`, `--level` to `reqType` (`minimum` or `recommended`) and `--os` to `osDescription`. The POST body contains only flags that were present, so an omitted field stays as the API left it. When every provided field already matches, nothing is sent.

`media remove` checks that every id is a UUID, then GETs media and DELETEs a JSON array of the ids in the order given. The API answers 204 whether or not each id matched. Preview lists the DELETE and does not send it.

`game update` reads the current app, tags, links and requirements, and the public catalog. The decoder records which keys the file defines. An omitted `tags`, `links` or `requirements` section is left alone. A present `tags` or `links` section removes remote rows that are not in the file. A present `requirements` section updates rows that differ and keeps rows that are absent. `data.kept_requirements` lists those rows, and `data.note` is `Requirement rows not in the file are kept. No route deletes them.`

Text fields are patched only when they differ. Tags are matched by name, case-sensitive, against `GET /apps/tags` with no key. The first duplicate catalog name wins. An unknown name is `studio-game-file-invalid` after the reads and before any write. A link matches on `type`. A `store` link matches on URL. A changed store URL is a delete and a create. Any other changed URL is a PATCH. The `schema` key must be `haiven.dev/studio-game/v1`. A `game_id` in the file that disagrees with `--game` is `studio-game-file-invalid` before the network.

Writes go out in this order: PATCH app, POST tags, DELETE tags, POST links, PATCH links, DELETE links, POST requirements. Tag adds and deletes, and link patches and deletes, are sorted by id. Creates keep file order. A second run of the same file sends no write.

```mermaid
flowchart LR
  read[GET app, tags, links, requirements, catalog]
  patch[PATCH app text that differs]
  tags[POST new tag ids, DELETE missing tag ids]
  links[POST, PATCH, DELETE links]
  req[POST requirement rows that differ]
  read --> patch --> tags --> links --> req
```

## Game file

`schemas/studio-game.schema.json` is generated with the other schemas. Its id is `urn:haiven.dev:studio-game:v1` and its title is `haiven.dev/studio-game/v1`. `haiven schema studio-game` prints it. `import-steam` writes this shape, and `game update` reads it:

```toml
schema = "haiven.dev/studio-game/v1"
game_id = "4c7e9f10-2a3b-4c5d-8e9f-a0b1c2d3e4f5"
name = "Star Drift"
publishers = ["Astrotechs"]
short_description = "A roguelike in orbit."
long_description = '''
Pilot a salvage ship through a collapsing station.
'''
tags = ["Action", "Roguelike"]

[[links]]
type = "website"
link = "https://stardrift.example"

[[links]]
type = "store"
label = "Steam"
link = "https://store.steampowered.com/app/1234560"

[[requirements]]
platform = "windows"
level = "minimum"
os = "Windows 10 64-bit"
processor = "Intel Core i5-4460"
memory = "8 GB RAM"
graphics = "GeForce GTX 960"
storage = "10 GB"

[source]
kind = "steam_store"
ref = "https://store.steampowered.com/app/1234560"
```

Each command's result schema is `schemas/studio-*.schema.json`, reflected from the success value and paired with the studio error object and with `{}`. The matching golden file is under `internal/cli/testdata/golden/`.

## Media upload

`--kind` is `banner` (body field `heroImage`), `square`, `landscape`, `portrait`, `screenshot` or `video`. Store art and video take one file. Screenshots take one or more. Video requires `--thumbnail`. Images are JPEG, PNG or WebP and video is MP4, by extension and by `http.DetectContentType` on the first 512 bytes. A video larger than 375000000 bytes (`studio.VideoMaxBytes`, the API default of `MEDIA_VIDEO_MAX_BYTES`) is `studio-media-file-invalid` before the file is read and before any request.

A file is skipped when the latest `provenance.jsonl` line for this game, kind and SHA-256 names a media id that `GET .../media` still lists. If that latest line has status `scanning`, the command sends `POST .../media/complete` with `{"mediaIds":["<id>"]}` and does not upload the bytes. A 409 on that repeat fails the file so the next run uploads it. Anything else is uploaded, including a file removed in Studio.

New screenshots and videos get `displayOrder` one past the highest listed id of that kind, or 0 when none are listed, then increment inside the command. Store art sends no `displayOrder`. The media id is a UUID version 4 derived from the SHA-256 of the kind, the path and the bytes, so the same file plans the same id. The API retires the previous store-art image of that kind when the new one is promoted.

`POST /media` is one request for the new files of that kind. Video always sends `fileSize`, so the API can return multipart URLs. The part size is the one in the response. If `partSize` is not positive, or `partUrls` is not the number of parts, that file fails. If the response has a single `presignedUrl` and no upload id, the file is one PUT. The thumbnail is PUT first, as one object, with its content type. Parts send no content type. The ETag is passed through unchanged, including quotes. A 2xx part with no ETag counts as a failed attempt.

`POST .../media/complete` is one media id per request. The body is `mediaIds`, plus `videoThumbnails` for a video, plus `uploads` of `{mediaId, uploadId, parts:[{partNumber, etag}]}` when the upload was multipart. Part numbers start at 1. A single-PUT video omits `uploads`. 204 with an empty body is `uploaded`. 202 is `scanning` and the command can still be ok. 422 is `rejected`. 409 and an S3 failure are `failed`. A preview of a file that would be sent uses status `planned`, which is not an API status. The command is ok when every file is `uploaded`, `scanning` or `skipped`. One `rejected` or `failed` file makes the outcome `api-error`. `applied` is true when `--yes` ran, the command did not stop on a hard error, and some recorded request status is 2xx. A 202 counts. A 200 from `POST /media` counts even when complete is 422.

```mermaid
sequenceDiagram
  participant C as haiven studio media upload
  participant L as provenance.jsonl
  participant A as API
  participant S as presigned URL
  C->>C: sniff type and size
  C->>A: GET /studios/keys/self
  C->>L: latest line for this game, kind and SHA-256
  C->>A: GET .../media
  alt latest status is scanning
    C->>A: POST .../media/complete
  else media id is still listed
    C->>C: status skipped
  else upload
    C->>A: POST .../media
    A-->>C: presigned URL, or uploadId and partUrls
    C->>S: PUT thumbnail, file or each part
    S-->>C: 2xx and ETag
    C->>A: POST .../media/complete
  end
  C->>L: one line for each file sent or completed
```

## Provenance

Each file the command sends or completes appends one JSON line to `provenance.jsonl` in the working directory, or to `--provenance-file`. The same object is `data.provenance`. Skipped and planned files are not recorded. A video records the video file. The thumbnail is an input of that upload. Lines are appended for `rejected` and `failed` as well as `uploaded` and `scanning`. A missing file is an empty log. A line that is not JSON is `studio-media-file-invalid` after the key check and before writes. A failed append adds `studio-media-file-invalid` with message `writing provenance: ` plus the error, without an absolute path.

The fields, in this order, are `schema`, `recorded_at`, `game_id`, `media_kind`, `media_id`, `status`, `file`, `sha256`, `source`, `source_ref`, `consent_record`, `key_id`. `schema` is `haiven.dev/studio-provenance/v1`. `recorded_at` is UTC. `sha256` is lowercase hex with no `sha256:` prefix. `key_id` is the key id from `whoami`. `--source` defaults to `developer_disk`. `--source-ref` defaults to the relative path with forward slashes. `--consent-record` defaults to empty. The latest line wins for the same game, kind and SHA-256.

```json
{"schema":"haiven.dev/studio-provenance/v1","recorded_at":"2026-12-10T09:12:44Z","game_id":"4c7e9f10-2a3b-4c5d-8e9f-a0b1c2d3e4f5","media_kind":"screenshot","media_id":"8e2f4a6c-1d3b-4f5e-9a7c-2b4d6f8a0c1e","status":"uploaded","file":"press/shot.png","sha256":"f02a830cf03a1cf756c0461481db682bc9254a5a399f847494d33850c3ff7156","source":"developer_disk","source_ref":"press/shot.png","consent_record":"","key_id":"6a0d8c7e-1b2f-4e3d-9a8b-7c6d5e4f3a21"}
```

The tests pin `recorded_at` to `2026-12-10T09:12:44Z` through `studio.Now`. A real run uses the clock.

## Upload skill

`skills/haiven-studio-upload/` ships with the CLI. `SKILL.md` is the flow. `README.md` is how to install it for Claude, for Codex, and how to run the scripts. Python 3.9 or newer, standard library only. Each script sends one request, prints the body unchanged, and exits 0 on a 2xx status and 1 otherwise. `_haiven.py` reads the same two variables under the same target and key rules, sets `Authorization: Bearer`, and uses the user agent `haiven-studio-upload`. A write without `--apply` prints the method, URL and body with the key redacted and does not send. Scripts take `--studio` and `--game` on the command line. `tags_catalog.py` calls `GET /apps/tags` with no key. `media_put.py` is a raw PUT: it does not check the API base, does not send the key, and does not retry. `media_start.py` prints `sha256` on stderr before the request and the upload URLs on stderr after the response. `media_complete.py` appends the same provenance line as the CLI, including when the status is not 2xx, once a response has been received. 204 is `uploaded`, 202 is `scanning`, 422 is `rejected`, and any other answered status is `failed`.

| Script | Request |
|---|---|
| `whoami.py` | `GET /studios/keys/self` |
| `steam_import.py` | `GET /studios/apps/steam/import` |
| `game_create.py` | `POST /studios/{studio_id}/apps` |
| `game_get.py` | `GET .../apps/{app_id}` |
| `game_set_name.py`, `game_set_publishers.py`, `game_set_short_description.py`, `game_set_long_description.py` | `PATCH` one field |
| `tags_catalog.py` | `GET /apps/tags`, no key |
| `tags_list.py`, `tags_add.py`, `tags_remove.py` | `GET`, `POST`, `DELETE .../tags` |
| `links_list.py`, `links_add.py`, `links_update.py`, `links_remove.py` | `GET`, `POST`, `PATCH`, `DELETE .../external-links` |
| `requirements_list.py`, `requirements_set.py` | `GET`, `POST .../requirements` |
| `media_list.py` | `GET .../media` |
| `media_start.py` | `POST .../media` for one file |
| `media_put.py` | `PUT` of the file, or one slice, to a presigned URL |
| `media_parts.py` | `POST .../media/parts` |
| `media_complete.py` | `POST .../media/complete`, then the provenance line |
| `media_remove.py` | `DELETE .../media` |

## Examples

Requests send `User-Agent: haiven-cli/<version>` and, except `GET /apps/tags` and S3 PUTs, `Authorization: Bearer` plus the studio key. JSON bodies send `Content-Type: application/json`. The secret is not shown here.

`GET /studios/keys/self` for a key bound to Star Drift, as `internal/cli/testdata/golden/studio-whoami.json`. The golden `kit_version` is the test value `1.2.3`.

```json
{
  "schema": "haiven.dev/cli-result/v1",
  "command": "studio whoami",
  "ok": true,
  "code": "ok",
  "kit_version": "1.2.3",
  "data": {
    "key_id": "6a0d8c7e-1b2f-4e3d-9a8b-7c6d5e4f3a21",
    "key_prefix": "haiven_sk_3f9a1c2e",
    "studio": {"id": "9b1c2d34-5e6f-4a7b-8c9d-0e1f2a3b4c5d", "name": "Astrotechs"},
    "game": {"id": "4c7e9f10-2a3b-4c5d-8e9f-a0b1c2d3e4f5", "public_id": 100427, "name": "Star Drift"},
    "permissions": ["app.edit"],
    "expires_at": "2027-03-10T09:00:00Z",
    "base_url": "https://sbx.haiven.gg/v0",
    "contract": {
      "surface": "upload/v0",
      "revision": "0.1.0",
      "digest": "sha256:188ae64d883d27df8936608da6bafbe43d401ef85a9e541a38002b04ad462a97"
    }
  },
  "diagnostics": [],
  "next": [],
  "truncated": false
}
```

A studio-wide key returns `"game": null` and the permissions on that key. `TestWhoamiNullGameMatchesSchema` checks that payload against the `studio whoami` schema.

`haiven studio game set short-description --value "A roguelike in orbit." --preview --json`, from `studio-game-set-preview.json`:

```json
{
  "schema": "haiven.dev/cli-result/v1",
  "command": "studio game set",
  "ok": true,
  "code": "ok",
  "kit_version": "1.2.3",
  "data": {
    "game_id": "4c7e9f10-2a3b-4c5d-8e9f-a0b1c2d3e4f5",
    "applied": false,
    "requests": [
      {
        "method": "PATCH",
        "path": "/studios/9b1c2d34-5e6f-4a7b-8c9d-0e1f2a3b4c5d/apps/4c7e9f10-2a3b-4c5d-8e9f-a0b1c2d3e4f5",
        "body": {"shortDescription": "A roguelike in orbit."},
        "before": {"shortDescription": "A space roguelike."}
      }
    ],
    "contract": {
      "surface": "upload/v0",
      "revision": "0.1.0",
      "digest": "sha256:188ae64d883d27df8936608da6bafbe43d401ef85a9e541a38002b04ad462a97"
    }
  },
  "diagnostics": [],
  "next": ["Repeat with --yes to send these requests."],
  "truncated": false
}
```

The same command with a key the API rejects, from `studio-whoami-refused.json` for the key check. `data.contract` is present on this error:

```json
{
  "schema": "haiven.dev/cli-result/v1",
  "command": "studio whoami",
  "ok": false,
  "code": "api-error",
  "kit_version": "1.2.3",
  "data": {
    "contract": {
      "surface": "upload/v0",
      "revision": "0.1.0",
      "digest": "sha256:188ae64d883d27df8936608da6bafbe43d401ef85a9e541a38002b04ad462a97"
    },
    "response": {"status": 401, "code": "unauthorized"}
  },
  "diagnostics": [
    {
      "code": "studio-key-refused",
      "severity": "error",
      "message": "HTTP 401 from GET /studios/keys/self: unauthorized",
      "fix": "Create a new key in Studio settings, API keys, and set HAIVEN_STUDIO_KEY."
    }
  ],
  "next": [],
  "truncated": false
}
```

`POST /studios/{studio_id}/apps` body: `{"name":"Star Drift"}`. `POST .../tags` and `DELETE .../tags` bodies are JSON arrays of tag id strings. `POST .../external-links` is an array of `{type, link}` and `label` when set. `PATCH .../external-links` adds `id`. `DELETE .../external-links` and `DELETE .../media` are arrays of id strings. `POST .../requirements` is an array of `{osCode, reqType}` plus the optional text fields that were set. `POST .../media/parts` is `{mediaId, uploadId, partNumbers}`.

A screenshot preview records status `planned` and a `POST .../media` body of one screenshot object (`id`, `fileExt`, `contentType`, `displayOrder`). See `studio-media-upload-preview.json`. Apply goldens cover 204 `uploaded`, 202 `scanning`, 422 `rejected` and 409 `failed`.

## Lifecycle and failure

1. **Second run.** `game update`, `game set` and `requirements set` read current state and send only differences, so the same input sends nothing the second time (`TestGameUpdateSecondRunSendsNothing`, `studio-game-set-noop`). `media upload` skips a file whose provenance media id is still listed (`TestMediaUploadSkipRule`) and completes a `scanning` line again (`TestMediaUploadRecordsScanning`). `game create` is a new draft every time (`TestGameCreateSecondRunMakesAnotherDraft`). Replacing the key is a new value of `HAIVEN_STUDIO_KEY`. The CLI does not rotate keys.
2. **Off and on again.** There is no local daemon. Unset `HAIVEN_STUDIO_KEY` and the next command stops at `studio-key-missing`. A revoked key fails the next request with `studio-key-refused`. Provenance lines stay in the file the developer names. The CLI does not delete them.
3. **Failure of each call.** A failed API write stops the command. `data.requests` holds the writes answered before the failure, with `status` (`TestNoRetryOnAPIWrite`). A failed S3 part is retried three times. A 403 renews the URL once. The file then fails with `part upload failed` and the command continues (`TestMediaUploadPartRetryAndFailure`). 202 is `scanning` and the command can still exit 0. 409 and 422 fail that file and the outcome is `api-error`. The CLI does not delete a pending media row. That cleanup belongs to the API.
4. **What the operator sees.** `uploaded` is recorded only after 204 from complete. `data.files[].status` is the status the response produced. Human output for `whoami` prints the studio, the game or `game: none`, the key prefix and the expiry. It does not print the secret (`TestKeyIsNeverPrinted`).
5. **Wrong input.** Missing or insecure target, missing key, missing game, unknown field, unknown tag, wrong media type, and a video over 375000000 bytes are refused as the diagnostic table says. The video check is before any request (`TestVideoOversizeIsRefusedBeforeRequest`, `TestStudioBaseURLRules`). An overwrite of the Steam import file is refused before a request (`TestImportSteamRefusesOverwrite`).
6. **Behaviour outside this binary.** Presigned URL lifetime and the part size come from the API response. This CLI reads `partSize` from that response and does not hard-code 16 MiB. Steam import rate limits are enforced by the API. The CLI sends one GET.
7. **Numbers.** The video cap is `studio.VideoMaxBytes`, 375000000, repeating the API default so the check can fail before a request. The API remains the authority. The API timeout is 60 seconds and the part PUT timeout is 10 minutes, both in `internal/studio/client.go`. Part attempts are three, in `putPart`. The description revision is `0.1.0` in `internal/studio/contract.go` and in the embedded file.

## What this change leaves out

`haiven mcp serve` is not in this change. There is no `internal/mcp` package and the module does not require the MCP Go SDK. Listing a studio's games, deleting a requirement row, reordering media, and build upload have no command here. Provenance stays in the local JSONL file. The CLI does not store it on the server. Single image PUTs are not retried. API writes are not retried.

## Tests

Golden files under `internal/cli/testdata/golden/studio-*.json` cover whoami, each write as preview and apply, and each diagnostic: target missing, target insecure, key missing, confirmation required, game required, forbidden, a mismatched game, an invalid game file, an invalid media file, an invalid field, a noop set, a 500 and an unreachable host. `TestPublishedSchemas` checks `schemas/studio-*.schema.json`.

- `TestEveryCommandDeclaresEffects` requires `inputs` on every command and the `writes` and `destructive` values above.
- `TestStudioRequestsMatchUploadDescription` validates recorded requests against the embedded file.
- `TestValidateRequestAcceptsRouteTable` in `internal/studio` accepts the route table and rejects a body or query the description does not allow.
- `TestGameUpdateSecondRunSendsNothing`, `TestMediaUploadSkipRule`, `TestMediaUploadPartRetryAndFailure`, `TestMediaUploadRecordsScanning`, `TestNoRetryOnAPIWrite`, `TestGameCreateSecondRunMakesAnotherDraft`.
- `TestStudioTimeouts`, `TestStudioCancelStopsRequest`, `TestKeyIsNeverPrinted`, `TestStudioBaseURLRules`, `TestVideoOversizeIsRefusedBeforeRequest`, `TestWhoamiNullGameMatchesSchema`, `TestImportSteamRefusesOverwrite`.
- `TestSkillScripts` runs each script with Python 3.9 or newer against an `httptest` server. The server checks API requests with `studio.ValidateRequest`. `media_put.py` is accepted as a raw PUT under `/s3/`.
- `scripts/boundary_test.go` `TestOnlyPublicDependencies` walks the tree, including `skills/haiven-studio-upload`.

`go test ./...` runs these. `task golden` regenerates schemas and golden files when their output is meant to change.

## Related

- [ADR 0067](https://github.com/haiven-dev/haiven-docs/blob/main/decisions/0067-studio-upload-cli-and-mcp.md), the decision for studio upload in the CLI and the skill.
- [HAVN-1682](https://haiven-inc.atlassian.net/browse/HAVN-1682), the ticket for this work.
- [README](../../README.md), the short pointer to this note.
- [skills/haiven-studio-upload/SKILL.md](../../skills/haiven-studio-upload/SKILL.md), the script flow.
- `internal/studio/upload-v0.openapi.json`, the description the binary embeds.
