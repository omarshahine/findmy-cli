# findmy-cli

Read your Find My people, device, and item locations from the macOS FindMy.app via UI
scraping. Apple does not expose a public API for Find My locations and the
on-disk caches are encrypted with keychain-bound keys, so this tool drives the
GUI: it activates FindMy.app, switches to the People, Devices, or Items tab,
screenshots the window, and runs Vision OCR on the result.

**Privacy & consent.** This is read-only and consent-bounded. It can only see the
people who have already opted in to share their location with this Mac's Apple ID
in Apple's Find My, plus your own devices and items. It returns coarse location
only (city/state, staleness, distance), bypasses no Apple access control, and
initiates no network traffic — everything stays on-device. Use it to locate
consenting friends and family, not to monitor or track anyone without their
knowledge and consent.

## Why a Go CLI plus a Swift helper

The macOS APIs we need (Vision, CoreGraphics window list, CGEvent click) have no
Go binding. We bundle a tiny Swift binary `findmy-helper` that exposes them as
JSON-emitting subcommands, and a Go CLI `findmy` that orchestrates.

## Install

Pick the channel that matches how you'll use it:

| Goal | Channel | Command |
|---|---|---|
| Use `findmy` CLI from terminal | Homebrew | `brew install omarshahine/tap/findmy-cli` |
| Use as OpenClaw plugin (chat tools) | ClawHub | `clawhub install findmy-cli` |
| Use as Claude Code plugin | OpenClaw | `openclaw plugins install --link ~/GitHub/findmy-cli` |
| Use as a Node library | NPM | `npm install findmy-cli` |
| Hack on the code | Source | `git clone … && make` |

### Homebrew (CLI)

```bash
brew install omarshahine/tap/findmy-cli
```

