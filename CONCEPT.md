# Hearthguard – managing Linux PCs (concept)

**English** · [Deutsch](KONZEPT.md)

As of 28 Dec 2026 · Markers: **[fixed]** = decided, **[proposal]** = still to be confirmed.

> **Since 28 Dec** the focus is managing PCs over SSH without installing anything there (see the [README](README.md)). Screen
> time and the service are paused; the parts about them below still describe how they are built.

## Goal

One parent PC manages several child PCs centrally: time limits, age ratings,
remote control, blocking of software installation. **[fixed]**

- Bazzite first, then Fedora and all other Linux distributions. **[fixed]**
- Public Git repository (open source). **[fixed]** License: GPL-3.0. **[fixed]**
- Honest limit: protection against children, not against professionals with physical access and time.

## Home and office **[fixed, 27 Dec]**

Hearthguard manages Linux PCs in general; parental controls are one of two modes. Adding an entry asks which one:

- **Home:** a child with time limits, allowed hours and play times (everything below).
- **Office:** a group of PCs. No time rules, and usage times are **not recorded at all** – not just hidden,
  because monitoring employees is legally sensitive. Lockdown, shutdown, console, load and overview remain.

Fixed safety rules for both, a consequence of the frozen PCs with 0.5.0/0.6.0:

1. An administrator is never locked or logged out.
2. Setup changes nothing if no other admin account could log in at the PC afterwards.
3. Emergency off lifts everything – remotely, or at the PC itself without a network and without a working agent.

Next steps **[fixed, 28 Dec]**: PCs over SSH without the service, which is only needed for time rules ✔; updates and Flatpak programs remotely ✔; pairing by code ✔ (`internal/pair`: TLS 1.3, both sides prove the code for that connection, then only SSH keys); apt programs and snaps ✔ (the search finds all packages, also without a catalog); dnf programs ✔; lock and lockdown without the service.

### Managing an office **[fixed, 28 Dec]**, in this order
1. **Group actions** ✔: updates, programs and restart for all PCs of a group, with a result per PC. A PC that does not answer does not hold up the others.
2. **Program profiles** ✔: a named list of programs per group (e.g. "Office standard"); Hearthguard shows what is missing on each PC and installs it. It never removes anything by itself.
3. **Warnings** ✔: storage almost full, security updates waiting, restart overdue, service crashed, PC not seen for a long time.
4. **User accounts** ✔: create, lock, reset the password. The account Hearthguard logs in with and the last admin account cannot be locked.
5. **Backup with status:** back up the home folders; last successful backup, size and errors per PC; a warning if it is too old. Destination selectable per group: own NAS/server or cloud, also both at once **[fixed]**. **[proposal]** restic (encrypted, stores only changes) **[done]** to a server or NAS with rest-server, where the PCs cannot delete anything; also to SFTP (e.g. the Hetzner Storage Box), Nextcloud and S3 **[done]**, where they can; backups with a name **[done]**; progress bar and choice of what is saved **[done]**; snapshots of the Storage Box, which the PCs cannot delete **[done]**. Snapshots of the system on the PC (btrfs), also before updates, and going back to them **[done]**. Deleting old backups on a rest-server, with a login only the main PC has **[done]**. It is only finished once restoring has been tested, too.

### VPN for the home office **[done 29 Dec]**
WireGuard as a star: one managed PC that is always on is the server, the others connect to it. The main PC is not in the VPN, its SSH connections go through the server (`ProxyCommand`). Only for managing: nftables rules of its own on the server keep everybody in the VPN from reaching the server, the network behind it or each other, even if e.g. Docker has switched on forwarding there. Hearthguard first tries the way that worked last, then the other one. Tested in VMs with Debian 13, Ubuntu 26.04 and Fedora 45, including a restart. Open: pairing PCs that are already in the home office; access to files in the office.

