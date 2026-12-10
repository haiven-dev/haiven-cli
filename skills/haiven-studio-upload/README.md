# Studio upload skill

The folder is a skill for editing a Haiven Studio game and uploading its images and video. [SKILL.md](SKILL.md) is the flow. The scripts use Python 3.9 or newer and the standard library only.

Set `HAIVEN_API_URL` to an `https` API base that already includes `/v0`, or to `http://localhost` or `http://127.0.0.1`. Set `HAIVEN_STUDIO_KEY` to a key that starts with `haiven_sk_`. Keep the key in the environment.

## Claude

Copy or link this folder to `.claude/skills/haiven-studio-upload` in the project, or to the user skills directory Claude Code reads. The folder name stays `haiven-studio-upload`, with `SKILL.md` at its root.

## Codex

Copy or link this folder to `.codex/skills/haiven-studio-upload` in the project, or to the user Codex skills directory. Trust the skill the way you trust the other project skills.

## Run the scripts

From this folder:

```sh
python scripts/whoami.py
python scripts/game_get.py --studio <studio-id> --game <game-id>
```

A script that changes something prints the request and sends nothing until you add `--apply`. `tags_catalog.py` does not send the key. `media_put.py` puts bytes at the URL you pass and does not send the key. The command reference is in [SKILL.md](SKILL.md).