Installs `findmy` and `findmy-helper` to `/opt/homebrew/bin/`. macOS only.
Tap source: [omarshahine/homebrew-tap](https://github.com/omarshahine/homebrew-tap).
First run will prompt for **Screen Recording** permission.

### ClawHub (OpenClaw plugin)

```bash
clawhub install findmy-cli
```

Registers `findmy_people` and `findmy_person` as OpenClaw tools. Shells out
to the `findmy` binary — install that via Homebrew first.
Listing: [`clawhub.com/p/findmy-cli`](https://clawhub.com/p/findmy-cli) ·
NPM package: [`findmy-cli`](https://www.npmjs.com/package/findmy-cli).

### Source build

```bash
make
```

Outputs `bin/findmy` and `bin/findmy-helper`.

Requirements:
- macOS (tested on 15+; FindMy.app is a Catalyst app)
- Go 1.22+
- Xcode Command Line Tools (`swiftc`)

## Usage

```
# List people in the sidebar with coarse location, staleness, distance.
findmy people
findmy people --json
findmy people --no-log

# Read one matching person. `--zoom` clicks the row and OCRs the detail pane
# for a street address — see the note on macOS 26+ under Limitations.
findmy person "Omar Shahine"
findmy person "Omar Shahine" --json
findmy person "Example Person" --detail-card --json

# List devices in the sidebar.
findmy devices
findmy devices --json

# Read one matching device.
findmy device "Omar's iPhone"
findmy device "Omar's iPhone" --json
findmy device "Example Phone" --detail-card --json

# List items in the sidebar.
findmy items
findmy items --json

# Read one matching item.
findmy item "AirPods Pro"
findmy item "AirPods Pro" --json

# Query the SQLite history ledger populated by people/devices runs.
findmy log "Omar Shahine" --since=24h
findmy log "Omar's iPhone" --kind=devices --limit=10 --json

### Ring a device

`ring` finds the device by scrolling the Devices sidebar, opens its card on the
map, and clicks **Play Sound**. It is a dry run unless you pass `--confirm`, so
you can check it found the right device before anything makes noise.

```bash
findmy ring "Omar's iPhone"             # locates the button, does not click
findmy ring "Omar's iPhone" --confirm   # actually plays the sound
```

Ringing needs Accessibility as well as Screen Recording, since it synthesizes
clicks. It activates Find My and switches back to the app you were in when it
finishes.

### Aliases

Aliases save typing the exact device name, and live in
`~/.config/findmy-cli/aliases.json`.

```bash
findmy alias phone "Omar's iPhone"   # set
findmy alias                         # list
findmy alias --delete phone          # remove
findmy ring phone --confirm          # any command that takes a device accepts one
```

`findmy phone` is the shorthand: with no argument it rings whatever the `phone`
alias points at.

```bash
findmy phone --confirm
```

```

Successful `findmy people`, `findmy devices`, and `findmy items` runs append parsed sidebar
records to a local SQLite ledger before printing output. Pass `--no-log` to
skip a write for one invocation. The default database path is
`$XDG_DATA_HOME/findmy-cli/history.sqlite`, or
`~/.local/share/findmy-cli/history.sqlite` when `XDG_DATA_HOME` is unset.
Set `FINDMY_HISTORY_DB=/path/to/history.sqlite` to override it.

FindMy.app menu, tab, and sidebar labels are localized on non-English macOS
installs. The CLI auto-detects the current macOS language for the supported
FindMy.app strings, and `FINDMY_LANG=fr` can be used to force a locale for
testing.

## Required macOS permissions

Grant to the terminal emulator (or to `findmy` once installed system-wide):

- **Screen Recording** — for `screencapture`
- **Accessibility** — for `osascript` menu clicks, and for scrolling the
  sidebar so `people`, `devices` and `items` read every row, not just the ones
  that fit in the window. Scrolling moves the pointer over the Find My sidebar
  while it runs. Without Accessibility those commands read one window's worth
  of rows and say so on stderr.

Settings → Privacy & Security → Screen Recording / Accessibility.

After granting, **fully quit and relaunch the host process** — TCC is read once
at process start.

## Running on a headless Mac

FindMy.app needs WindowServer compositing to render its window. WindowServer
only runs when macOS sees a display, so a Mac mini / Studio / Pro with nothing
plugged into HDMI or USB-C will return a 99 KB all-black PNG every time you
call `screencapture`, even though the process itself runs fine.

To make findmy work headless:

1. **Plug in a dummy display.** A 4K HDMI/USB-C "headless adapter" (~$10 on
   Amazon, search "4K HDMI dummy plug" or "USB-C dummy display"). macOS sees
   it as a real 4K@60Hz monitor and starts WindowServer normally.

2. **Disable display sleep** so WindowServer stays compositing:

   ```bash
   sudo pmset -a displaysleep 0
   sudo pmset -a sleep 0          # optional: also disable system sleep
   ```

   Or, for a per-session keep-awake without changing global power settings:

   ```bash
   caffeinate -d &
   ```

   Run `caffeinate` as a LaunchAgent if you want it to start at login.

3. **Verify WindowServer can see FindMy.app:**

   ```bash
   open -a FindMy
   findmy-helper window --owner FindMy
   ```

   Should return JSON with non-zero `width`/`height` and `onScreen: true`. If
   `width`/`height` are 0 or the array is empty, WindowServer isn't
   compositing — re-check display sleep and that the dummy plug is seated.

4. **Grant Screen Recording to the host process** that will call `findmy`
   (your SSH session's shell, the LaunchAgent, the OpenClaw gateway, etc.).
   TCC is per-binary path; the brew-installed `/opt/homebrew/bin/findmy-helper`
   is what needs the grant.

If you're hitting black screenshots even with a dummy plug, the CLI's
`findmy-helper permissions` output (`screenRecording: false`) is the
diagnostic — TCC denied is more common than missing display.

## Limitations

- **`device --detail-card` and `person --detail-card` are best effort.** They read
  an open card or activate the Info button beside the matched map callout.
  Both try Accessibility first and can also recognize the circled Info icon
  visually. Each checks the card title against the selected row, reads the
  address through Accessibility when available, and falls back to text within
  the verified card header. The command keeps the sidebar location if it
  cannot verify the card or find an address. Opening More Info requires
  Accessibility permission. People card detection currently recognizes the
  English Contact and Directions labels. Single-person and single-device
  queries skip the history ledger.
- **`--zoom` may not read a street address on redesigned Find My layouts.**
  The current `person` and `device` zoom path clicks the sidebar row and reads
  the resulting pane or map callout. It does not open the ellipsis detail
  card. A contributor demonstrated an Items detail card with a fuller address
  on macOS 27.2 in [#29](https://github.com/omarshahine/findmy-cli/issues/29);
  the current `item` command does not implement address enrichment or `--zoom`.
  If the current zoom path finds no address, it warns on stderr and leaves
  `precise_address` unset rather than treating map labels as an address.
  Sidebar listing, `watch`, and `log` continue to work. The original map-label
  regression is documented in [#13](https://github.com/omarshahine/findmy-cli/issues/13).
- **`watch` reads only the rows that fit in the Find My window.** It polls on
  an interval, and scrolling the sidebar every poll would keep moving your
  pointer. Make the window tall enough for the rows you watch.
- **The display must be awake and unlocked.** WindowServer stops compositing
  when the display sleeps, so `screencapture` returns a 99 KB all-black PNG.
  The CLI detects this and tells you to wake the keyboard. There is no
  software-only path to wake a sleeping display from userland — Apple gates
  `IODisplayWranglerWakeup` behind real HID hardware. See [Running on a
  headless Mac](#running-on-a-headless-mac) above for the dummy-plug fix.
- The MapKit map area does not always render into the captured bitmap (Catalyst
  quirk). This tool only reads the sidebar and detail pane text; map pins are
  not extracted.
- The FindMy.app window must be openable on this Mac (you must be signed in to
  iCloud and have at least one friend sharing).
- Window position is re-queried on every run; the app does not need to be at a
  fixed location.
- This brings FindMy.app to the foreground and steals focus during a click.
- Apple's TOS may consider GUI scraping out of scope. Use at your own risk.

## Layout

```
cmd/findmy/                     Go CLI
internal/findmy/                Orchestration + sidebar parser
helpers/findmy-helper/main.swift  window + ocr + click subcommands
bin/                            Build outputs
.claude-plugin/plugin.json      Claude Code / OpenClaw plugin manifest
commands/findmy.md              /findmy slash command
skills/findmy/SKILL.md          Auto-triggering skill
scripts/findmy.sh               Plugin wrapper (auto-builds on first use)
```

## Plugin surfaces

All four distribution channels in one repo:

| Surface | Source of truth | Auto-published |
|---|---|---|
| Homebrew formula | [`omarshahine/homebrew-tap`](https://github.com/omarshahine/homebrew-tap) `Formula/findmy-cli.rb` | GH Actions on tag push |
| NPM package | `openclaw/package.json` | GH Actions on tag push |
| ClawHub package | same as NPM, source-linked to commit | GH Actions on tag push |
| Claude Code plugin | `.claude-plugin/plugin.json` (bundle format) | manual linked install |

CI workflows under `.github/workflows/` handle NPM, ClawHub and the Homebrew
formula on every `v*` tag push (OIDC trusted publishing for NPM,
`CLAWHUB_TOKEN` for ClawHub, `HOMEBREW_TAP_TOKEN` for the tap).

The Claude Code wrapper (`scripts/findmy.sh`) builds `bin/findmy` and
`bin/findmy-helper` on first invocation via `make`. No binaries are
committed.
