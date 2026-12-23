<div align="center">

# WhiteRose

**A light Wayland desktop for Ubuntu and Fedora, built from the ground up.**

![The WhiteRose desktop: Files open under the top bar and the island](docs/screenshots/files.png)

[Install](#install) · [Features](#features) · [Screenshots](#screenshots) · [Roadmap](ROADMAP.md) · [Architecture](ARCHITECTURE.md)

</div>

WhiteRose is a complete desktop: its own compositor, shell, session daemon and apps, designed together in one Figma file. It isn't a theme on GNOME or KDE, and it isn't built on niri or Hyprland. Efficiency comes first: redraw only what changed, stop hidden UI from drawing, and keep background work bounded without stopping calls, downloads or builds.

## Install

Ubuntu 26.04 or Fedora 45. One command downloads the latest release, checks its signature and installs it:

```sh
curl -fsSL https://github.com/BlueBeard63/WhiteRose/releases/latest/download/install.sh | sh
```

Then log out, pick **WhiteRose** on the login screen, and log in. Updates arrive through **Settings › Updates**.

<details>
<summary>Installing the packages by hand</summary>

Download both packages for your system from the [latest release](https://github.com/BlueBeard63/WhiteRose/releases/latest) and install them together (`whiterose` needs its `whiterose-core-<version>`):

```sh
# Ubuntu
sudo apt install ./whiterose-core-*_amd64.deb ./whiterose_*_amd64.deb
# Fedora
sudo dnf install ./whiterose-core-*.x86_64.rpm ./whiterose-*.x86_64.rpm
```

`sh install.sh --check` checks a release without installing it.

</details>

## Features

**Windows.** Floating by default, or tiled (dwindle and master-stack, with tabbed groups), chosen for everything and overridden per workspace or monitor. Drag to an edge or into your own snap zones, set per-app window rules, and keep drop-down scratchpads on a key. X11 apps (Spotify, Steam) work like any other window.

**The island.** One shape hanging from the top bar that turns into the launcher, the dock, the switchers, clipboard history, screenshots, a note, the agenda and music. It tucks into the bar under a maximized window.

**The shell.** Quick settings, notifications, a calendar with the weather, night light, and a lock screen with fingerprint unlock. WhiteRose is also the polkit agent and the notification server.

**Settings.** One module per page, with search across every setting: displays (monitors known by their EDID, not the port), appearance, keyboard and shortcuts (every one remappable), network, Bluetooth, sound, power, users and fingerprints, privacy, apps and updates.

New profiles bind only **Super** (launcher), **Super+L** (lock), hardware media/volume/microphone/brightness keys and emergency console switching. Optional global actions start unassigned; app-owned shortcuts are unchanged. Upgrades preserve existing bindings. **Keyboard & shortcuts → Reset to defaults…** asks before restoring the minimal defaults and removing custom and scratchpad bindings; it keeps their command definitions and app shortcuts. The Modules page expands related controls in place and unloads collapsed sections.

The shortcut list shows assigned actions only. **Add shortcut** offers unassigned built-in actions and saved commands, or **Terminal command…** to define a custom command and record its keys. Custom commands run through `/bin/sh -c`, supporting quoted arguments, environment variables and pipes.

**Files and Notepad.** A file manager with tabs, dual panes, indexed search, tags, network shares, cloud drives and no dialogs ([everything it does](apps/files/FEATURES.md)), and a plain-text and code editor.

**Recovery and memory pressure.** Updates are signed, installed beside the running version and switched behind a health check, with your settings put back if the new one doesn't come up. Memory protection warns by default; automatic closure is opt-in, excludes known terminals and protected apps, and uses identity-checked app scopes. It reduces risk, but cannot guarantee survival of a system-wide out-of-memory event. Crashes are recorded; assign **Snapshot for a bug report** in Keyboard & shortcuts to capture a report by key.

## Screenshots

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/launcher.png" alt="The app launcher dropping from the island"><br><sub><b>Launcher</b>: apps, files, commands and a calculator (SUPER)</sub></td>
    <td width="50%"><img src="docs/screenshots/calendar.png" alt="The calendar panel"><br><sub><b>Calendar</b>: events and the weather, from the clock</sub></td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/settings-appearance.png" alt="Settings, Appearance"><br><sub><b>Settings › Appearance</b>: theme, accent, wallpapers and fonts</sub></td>
    <td><img src="docs/screenshots/settings-displays.png" alt="Settings, Displays"><br><sub><b>Settings › Displays</b>: arranged by drag, matched by EDID</sub></td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/settings-keyboard.png" alt="Settings, Keyboard and Shortcuts"><br><sub><b>Settings › Keyboard & shortcuts</b>: every shortcut remappable</sub></td>
    <td><img src="docs/screenshots/settings-updates.png" alt="Settings, Updates, with a release ready to apply"><br><sub><b>Settings › Updates</b>: signed, health-checked, rolled back if needed</sub></td>
  </tr>
</table>

<details>
<summary>The Figma designs they started from</summary>

Every screen starts in Figma, and the code follows the frames closely.

<table>
  <tr>
    <td width="50%"><img src="docs/designs/launcher.png" alt="Design: App Launcher"><br><sub>App Launcher</sub></td>
    <td width="50%"><img src="docs/designs/window-switcher.png" alt="Design: Window Switcher"><br><sub>Window Switcher (SUPER+TAB)</sub></td>
  </tr>
  <tr>
    <td><img src="docs/designs/quick-settings.png" alt="Design: Quick Settings"><br><sub>Quick Settings</sub></td>
    <td><img src="docs/designs/calendar.png" alt="Design: Calendar"><br><sub>Calendar</sub></td>
  </tr>
  <tr>
    <td><img src="docs/designs/screenshot-tool.png" alt="Design: Screenshot, region"><br><sub>Screenshot: Region (SUPER+SHIFT+S)</sub></td>
    <td><img src="docs/designs/settings-displays.png" alt="Design: Settings, Displays"><br><sub>Settings › Displays</sub></td>
  </tr>
</table>

</details>

## How it fits together

```mermaid
flowchart LR
    subgraph Session
      L["whiterose-launch<br/><sub>picks the version, health check, rollback</sub>"]
      WM["whiterose-wm<br/><sub>Rust + Smithay compositor</sub>"]
      SH["Shell<br/><sub>QuickShell / QML: bar, island, panels, Settings</sub>"]
      D["whiterosed<br/><sub>Go session daemon</sub>"]
      A["Apps<br/><sub>Files, Notepad (Qt Quick + Rust)</sub>"]
    end
    L --> WM
    WM -- "IPC socket (JSON)" --- SH
    WM -- starts --> D
    SH -- "Unix socket (JSON)" --- D
    A -- "settings" --- D
    D -- "D-Bus" --- SYS["NetworkManager · BlueZ · UPower · logind<br/>AccountsService · fprintd · polkit · PipeWire"]
```

| Folder | Built with | Job |
|---|---|---|
| `compositor/` | Rust, [Smithay](https://github.com/Smithay/smithay) (vendored and patched) | `whiterose-wm`: rendering, input, windows and layouts, XWayland, Wayland protocols |
| `shell/` | QML on [QuickShell](https://quickshell.org) | The bar, island, panels, lock screen, prompts and the Settings app. UI only |
| `daemon/` | Go | `whiterosed`: settings, hardware, accounts, calendars, updates, memory; `whiterose-launch`: the session launcher |
| `apps/` | Qt Quick + Rust ([cxx-qt](https://github.com/KDAB/cxx-qt)) | Files, Notepad and their shared `kit` of controls |
| `packaging/` | Shell, nfpm | The `.deb` and `.rpm`, built in containers |

Why it's built this way: [ARCHITECTURE.md](ARCHITECTURE.md).

## Build from source

Local builds/tests share a two-worker background budget across terminals and
worktrees. CI and release builds keep their existing policy. See
[development performance](docs/development-performance.md) for overrides,
opt-in per-monitor frame timing and the local Firefox playback benchmark.
For a conservative unattended Firefox/LibreOffice/video activity mix with
batch statistics and a shareable results bundle, see the
[daily-use capacity test](docs/daily-use-benchmark.md).

You'll need Rust, Go, Qt 6 (with its QML modules) and QuickShell.

```sh
make check        # every test: Go (race detector), Rust (clippy) and the shell's JS
make ui-test      # click-and-check tests: real WhiteRose sessions, clicked through by name
make run-nested   # WhiteRose in a window on your current desktop
make dev-apps     # Settings, Files and Notepad in your launcher, run from this checkout
make run-tty      # on the real screens (log in on a text console, Ctrl+Alt+F3, first)
make package      # the .deb and .rpm, built in Ubuntu and Fedora containers
```

`make shots` saves screenshots for review in `build/shots`.

## Roadmap

0.3 (layouts, X11 apps, memory protection) is out. Next come the overview and gestures, look and feel, WhiteRose's own login screen, online accounts and more distributions. **1.0 is a complete daily driver**, and a sandboxed Go / Rust / QML module API follows in 1.x.

[![The WhiteRose roadmap](docs/roadmap.png)](ROADMAP.md)

Every feature in detail: [ROADMAP.md](ROADMAP.md). The module API's design: [API.md](API.md).

## Whose desktop this is

WhiteRose is a personal project and the desktop I use every day. Expect rough edges, and expect things to change.

It's built for me first. Commits here mostly go to what I find frustrating or haven't got round to fixing, and to changes that are clearly good; other requests may well not happen, and that's not a judgement on them. If you want it to work differently, **fork it**: it's MIT-licensed for exactly that, and good forks get a link here.

**Forks:** none yet.

## Thanks

WhiteRose stands on [Smithay](https://github.com/Smithay/smithay), [QuickShell](https://quickshell.org), [Qt](https://www.qt.io), [cxx-qt](https://github.com/KDAB/cxx-qt), [godbus](https://github.com/godbus/dbus), the [Lucide](https://lucide.dev) icons and the Geist typeface.

## License

MIT. See [LICENSE](LICENSE).
