---
name: haiven-studio-upload
description: Create and edit Haiven Studio games, import Steam metadata, and upload store art, screenshots and video with the public Haiven CLI and a studio key.
---

# Studio upload

## Find or install the CLI

Try the executable at `HAIVEN_CLI_BIN`, then the managed install path in the [setup instructions](README.md#install-from-the-skill), then `haiven` on `PATH`. Run `capabilities --json` on each candidate. Require `ok: true` and the exact names of the commands needed in `data.commands[].name`. Include `studio whoami` when using a studio key.

If none qualifies, run the bundled [Windows installer](scripts/install.ps1) or [macOS and Linux installer](scripts/install.sh) with the required commands as shown in the [setup instructions](README.md#install-from-the-skill). After it succeeds, run `capabilities --json` on the installed path and use that executable for the rest of the task. If the installer fails, report its error and stop. If a compatible version is already available, use its executable path or release tag.

Set `HAIVEN_API_URL` to the API base including `/v0`. Use HTTPS, or HTTP on `localhost` or `127.0.0.1`. Keep `HAIVEN_STUDIO_KEY` in the environment. Its prefix is `haiven_sk_`. The public tags catalog works without a key.

## Confirm the target and the changes

For a workflow that uses a studio key, run `haiven studio whoami --json`. Check `data.studio`, `data.game` and `data.permissions` against the developer's request. For a studio-wide key, take the game UUID from the developer or from a confirmed `game create`. Pass it as `--game` on subsequent commands. A game-bound key supplies its own game UUID. Draft creation requires a studio-wide key with `studio.manage_app`. Game editing requires `app.edit`.

For a write, run with `--preview --json`, show the developer the target and `data.requests`, and wait for confirmation. Use the same inputs with `--yes --json` after approval. For Steam import to TOML, show the destination and `data.file`. Read the outcome and diagnostics after applying. When an API write fails or times out, read the current game or media state before deciding whether to send another write. Repeating draft creation makes another draft.

## Page edits

All commands below take `--json` for output an agent can read.

| Task | Commands after `haiven studio` |
|---|---|
| Create a draft | `game create --name <name>` |
| Read the game or edit one field | `game get`, `game set <name\|publishers\|short-description\|long-description> --value <text>`. Repeat `--value` for publisher names. Use `--from-file` for text in a local file. |
| Import Steam text and media URLs | `game steam-info --steam-id <id>` reads the data. `game import-steam --steam-id <id> --out <file>` writes a draft TOML. |
| Apply a TOML file | `game update --file <file>`. A supplied tags or links section replaces its current list. Omit both sections for a text-only update. |
| Edit tags | `game tags catalog`, `game tags list`, then `game tags add` or `game tags remove` with one `--tag <uuid>` per tag. |
| Edit links | `game links list`, then `game links add --type <type> --link <url> [--label <text>]`, `game links update` with those flags and `--id <uuid>`, or `game links remove` with one `--id <uuid>` per link. |
| Edit requirements | `game requirements list`, then `game requirements set --platform <code> --level <minimum-or-recommended>`. Pass flags for the fields to edit. |

## Media

Run `haiven studio media list --json` before changing media. Upload with `haiven studio media upload --kind <kind> <file>`. Kinds are `banner`, `square`, `landscape`, `portrait`, `screenshot` and `video`. The CLI accepts JPEG, PNG and WebP images and MP4 video. A video requires `--thumbnail <file>` and accepts `--title <text>`. Pass multiple files for screenshots. For screenshots or video, `--display-order` sets the first position. Remove specific items with `haiven studio media remove <media-id>...`.

Reuse the same `--provenance-file` for later runs. The default is `provenance.jsonl` in the working directory. If known, pass `--source`, `--source-ref` and `--consent-record`. The CLI writes to the ledger as it goes, including errors returned by the completion endpoint. It skips files whose recorded ID the media list serves and whose checksum matches. A `scanning` file is checked by completing the existing media ID. Use `data.files` to report which files uploaded, are scanning, were skipped or failed.
