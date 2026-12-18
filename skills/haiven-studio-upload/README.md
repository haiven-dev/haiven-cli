# Studio upload skill

Copy this folder, including `scripts/`, to `.claude/skills/haiven-studio-upload` or `.codex/skills/haiven-studio-upload`. Keep [SKILL.md](SKILL.md) at the root of the copied folder.

## Install from the skill

Use `HAIVEN_CLI_BIN` to select an existing compatible executable. If the skill finds no compatible CLI, run the local installer for your operating system. Set `skill_dir` or `$skillDir` below to the absolute directory containing `SKILL.md`. Supply every command needed for the task in `HAIVEN_REQUIRED_COMMANDS`, one per line.

The installers download a public GitHub release and verify the archive against its SHA-256 checksum before running the candidate's local help. By default they select the latest release. Set `HAIVEN_VERSION` to select a specific compatible release. An incompatible release leaves the install directory untouched.

### macOS and Linux

The skill uses `${XDG_DATA_HOME:-$HOME/.local/share}/haiven/studio-cli/haiven`.

```sh
install_dir="${XDG_DATA_HOME:-$HOME/.local/share}/haiven/studio-cli"
HAIVEN_INSTALL_DIR="$install_dir" HAIVEN_REQUIRED_COMMANDS='studio whoami
studio media upload' sh "$skill_dir/scripts/install.sh"
```

After installation, run `"$install_dir/haiven" capabilities --json`.

### Windows

The skill uses `%LOCALAPPDATA%\haiven\studio-cli\haiven.exe`.

```powershell
$env:HAIVEN_INSTALL_DIR = Join-Path $env:LOCALAPPDATA 'haiven\studio-cli'
$env:HAIVEN_NO_PATH = '1'
$env:HAIVEN_REQUIRED_COMMANDS = @('studio whoami', 'studio media upload') -join "`n"
powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File (Join-Path $skillDir 'scripts\install.ps1')
```

After installation, run `& (Join-Path $env:HAIVEN_INSTALL_DIR 'haiven.exe') capabilities --json`. The install uses the current user's local app data and leaves `PATH` alone.

## Connect to Studio

Set `HAIVEN_API_URL` to the API base including `/v0`. Set `HAIVEN_STUDIO_KEY` in the environment. Run `studio whoami --json` with the verified executable to check the studio and game.
