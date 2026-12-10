---
name: haiven-studio-upload
description: Create and update a Haiven Studio game and upload its images and video, one HTTP request at a time. Use when a developer asks to draft a game, import Steam store text, set page fields, tags, links or requirements, or upload store art, screenshots or video with a studio key.
---

# Studio upload

Use `haiven studio` when the `haiven` binary from this repository is on `PATH`. It plans with `--preview` and sends with `--yes`. The scripts in `scripts/` are the same routes, one request each, for an agent that calls them directly.

Set both variables in the environment. Do not write the key into a file, a prompt, or a command line.

- `HAIVEN_API_URL` is the API base, including `/v0`. It must be `https`, or `http://localhost` or `http://127.0.0.1`.
- `HAIVEN_STUDIO_KEY` starts with `haiven_sk_`. These scripts do not read `HAIVEN_TOKEN`.

A write is sent only when the command line contains `--apply`. Without it, the script prints the method, the URL and the JSON body, redacts the key, and does not open a connection. A read is sent as soon as it is run. Each script prints the response body unchanged and exits 0 on a 2xx status, 1 otherwise. A usage error exits 1. Do not retry a failed or timed-out API write. Run `whoami.py` again and continue from the current state.

Python 3.9 or newer, standard library only. Run a script from any working directory:

```sh
python scripts/whoami.py
```

## Order

1. `whoami.py`. Read `studio.id`, `app.id` when the key is bound to a game, `permissions` and `id` (the key id). Pass that studio id as `--studio` and the game id as `--game` on later scripts. A studio-wide key has no `app`; take the game id from `game_create.py` or from the developer.
2. Page text. `game_get.py`, then one of `game_set_name.py`, `game_set_publishers.py`, `game_set_short_description.py`, `game_set_long_description.py`. Publishers take one `--value` per name. Show the preview, then repeat the same command with `--apply`.
3. Tags. `tags_catalog.py` reads every tag and sends no key. Match names there, then `tags_list.py`, `tags_add.py` and `tags_remove.py` with `--tag` repeated once per tag id.
4. Links. `links_list.py`, then `links_add.py` (`--type`, `--link`, optional `--label`), `links_update.py` (those plus `--id`) or `links_remove.py` (`--id` repeated).
5. Requirements. `requirements_list.py`, then `requirements_set.py` with `--platform` and `--level` (`minimum` or `recommended`). Add `--os`, `--processor`, `--memory`, `--graphics`, `--storage` and `--notes` only for fields that should change. A row left out of this call stays on the game.
6. Media. `media_list.py`, then the upload steps below. `media_remove.py` takes one or more `--media-id` and deletes them.

`game_create.py --studio <id> --name <name> --apply` creates one draft and returns it. Run it again and the API creates another draft. `steam_import.py --steam-id <id>` reads store text. It does not download images or write a file; the CLI command `haiven studio game import-steam` is the one that writes the TOML.

`game create` needs permission `studio.manage_app` on a key that is not bound to a game. The other game and media routes need `app.edit`. `whoami.py` and `steam_import.py` accept any studio key. `tags_catalog.py` accepts none.

## One image or video

`media_start.py` takes one `--file` and `--kind`: `banner`, `square`, `landscape`, `portrait`, `screenshot` or `video`. A video also takes `--thumbnail`. Optional `--title` and `--display-order` (default 0). JPEG, PNG and WebP for images, MP4 for video, by extension. Banner is sent as `heroImage`. Store art is one object. Screenshots and videos are one-item lists and include `displayOrder`. A video body includes `fileSize`, the thumbnail extension and content type.

Before the request, stderr has one line `sha256 <hex>`. After a response, stderr also lists `presignedUrl`, `thumbnailPresignedUrl` and `partUrl` lines when the body has them. Stdout stays the response body.

`media_put.py --url <presigned> --file <path> --apply` sends the bytes. `--offset` and `--length` select one part. `--content-type` sets the header when you pass it. The URL is used as given: no API base check, no studio key, no retry. The timeout is 10 minutes. Without `--apply` it prints the method, the URL, `sha256` and `size`, not the bytes.

When the start response has `uploadId` and `partUrls`, put each part, then `media_parts.py` if a part URL has expired: `--media-id`, `--upload-id`, and `--part` once per part number. That script sends one POST and does not retry it.

`media_complete.py` sends `POST .../media/complete` for one `--media-id`. Add `--video-thumbnail` when a video has a thumbnail id. Add `--upload-id` and `--part <number>:<etag>` when the upload was multipart. The ETag is copied as the server returned it, quotes included. On any HTTP response it appends one line to `provenance.jsonl`, or to `--provenance-file`. Exit 0 only for a 2xx body. 204 is recorded as `uploaded`, 202 as `scanning`, 422 as `rejected`, and any other answered status as `failed`.

The line fields, in this order, are `schema` (`haiven.dev/studio-provenance/v1`), `recorded_at` (UTC, second precision), `game_id`, `media_kind`, `media_id`, `status`, `file`, `sha256`, `source`, `source_ref`, `consent_record`, `key_id`. `--source` defaults to `developer_disk`. `--source-ref` defaults to the file path with forward slashes. `--consent-record` defaults to empty. `--key-id` is the id from `whoami.py`. The same file can be shared with `haiven studio media upload`.

API calls time out after 60 seconds. The user agent is `haiven-studio-upload`. Redirects are not followed.

## Scripts

| Script | Request |
|---|---|
| `whoami.py` | `GET /studios/keys/self` |
| `steam_import.py` | `GET /studios/apps/steam/import?steamID=` |
| `game_create.py` | `POST /studios/{studio_id}/apps` |
| `game_get.py` | `GET /studios/{studio_id}/apps/{app_id}` |
| `game_set_name.py`, `game_set_publishers.py`, `game_set_short_description.py`, `game_set_long_description.py` | `PATCH` that app with one field |
| `tags_catalog.py` | `GET /apps/tags`, no key |
| `tags_list.py`, `tags_add.py`, `tags_remove.py` | `GET`, `POST`, `DELETE .../tags` |
| `links_list.py`, `links_add.py`, `links_update.py`, `links_remove.py` | `GET`, `POST`, `PATCH`, `DELETE .../external-links` |
| `requirements_list.py`, `requirements_set.py` | `GET`, `POST .../requirements` |
| `media_list.py` | `GET .../media` |
| `media_start.py` | `POST .../media` for one file |
| `media_put.py` | `PUT` to a presigned URL |
| `media_parts.py` | `POST .../media/parts` |
| `media_complete.py` | `POST .../media/complete`, then the provenance line |
| `media_remove.py` | `DELETE .../media` |
