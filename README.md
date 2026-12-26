# meow

Package manager for **Meow Linux**, a small Void-based distro. Go. Works with real
XBPS packages (`.xbps`) and the official Void repos, but unpacks, removes and
upgrades them itself — xbps is not involved.

```
$ meow sync
$ sudo meow install neovim
the following packages will be installed:
  libgcc-14.2.0_3
  luajit-2.1.1736781742_1
  neovim-0.10.2_1
total: 3. proceed? [Y/n]
```

Russian: [README-ru.md](README-ru.md)

## Commands

| Command | Does |
|---|---|
| `meow sync` | Fetch `<arch>-repodata` from the repos, parse `index.plist`, refresh the cache |
| `meow install <pkg>...` | Install with dependencies (`-y` no prompt, `-n` dry run, `--dep` mark the requested ones as dependencies) |
| `meow remove <pkg>...` | Remove (`-R` cascade incl. orphaned auto-deps, `--orphans` remove orphans only, `-n`, `-y`) |
| `meow upgrade` | Upgrade everything to index versions (`-n`) |
| `meow repair` | Finish an interrupted transaction from the journal |
| `meow list` | Installed packages |
| `meow search <query>` | Search names and descriptions in the cached index |
| `meow info <pkg>` | Name, version, arch, description |
| `meow enable` / `disable <svc>` | runit service `/etc/sv` ↔ `/var/service` (symlink only, runsvdir starts/stops it) |
| `meow etc-update` | Merge `*.meow-new` configs (never touches `/etc/os-release` and `/etc/fastfetch/`) |
| `meow autorun` | Run the hooks the last transaction queued (`-n` print, `--all` ignore queue) |
| `meow clean` | Drop the package cache and logs older than 30 days |
| `meow log [txid]` | List transactions or dump one |

`meow --root <path> <cmd>` works on an alt-root (a prepared OS directory) — useful
for testing without a chroot.

## How it works

**Deps.** `run_depends` from the index: package names, `provides` (also virtual,
like `cmd:awk`), version constraints (`awk>=0`, `foo-1.2_1`). Three-colour DFS, so
the order is topological and a cycle reports `circular dependency: a -> b`. Several
providers and no explicit choice → stop and list candidates, never guess.

**Journal.** Queue with phases is written to `/var/db/meow/journal.json` before
every transaction. Ctrl+C finishes the current package and keeps the journal;
`meow repair` wipes partial files, replays the post-install and completes the rest.

**Configs.** An edited `/etc` file is never overwritten: the new one lands as
`<file>.meow-new` and `meow etc-update` asks `[r]eplace [k]eep [d]elete`. On
removal an edited config survives as `<file>.meow-save`.

**Integrity.** sha256 from the index; a cached `.xbps` is reused only if the hash
matches.

**Versions.** `CompareVersions` is a port of `xbps_cmpver`: dewey segments plus a
revision after `_` (`1.2.3_4` > `1.2.3_1`), `alpha < beta < pre < rc < pl`.

**No triggers.** Nothing runs behind your back. Hooks get queued instead:

| Hook | Command |
|---|---|
| `ldconfig` | `ldconfig` |
| `dracut` | `depmod -a <kver>` + `dracut --force` for every kernel in the transaction |
| `ca` | `update-ca-certificates` |
| `fonts` | `fc-cache -f` |
| `udev` | `udevadm control --reload-rules` |
| `desktop` | `update-desktop-database -q /usr/share/applications` |
| `gschema` | `glib-compile-schemas /usr/share/glib-2.0/schemas` |
| `icons` | `gtk-update-icon-cache -q -t -f` per theme dir |
| `mime` | `update-mime-database /usr/share/mime` |

A transaction drops what it invalidated into `/var/db/meow/hooks.pending` and prints
one line per cache to stderr, plus `or run them all at once: doas meow autorun`.
`meow autorun` executes exactly that queue: missing binary → skip, failed command →
stays queued and exits 1. `-n` prints the command lines, `--all` ignores the queue
and runs everything. Under `--root` nothing is executed, only printed.