**VPN of the router [done 29 Dec]:** instead of the server, a PC can use a WireGuard client of the router (UniFi, FRITZ!Box), set up from its `.conf`. Only packets from the VPN address go into the tunnel (routing table of its own, `ip rule from`), so it can stay on everywhere. SSH then goes straight to the VPN address. The server is either the router or a PC, never both; its address is stored once. Here the private key comes from the router; it is passed on, not stored.

### Services and Docker **[done 29 Dec]**
Two pages per PC. Services come from systemd; those that would lock us out (SSH, network, login, our own) are refused on the PC itself, under their real name. Docker is controlled as root with its own command. Updates go through Docker Compose only, and only if the checksum of the file matches the label of the running container: otherwise a `$HOME` or a changed file could start it with empty folders. Which image is newer is asked by the main PC (digest from the registry), so nothing is downloaded for it. Podman is not supported.

### Remote screen (KVM) **[done 29 Dec]**
See and use the screen of a PC with as little delay as possible.
- **Fixed rules:** only when the person at the PC agrees, and with a visible bar as long as it lasts; no bar, no picture. Exception per PC, off by default: without asking as long as nobody is logged in; whoever logs in is asked, unless the login came from the main PC itself (Enter or a click from there at most 15 s before the session appeared); the bar is shown even then.
- **How:** `hearthguard-screen` (Go) runs there as root only during the connection, started over SSH. It asks, shows the bar (X11/Xwayland, plus a notification), checks every second who is logged in and creates a virtual keyboard and mouse (uinput). `hearthguard-video` (C) reads the picture from DRM/KMS, has the graphics card convert it (EGL) and compresses it with x264; at most three pictures are on their way, so nothing queues up on slow lines. The main PC decodes with FFmpeg into shared memory.
- **Measured:** 2560×1440 on AMD and NVIDIA about 4 ms for reading and compressing; key to picture about 40 ms in a virtual machine.
- **Later:** sound, clipboard, rotated monitors.
- **Limit:** BIOS, boot menu and the password of an encrypted disk need hardware (e.g. JetKVM, PiKVM). Planned: a field per PC that opens its page.

### Managing the main PC itself, appearance **[done 1 Jan]**
- **Main PC:** the same scripts as for the others, but run directly with `sh` instead of over SSH (internal/remote/local.go). Rejected: SSH to itself, because the key has no passphrase; if root accepted it, every program in the account could become root at once. The entry is not passed on to a second main PC.
- **Appearance:** automatic, light or dark. Automatic asks the portal of the desktop, because Qt always reports light colors under GNOME.

### Still open (as of 29 Dec)

**To build**
- Deleting old backups on SFTP, Nextcloud and S3 as well
- **[done Dec 29]** Deleting old backups on a rest-server, with a separate login that only the main PC knows
- Searching, installing and removing programs with dnf (Fedora)
- Deleting user accounts; creating an account for a whole group
- **[done Dec 31]** A second main PC takes over everything from the first one with a code. Open: keeping both in step
- A command for "snapshot before every update" (so far only in the app)
- **[done Dec 29]** Back up a whole PC and bring it back from a live system (ext4, UEFI). Tested in VMs with Debian 13 and Ubuntu 26.04. Open: Fedora/Bazzite (btrfs), encrypted disks, PCs without UEFI

**To test on real devices**
- Snapshots of a real Hetzner Storage Box (so far only tested against a simulated API)
- System snapshots outside a virtual machine
- System update with progress display on Bazzite
- Connecting a PC with a code, with the password window of KDE and GNOME, on Bazzite

## Features

### Basic wishes **[fixed]**
1. **Protect system files** – the child cannot write or change anything in the system.
2. **Games by age rating** – only approved ratings (e.g. USK 12/16/18) allowed, **everything else blocked** (allowlist).
3. **Shut down from the parent PC** – immediately or by **timer** ("off in 30 min").
4. **Block software installation**.

