<h1 align="center"><img src="docs/wordmark.png" alt="Hearthguard" width="640"></h1>

<p align="center"><b>English</b> · <a href="README.de.md">Deutsch</a></p>

[![License: GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-blue)](LICENSE)
[![Buy Me a Coffee](https://img.shields.io/badge/Buy%20Me%20a%20Coffee-woitzi-FFDD00?logo=buymeacoffee&logoColor=black)](https://buymeacoffee.com/woitzi)

Manage several Linux PCs from one main PC – **at home** (parental controls: daily limit, allowed hours,
"+30 minutes", "Lock now") and **in the office** (overview, lockdown, shutdown, console – without time
limits and without recording usage times).
Everything is controlled over **SSH**; protection keeps working while the main PC is off.
Bazzite first, then Fedora and all systemd distributions.
Concept and roadmap: [CONCEPT.md](CONCEPT.md).

> **Status:** main app (Qt) and command line, controlled over SSH; time limits and bedtimes; the PCs of one
> child sync their time directly (UDP 47474), even while the main PC is off; lockdown (no admin rights,
> no installing software, boot menu password).
> Still young and only tried on Bazzite/Fedora – test with a dry run first, use at your own risk.

> ⚠️ **Do not use agent versions 0.5.0 and 0.6.0:** their program-start lock could freeze the managed PC
> completely – no program would start any more, not even for the admin. It was removed in 0.7.0.
> Affected PCs: run the setup again (replaces the agent), or run `sudo systemctl disable --now hearthguard-agent` there.

## Home or office

When you add an entry, Hearthguard asks where the PCs are:

| | At home | In the office |
|---|---|---|
| Entry | one child with one or more PCs | a group of PCs |
| Daily limit, allowed hours, "Lock now" | yes | no |
| Usage and play times | counted | **not recorded** (existing ones are deleted) |
| Lockdown, shutdown, console, load, overview | yes | yes |

The overview shows the Linux version, free disk space, uptime and whether an installed update needs a restart.

## Admin access and emergency off

- **An administrator is never locked** or logged out (member of the group `wheel`, `sudo` or `admin`), even if the
  managed account becomes one later. Other accounts than the managed one are never touched at all. That also
  means: no rules apply to an account with admin rights.
- **Setup refuses to run** if no other admin account could log in at that PC afterwards.
- **An admin can always work at the PC itself:** log in there, or enter the admin password in the managed
  account when something is locked down.
- **Emergency off** lifts all restrictions until you switch it on again; it survives restarts and syncs,
  and time used meanwhile does not count:
  - in the app: "Emergency off" per PC or "EMERGENCY OFF (all)"; `hearthguard emergency-off DEVICE|all`
  - at the PC: start menu → "Hearthguard Emergency Off" (admin password), or
    `sudo hearthguard-agent emergency-off` – works without a network and even if the agent hangs
  - back on: the same button, or `sudo hearthguard-agent emergency-on`
- `sudo hearthguard-agent status` shows what applies at the PC right now.

**Languages:** English and German. App, command line and the notices on the managed PC follow the system language.
To choose one yourself: tray icon → "Language / Sprache", or `hearthguard language de|en|auto`.
Every command also has a German name (`hearthguard sperren Mia`); both always work.

## Building

```sh
desktop/build.sh          # app + command line + agent into dist/ (Qt part in a Distrobox, see the script)
go test ./...
```

## Main app

**As an AppImage** (one file, nothing to install; 64-bit Intel/AMD, Debian 12, Ubuntu 23.04, Fedora 37 or newer,
`ssh` must be available; if Ubuntu/Debian reports `libOpenGL.so.0`: `sudo apt install libopengl0`).

**[⬇ Download the AppImage](https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage)** ([all versions](https://github.com/Woitzi/hearthguard/releases)), then:

```sh
chmod +x Hearthguard-x86_64.AppImage             # make it executable (once)
./Hearthguard-x86_64.AppImage                    # start the app
./Hearthguard-x86_64.AppImage cli status         # command line
```

You only need it on the main PC; the app installs the agent on the other PCs itself ("Set up PC").

Build it yourself (only needs podman):

```sh
packaging/appimage.sh    # → dist/Hearthguard-x86_64.AppImage
```

Autostart: right-click the system tray icon → "Start at login". If you move the AppImage file
afterwards, switch the option off and on again once.

**Or install it:**

```sh
desktop/install.sh               # to ~/.local/bin, with a start menu entry
desktop/install.sh --autostart   # also start in the background at login
```

For each child the app shows time left, play time and devices, with buttons for +15/+30/+60 minutes,
"Lock now", rules (daily limit, time window) and timed shutdown. It syncs every 30 seconds, reports
"Time is up" and unreachable devices through the system tray and keeps running there after you close
the window. "Set up PC" copies the agent to a new managed PC over SSH, sets it up there with sudo
and assigns it to the child (it asks for the admin account and password of the managed PC and does not
store the password). SSH must be enabled on the managed PC (`sudo systemctl enable --now sshd`).
Without SSH, the same dialog shows the command to type in.

During setup you can also **lock down** the managed PC (installing software, system settings, clock,
firewall and admin programs only with an admin password; admin rights removed from the managed account) and set a
**boot menu password** (GRUB). When locked down, the child can only add a new Wi-Fi network for
itself – untick "available to all users" in the Wi-Fi dialog. For each managed PC, "Load" shows CPU,
graphics card, memory and storage (updated every 3 seconds while expanded).

**Console:** for each managed PC, "Console" opens a terminal with SSH to that PC's admin account (e.g. to
install something there); on the command line `hearthguard console DEVICE [ADMINACCOUNT]`.

## Setting up a PC (once, with sudo)

The child needs its **own account without administrator rights** (not in `wheel`/`sudo`), otherwise
no rules apply to it. On the main PC, `hearthguard setup-command` shows the matching
command including the key. Then copy `hearthguard-agent` to the managed PC and run:

```sh
sudo ./hearthguard-agent setup -user <account> -key 'ssh-ed25519 AAAA… parent@pc'
```

This sets up:

| What | Where |
|---|---|
| Program | `/usr/local/bin/hearthguard-agent` (writable on Bazzite/Atomic) |
| Service | `/etc/systemd/system/hearthguard-agent.service`, started |
| Account and device ID | `/etc/hearthguard/agent.json` |
| Main PC key, for Hearthguard commands **only** | `/root/.ssh/authorized_keys`: `command="/usr/local/bin/hearthguard-agent ssh",restrict …` |
| root only with a forced command | `/etc/ssh/sshd_config.d/00-hearthguard.conf` |
| SSH service on, firewall open | `systemctl enable --now sshd`, `firewall-cmd --add-service=ssh` |

Running it several times is harmless (the device ID stays the same). Add `-lock` for the lockdown,
`-unlock` to lift it again and `-remove-admin` to take admin rights away from the managed account.

**Removing it again:** "Uninstall" (one PC) or "Uninstall all" in the app, or `hearthguard uninstall DEVICE`
and `hearthguard uninstall-all yes` on the command line. The agent then deletes the locks, the service, its
settings, the boot menu password and the main app's SSH access; PCs that cannot be reached stay registered.
On the managed PC itself, use `sudo hearthguard-agent uninstall`. The SSH service stays on, and removed admin
rights stay removed (to give them back: `sudo usermod -aG wheel ACCOUNT`), as does a boot menu password set
before 0.6.0 (`sudo rm /boot/grub2/user.cfg`). Update agents older than 0.6.0 with "Set up PC" first.

## Command line (main PC)

```sh
hearthguard add-child Mia 90             # child with 90 minutes a day
hearthguard rules Mia 90 08:00 20:00     # plus allowed time window
hearthguard add-office Accounting        # office group without time rules
hearthguard add-device child-pc Mia      # assign a PC that is set up (name or IP)
hearthguard status                       # sync and show everything
hearthguard time Mia +30 | lock Mia | unlock Mia
hearthguard shutdown child-pc 15 | cancel-shutdown child-pc
```

Data: `~/.config/hearthguard/household.json`. Day changes and bedtimes follow the time zone of the
main PC (to override: `HEARTHGUARD_TZ=Europe/Berlin`); the managed PCs adopt it.

## What the agent does

| Event | Effect |
|---|---|
| 5 / 1 minute before the end | desktop notification |
| time used up, bedtime or "lock" | the account is locked (expiry date, also works against auto-login) and logged out – immediately with "lock" |
| "time +30" or "unlock" | the account is unlocked immediately |
| "shutdown" | notifications 5/1 minute before, then `systemctl poweroff` |
| main PC off | keeps working with the last rules (limit, bedtime, scheduled shutdown) |
| state file damaged | locks as a precaution until new rules arrive |

Games are recognized by Steam's launch process (`reaper SteamLaunch AppId=…`).
Testing without any effect: `hearthguard-agent run -dry-run -config … -state … -socket …` (also without root).

## Contributing and security

Please report bugs and ideas as issues. Security problems (ways around the locks) should not be posted
publicly; please use GitHub's private reporting ("Report a vulnerability"). Known limits are listed openly
in [CONCEPT.md](CONCEPT.md) – Hearthguard protects against children, not against professionals with time
and physical access.

## Support

Do you like Hearthguard? I am happy about a coffee: ☕ https://buymeacoffee.com/woitzi

## Thanks

Thanks to [Kleeblatt](https://github.com/mordu646/kleeblatt) – a small server manager for Debian
over SSH – for the inspiration.

## License

GPL-3.0, see [LICENSE](LICENSE).
