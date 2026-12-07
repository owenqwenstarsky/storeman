<img src="assets/icon.svg" width="64" height="64" alt="">

# storeman

Find and reclaim disk space on macOS, Linux and Windows. Storeman is
both a TUI and a CLI: every command opens an interactive view in a terminal,
and prints tables or JSON when you pass `--plain` / `--json` or pipe it.

- **Hunt** finds regenerable build folders (`node_modules`, Rust/Maven `target`,
  Gradle `build`, Python virtualenvs and caches, `Pods`, `.next`, …) in
  projects you haven't touched lately.
- **Sweep** checks a curated list of known storage hogs for your OS: package
  manager caches, Xcode and simulators, toolchains, AI models, Docker, app and
  browser caches, logs, old installers and the Trash.
- **Explore** lets you browse any folder tree sorted by size.

## Install

```sh
go install github.com/owenqwenstarsky/storeman/cmd/storeman@latest
```

Or build from source with `go build ./cmd/storeman`.

## Usage

```sh
storeman                     # interactive home screen
storeman hunt                # idle projects under ~ (default: idle ≥ 14 days)
storeman hunt ~/code --older-than 30d --type node,rust
storeman sweep               # known storage hogs on this OS
storeman explore ~/Downloads
```

Scripting:

```sh
storeman hunt --plain                              # table
storeman hunt --json | jq '.total_bytes'           # JSON
storeman hunt --older-than 60d --dry-run           # preview a cleanup
storeman hunt --older-than 60d --delete --trash -y # move to Trash
storeman sweep --select safe --dry-run
storeman sweep --select npm-cache,xcode-deriveddata --delete --permanent -y
storeman explore / --plain --top 20
```

Other commands: `storeman rules` (hunt rules), `storeman catalog` (sweep
locations), `storeman history` (what was cleaned), `storeman config init|path|show`.

### Keys (interactive)

| Key | Action |
| --- | --- |
| `↑`/`↓`, `j`/`k`, `PgUp`/`PgDn`, `g`/`G` | move |
| `space` | select / unselect |
| `enter`, `→` / `←` | expand / collapse (Hunt, Sweep), open / go up (Explore) |
| `d` | delete or clean the selection |
| `a` | select all (Hunt) · clear selection (Sweep) |
| `S` | select all **safe** items (Sweep) |
| `+` / `-` | change the idle threshold (Hunt) |
| `s` | change the sort order |
| `/` | filter |
| `o` | reveal in Finder / Explorer / file manager |
| `r` | rescan |
| `esc` / `q` | back / quit |

## How deleting works

You choose each time. When you press `d` (or pass `--delete`), Storeman asks
whether to **move to the Trash / Recycle Bin** or **delete permanently**.
Scripts must pass `--trash` or `--permanent`, plus `--yes`. Storeman refuses to
guess when there's no terminal to ask.

- **Tool cleanup commands first.** If a cache has its own cleanup command and
  the tool is installed, Storeman runs that command instead of deleting files
  (`brew cleanup`, `docker system prune`, `npm cache clean`, `go clean -cache`,
  `pnpm store prune`, `xcrun simctl delete unavailable`, …). Commands run
  directly, without a shell, from the temp folder so project config in your
  current folder can't change what they clean. Stopping a run (`esc`) takes
  effect after the current item; a running command is allowed to finish.
- **Risk levels.**
  - **safe**: rebuilds itself.
  - **caution**: has to be downloaded again, or may hold something you want.
    Permanently deleting caution items asks you to press the key twice.
  - **info**: Storeman shows the size and the manual command (for example
    `sudo apt-get clean`) but never deletes it. Storeman never asks for
    sudo or admin rights.
- **Safety checks.**
  - Some paths are never deleted: `/`, top-level folders, your home folder,
    `~/Library`, `~/Documents`, `C:\Windows`, and others.
  - Right before deleting, Storeman re-checks each item. It must be the same
    folder it scanned (same file id), it must not have turned into a symlink,
    and it must not be a mount point. A protected folder reached through
    another spelling (a symlinked path, a firmlink, a Windows short name) is
    also refused.
  - Symlinks and Windows junctions are never followed.
  - Permanent deletion never crosses into another file system, and never
    changes permissions outside the folder being deleted.