### From the first proposal **[fixed, adopted]**
5. Daily limit + blocked hours (bedtime) per child, warning before time runs out.
6. Play time per game and day in the dashboard.
7. Remote buttons: "+30 minutes", "Lock now".
8. Later: web filter via DNS, view/control from a phone.

### Additions **[proposal]**
9. **Approval request:** the child wants a blocked game → the request appears in the dashboard → parents allow or deny it.
10. **Tamper alarm:** a device stops reporting / the agent was stopped → warning to the parents.
11. **Setup assistant** for the child account (does points 1 + 4 automatically, see below).

> Note: in Germany, games are rated by the **USK** (FSK is for films). Internationally also PEGI/ESRB.

## Architecture **[fixed, 26 Dec: desktop app + SSH, no server]**

```
Parent PC: Hearthguard app (Qt)              Child PC 1..n
┌────────────────────────────────┐   SSH    ┌───────────────────────────────────┐
│ Rules, +time, lock,            │ ───────► │ root: "hearthguard-agent ssh"     │
│ shutdown, play time            │ ◄─────── │  (forced command) → socket →      │
│ Core: internal/parent          │          │ hearthguard-agent (root service)  │
└────────────────────────────────┘          └───────────────────────────────────┘
```

| Part | Task |
|---|---|
| **Parent app** | Qt desktop app with a system tray icon **[fixed]**; next to it the command-line program `hearthguard`. Both use the core `internal/parent` and the texts from `internal/view` (household in `~/.config/hearthguard/household.json`). |
| **Agent** (root) | Store rules locally, count time, detect games, lock, shut down. **Protection also works while the parent PC is off** **[fixed]**. |
| **Session helper** (later, runs as the child) | Display only: time left, warnings, "send a request". May not decide anything. |

- **Control over SSH** with the parent PC's normal `ssh` (keys and known_hosts as in a terminal).
- **Security (important because the agent is root):** the parent key is in `/root/.ssh/authorized_keys` with `command="… ssh",restrict` – it can **only** send Hearthguard commands, no shell. `PermitRootLogin forced-commands-only`. The agent ignores unknown JSON fields; the socket is for root only.
- **Commands are totals** (rules, extra time per day, locked day, totals of the other devices) – sending them twice does no harm.
- **Time** comes from the parent PC and is carried forward within a running system by the uptime.
- **Several PCs per child:** every agent knows the totals of the other devices and calculates with the sum. The parent app distributes them when syncing, and the agents also sync directly every 30 seconds (UDP 47474, to the known addresses and by broadcast, encrypted and signed with a key per child) – so it is right even while the parent PC is off. The highest reported total per device and day always counts, so old or repeated messages do no harm.
- **Language:** Go **[fixed]**; Qt through miqt.

## Implementing the core features

### 1 + 4: System protection & installation block **[proposal]**
Under Linux a normal user cannot change system files anyway. The real gaps are:

| Gap | Countermeasure |
|---|---|
| The child is an admin (group `wheel`/`sudo`) – the Bazzite/Fedora default for the first user | Separate child account without an admin group; auto-login (Gaming Mode) to this account |
| polkit actions (Flatpak, rpm-ostree and PackageKit installation, system settings) | `/etc/polkit-1/rules.d/00-hearthguard.rules`: allowlist for the child account (shutdown, Wi-Fi, USB sticks, sound, power) – installing, system settings and admin programs need an admin password, everything else "no"; deleted on removal |
| `flatpak install --user` needs **no** admin | Bazzite does not have the malcontent interface → installing works, but the agent closes programs from user installations (recognized by `.flatpak-info`, `app-path` in the home folder) |
| AppImages, unpacked programs, `distrobox`/`podman` in the home folder | Open. The first attempt (program-start lock, see below) was removed. `noexec` on /home is not possible because Steam games are stored in the home folder. |
| GRUB menu: edit boot parameters → root shell | Set a GRUB password |
| Booting from a USB stick | BIOS password + USB boot off (instructions only, cannot be automated) |
| Tampering with agent files | Owned by root in `/etc` and `/var`; in addition a tamper alarm |