Still on you: INSTALL/REMOVE scripts run with XBPS phases only (`pre`/`post`,
`pre-remove`/`post-remove`); config merges are `meow etc-update`, never a side
effect; services are `meow enable <svc>`.

**Output.** Data (`list`, `search`, `info`, `log`, dry runs) → stdout. Progress,
warnings, hints → stderr.

## Build

Go 1.27+. One dependency: `howett.net/plist`.

```sh
git clone https://github.com/meowllluz/meowpm.git
cd meowpm
go build -o meow .
go test ./...
sudo install -Dm755 meow /usr/bin/meow
```

Runtime: `curl`, `tar`, `zstd` (Void's tar shells out to it for `.tar.zst`),
`shadow`, optionally `runit` for enable/disable.

## Config

`/etc/meow/pm.conf`:

```ini
# required
REPO_MAIN=https://repo-default.voidlinux.org/current
# optional
REPO_NONFREE=https://repo-default.voidlinux.org/current/nonfree
ARCH=x86_64
# used in the hints: doas or sudo
ESCALATOR=doas
# never touch these. On Meow Linux base-files carries the branding
IGNORE_PACKAGES=base-files
```

```sh
sudo meow sync
meow search nvim
sudo meow install neovim
sudo meow upgrade -n
```

`IGNORE_PACKAGES` is a hard block: install, upgrade and dependency resolution fail
if such a package is requested or needed.

## Data layout

```
/var/db/meow/
  installed.list        name|version|date|auto, one line per package
  <pkg>.json            files + sha256, deps, provides, conflicts, status
  <pkg>.install         package INSTALL script, if any
  <pkg>.remove          package REMOVE script, if any
  journal.json          unfinished transaction (lives only during one)
  hooks.pending         hooks queued for `meow autorun`
  log/                  sync/install/upgrade/repair logs
/var/cache/meow/
  repo_<repo>.json      index cache
  repo_<repo>.plist     extracted index.plist (debugging)
  search_<repo>.txt     flat index behind `search`
  <pkg>-<ver>.<arch>.tar.zst  downloaded packages
```

Scripts are called as `sh <script> <phase> <update>`, phase is `pre`/`post` for
INSTALL and `pre-remove`/`post-remove` for REMOVE, update is `yes`/`no`. Env:
`PKGNAME`, `VERSION`, `UPDATE`, `PKG_DESTDIR`.

## Tests

```sh
go test ./...                                  # versions, resolve, files.plist, DB, autorun
sudo ./scripts/test-chroot.sh                  # integration in a chroot (fresh Void rootfs)
ROOT=/tmp/void sudo ./scripts/test-chroot.sh   # same, into a custom dir
```

The integration script pulls the current Void glibc rootfs, bootstraps
`curl/tar/shadow/runit/zstd` via native xbps, builds meow inside and runs
`sync → install → list/info/search → remove`.

## Trying it on plain Void

[xbps2meow](https://github.com/meowllluz/xbps2meow) converts `/var/db/xbps` into
meow's format. Then xbps can go, and meow keeps upgrading the same packages from the
same repos. Imported packages get `Auto=false`, so `remove -R` won't treat them as
orphans.

## Not implemented on purpose

No downgrade, no hold/pinning, no installing local `.xbps`, no repo signature
verification (package sha256 only), no xbps-style automatic triggers (hooks wait for
`meow autorun`), no automatic `autoremove` — that's `meow remove --orphans` (or `remove -R`).

## About

One person's project. Most of the Go code is written by an AI agent from a text
description of the intended behaviour. Published as is; issues welcome.

*by AI agent

## Links

- `.xbps`/`index.plist` formats: `void-packages` `Manual.md` and
  [void-linux/xbps](https://github.com/void-linux/xbps) (`lib/package_unpack.c`).
- System build: `scripts/build-rootfs.sh`, `live/build-iso.sh`, `live/meow-install`.

GNU GPL v2 — [LICENSE](LICENSE).