- **Honest numbers.**
  - Sizes are actual disk usage, and hard-linked files are only counted once.
    Hard-linked bytes (common with pnpm) are reported as shared because
    deleting them may not free space.
  - After a permanent delete, Storeman reports how much the disk's free space
    actually changed.
  - Moving to the Trash frees nothing until you empty it. Storeman tells you
    this every time.
- **History.** Every action is appended to a JSON-lines log. View it with
  `storeman history`.

### How Hunt decides a project is idle

A project's root is the nearest folder with `.git`. Failing that, it is the
nearest folder with a project manifest (`package.json`, `pyproject.toml`,
`go.mod`, …). Your home folder is never used. Its **last activity** is the
newest modification time of the project's own files. The build folders
themselves, VCS internals, and files like `.DS_Store` are ignored, and
`.git/HEAD` and the git reflog count too, so a recent commit or checkout keeps
a project "fresh". Access times aren't used because most systems don't record
them reliably.

With `--delete`, Hunt only deletes projects whose idle time is fully known.
Projects whose activity check was cut short (very large projects) or found no
dated files are skipped with a note; review those in the interactive view.

Each artifact needs a marker beside it. For example, `target/` only counts next
to `Cargo.toml` or `pom.xml`, and `node_modules/` only next to `package.json`.
Virtualenvs are recognized by `pyvenv.cfg` plus `bin`/`Scripts` and `lib`/`Lib`
inside them, and CMake build folders by `CMakeCache.txt` plus `CMakeFiles`,
whatever their name. A folder that is itself a project (it has `.git` or a
manifest) is never treated as an artifact. Folders directly inside your home
folder (`~/.gradle`, `~/.expo`, `~/bin`, …) are never matched either, even if a
stray `package.json` sits in your home folder.

## Configuration

`storeman config init` writes a commented config file to
`~/Library/Application Support/storeman/config.toml` (macOS),
`~/.config/storeman/config.toml` (Linux) or `%APPDATA%\storeman\config.toml`
(Windows). You can change the default roots and exclusions, the idle
threshold, and the size mode (disk or apparent). You can also add your own
hunt rules and sweep locations. Custom entries are **caution** unless you set
`risk = "safe"`:

```toml
[[hunt.rule]]
id = "sbt-out"
names = ["target"]
parent_markers = ["build.sbt"]

[[sweep.location]]
id = "game-captures"
name = "Game captures"
paths = ["~/Videos/Captures"]
children = true
min_age = "90d"
risk = "caution"
```

## Notes by platform

- **macOS.**
  - Scanning Desktop, Documents and Downloads may trigger permission prompts.
    Folders the system won't let Storeman read are counted and skipped.
    Giving your terminal Full Disk Access lets it see everything.
  - Items trashed by Storeman don't support Finder's "Put Back".
- **Linux.** Trash follows the freedesktop.org spec, including per-drive trash
  folders.
- **Windows.**
  - Items go to the Recycle Bin. On drives without one (network shares, some
    removable drives) Storeman reports that the bin is unavailable instead of
    deleting permanently.
  - If an item is too big for the bin, Windows shows its own warning dialog
    instead of deleting it permanently without asking.
  - Emptying the Recycle Bin from Sweep clears it on all drives.
  - Online-only OneDrive files count as using 0 bytes.
  - NTFS-compressed, CompactOS and sparse files (such as WSL and Docker
    `.vhdx` disks) are counted at the space they actually use on disk, not
    their full length. Other files count at their length.
  - Hard links aren't detected on Windows, so hard-linked files (such as a
    pnpm store) are counted once for each link.

## Development

```sh
go test -race ./...
GOOS=windows go vet ./... && GOOS=linux go vet ./... && GOOS=freebsd go vet ./...
```

Scanning, Hunt, Sweep, deletion, trash and the TUI screens are all tested
against an in-memory file system (`internal/fsys.Mem`). The tests never touch
your real files.