Bazzite/Fedora Atomic: `/usr` is read-only anyway; the agent is in `/usr/local` (= `/var/usrlocal`) + unit in `/etc/systemd/system/` → survives updates and also booting an older system version.

### 2c: Program-start lock **[removed in 0.7.0]**
**Idea:** the child may only start programs it **cannot change itself** – so anything downloaded, unpacked or copied to a USB stick would be blocked until the parents allow it. The agent used the Linux feature **fanotify** (`FAN_OPEN_EXEC_PERM`): the kernel asks the agent before every program start and waits for the answer.

**Why it was removed:** it could freeze the whole child PC. The agent locked its own state and then started a system program (`usermod`) while the part that answers the kernel was waiting for exactly that state. The agent was waiting for itself, and the kernel held back every program start on the PC, including the admin's, until the systemd watchdog stepped in after two minutes – and then it started all over again. Affected versions: 0.5.0 and 0.6.0.

**Conditions for a comeback:** a separate small process that only answers the kernel, never starts a program and shares no lock with the rest; it answers "allowed" when in doubt; tested as root in a virtual machine first. The old code is in the Git history (commit `ce163d8`).

### 2: Games by age rating **[proposal]**
- **Detect what is running:** Steam starts every game through its helper process `reaper` with `SteamLaunch AppId=<number>` → the agent reads that from `/proc/<pid>/cmdline`. Proton games (Windows .exe) are not a normal program start, so they are recognized by the Steam ID, not by the file.
- **Get the age rating:**
  - Steam store API (`appdetails`) – contains USK/PEGI information for many games.
  - IGDB API as an addition (also for non-Steam: Heroic, Lutris).
  - Flatpak apps: OARS content ratings from AppStream (the same data GNOME malcontent uses).
- **Rule:** rating ≤ configured level → allowed. **No rating found → blocked** until the parents approve it manually (allowlist). Parents can override any rating.
- **Enforcement:** game not allowed → close it immediately + notice "Send a request?".

### 3: Shutdown & timer **[proposal]**
- Dashboard: "Off now", "Off in X minutes", "Off at HH:MM".
- The agent shows a countdown (5 min / 1 min before), ends the game cleanly (SIGTERM first, then SIGKILL), then `systemctl poweroff`.
- **Time limit used up → log out the child account** (`loginctl terminate-user`), the PC stays on. **[fixed]** Shutdown only by command/timer from the parent PC.

### Time limits **[proposal]**
- Time only counts during an active session (subtract idle time via logind/idle hint).
- Per child: daily limit, blocked hours per weekday, optionally separate limits per game.

## Desktop differences (the biggest technical hurdle)

| Environment | Display/warning | Lock |
|---|---|---|
| **Bazzite Gaming Mode (gamescope)** | open: overlay window on top of gamescope (like MangoHud) – **to be researched first** | end the game, end the session |
| KDE Plasma | notification via D-Bus | `loginctl lock-session` |
| GNOME | notification via D-Bus | `loginctl lock-session`; possibly also use malcontent |
| Others (XFCE, Cinnamon …) | D-Bus notification (standard) | `loginctl` |

The agent relies only on **systemd/logind, polkit and D-Bus** – practically all major distributions have them. Distributions without systemd (Void, Alpine, Artix) come later.

## Distribution (later) **[proposal]**
- AppImage of the parent app ✔ (`packaging/appimage.sh`).
- German and English ✔ (app, command line, README, concept).
- `.rpm` / `.deb` packages (e.g. with nfpm/goreleaser), Fedora COPR, AUR.
- Atomic systems (Bazzite, Bluefin, Silverblue): install script to `/usr/local` + `/etc`; possibly suggest a `ujust` command.
- Parent app as a Flatpak.

## Known limits
- **Time window across midnight** (e.g. 18:00–02:00): the time after midnight counts towards the new day, so the daily limit starts again at midnight.
- **Changing the clock:** no effect in a running system (the agent uses the uptime). But anyone who sets the **BIOS clock** ahead and restarts while the parent PC is off gets a new day → set a BIOS password (already listed under system protection).
- **Setup over SSH:** on the first connection the app remembers the child PC's key without asking (like `ssh -o StrictHostKeyChecking=accept-new`) and then sends the admin password. So check the address carefully; a different PC at the same address would be refused later.
- **Two PCs, network disconnected:** a child's PCs sync directly (UDP port 47474 in the home network, signed). If a PC is disconnected, it keeps counting on its own and catches up once it is connected again – until then the child can use more than the limit across both PCs.
- **Two PCs one after the other, parent PC off:** if PC A is already off when PC B starts, B learns nothing about A – syncing needs two PCs running at the same time (or the parent PC). It catches up the next time they run together.
- **Own Wi-Fi networks:** when locked down, the child may only create Wi-Fi connections *for itself*. However, the KDE/GNOME dialogs suggest "available to all users" – that is blocked (it could be used to change the firewall zone for everyone). The child has to untick that box, otherwise "not authorized" appears. In theory, an own connection could also set a firewall zone that blocks syncing – the app then warns ("receives nothing from …").
- **Self-downloaded programs:** the child can run unpacked programs, AppImages and scripts from its home folder or a USB stick (only self-installed Flatpaks are closed). The time limit still applies to them.
- **Console:** opens a terminal with `ssh ADMIN@PC` (password in the terminal); the parent app's key still only works for Hearthguard commands.
- **Polkit allowlist:** exact action names (e.g. mounting a USB stick yes, internal disks/boot partition no; restart yes, restart into the BIOS or an old system version no).
- **GRUB password** stays after *removing* a device; *uninstalling* deletes it (unless it was set before 0.6.0: `sudo rm /boot/grub2/user.cfg` on the child PC).
- **Syncing and power failure:** like the PC's own totals, those of the other PCs are saved at most once per minute (spares the SSD) – pulling the plug loses one minute at most.
- **Gaming Mode:** notices ("5 minutes left") have not been tested there yet.

## Related tools
- GNOME malcontent: GNOME only, one device only – possibly use it as well.
- Timekpr-nExT, LiFE Parental Control: one device only.
- Steam Families: Steam account only – a good addition, but does not replace anything at system level.

## Roadmap **[proposal]**
0. **Feasibility (Bazzite only, one PC):** the agent detects a running Steam game in Gaming Mode, counts time, ends it after the limit; test the display in Gaming Mode.
1. **Basic version:** A) control over SSH + setup command ✔ · B) Qt app with a system tray icon ✔ · C) sync between a child's PCs ✔ · D) AppImage ✔, Flatpak open.
2. **Lockdown:** a) polkit allowlist for the child account, remove admin rights, close user Flatpaks ✔ · b) GRUB password (Fedora/Bazzite via `/boot/grub2/user.cfg`) ✔ · c) program-start lock: removed, see above · create the child account in the assistant.
3. **Age ratings:** USK/PEGI lookup, allowlist, approval requests.
4. **Expansion:** web filter (DNS), phone view, packages for Fedora/Debian/Arch.

## Decisions
- [x] Project name: **Hearthguard** **[fixed, 26 Dec]**
- [x] Language: **Go** **[fixed, 26 Dec]**
- [x] Parent side: **desktop app (Qt)** on one main PC, control **over SSH**, no server **[fixed, 26 Dec]**
- [x] When time is up: **log out the child account** (do not shut down) **[fixed, 26 Dec]**
- [ ] Age rating system: USK as the default, PEGI/ESRB selectable?
