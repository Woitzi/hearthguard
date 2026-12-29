<p align="center"><img src="docs/wordmark.png" alt="Hearthguard" width="640"></p>

<h3 align="center">Manage Linux PCs from one place – at home and in the office</h3>

<p align="center"><b>English</b> · <a href="README.de.md">Deutsch</a></p>

<p align="center">
  <a href="LICENSE"><img src="docs/badge-license-en.svg" alt="GPL-3.0"></a>
  <img src="docs/badge-linux.svg" alt="Linux: Bazzite, Fedora, Ubuntu">
  <a href="https://buymeacoffee.com/woitzi"><img src="docs/badge-coffee.svg" alt="Buy Me a Coffee"></a>
</p>

<p align="center"><a href="https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage"><img src="docs/download-en.svg" alt="Download the AppImage"></a></p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="CONCEPT.md">Concept and roadmap</a> ·
  <a href="https://github.com/Woitzi/hearthguard/releases">All versions</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/app-en-dark.png">
    <img src="docs/app-en-light.png" alt="Hearthguard overview: three PCs in the groups Family and Office with state and load (sample data)" width="820">
  </picture>
</p>

<table>
  <tr>
    <td width="33%"><img src="docs/cpu-en.png" alt="CPU page with the load of the last minute"><br><sub>Load over the last minute</sub></td>
    <td width="33%"><img src="docs/store-en.png" alt="Program store of a PC"><br><sub>Install programs remotely</sub></td>
    <td width="33%"><img src="docs/update-en.png" alt="Running update with progress bar and log"><br><sub>Updates with progress and log</sub></td>
  </tr>
</table>

## What it does

| Feature | What you get |
|---|---|
| 🖥️ **Overview** | All PCs in groups: processor, graphics card, memory, storage, Linux version, who is logged in, restart needed |
| 📈 **Live load** | CPU, memory, graphics card, storage and network as graphs over the last minute, with clock and temperature |
| 📦 **Programs** | A small store per PC: search, install and remove Flatpaks, on Debian and Ubuntu also all apt packages and snaps |
| ⬆️ **Updates** | See what is new, then install it with a progress bar and a live log – for rpm-ostree, dnf, apt, Flatpak and Snap |
| 🔌 **Remote control** | Shut down or restart now or by timer, open an SSH console |
| 🌍 **English and German** | App and command line |

Everything runs over **SSH**, without a cloud, an account or a server. **Nothing needs to be installed** on the managed PCs.

> [!NOTE]
> Hearthguard is still young. It has been tried on Bazzite, Fedora and Ubuntu. Use it at your own risk.

## Quick start

**1. On your main PC:** [download the AppImage](https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage), make it executable and start it:

```sh
chmod +x Hearthguard-x86_64.AppImage
./Hearthguard-x86_64.AppImage
```

**2. On the PC you want to manage:** switch on SSH and note the address.

```sh
sudo systemctl enable --now sshd    # Debian/Ubuntu: ssh instead of sshd
hostname -I
```

**3. In the app:** "Add group", then "Connect PC (SSH)" – enter the address, your admin account there and its password.
Hearthguard stores this PC's SSH key in that account; from then on it logs in without a password.

## Passwords and security

- **Looking needs no password:** overview, load, the program list and the search for updates.
- **Neither does anything else**, once a PC was connected with its password: the SSH key is enough ([how this works](#no-password-just-the-ssh-key)).
- **Your main PC is the key:** whoever can use your account there can log in to the managed PCs.

## No password, just the SSH key

The admin account's password is needed once per PC, normally when connecting it. With it, Hearthguard stores the SSH key of
your main PC for `root` as well, so the rights belong to the key, not to the admin account. The password is never saved.
**This also means:** whoever has your key has full rights on all managed PCs.

If the SSH server of a PC does not let `root` log in with a key, Hearthguard uses a sudo rule there instead that allows exactly
one helper program (`/etc/hearthguard-update`), which only installs updates and programs from the sources set up there,
plus restarting and shutting down. Everything else keeps asking for the password on that PC. To undo both, run this on that PC:
`sudo sh -c 'rm -f /etc/hearthguard-update /etc/sudoers.d/zz-hearthguard-update-*; sed -i /hearthguard-root/d /root/.ssh/authorized_keys'`.

### With your own sudo rule

If you would rather not enter a password in Hearthguard at all, add the rule yourself (Debian, Ubuntu). It is the same one that
[Kleeblatt](https://github.com/mordu646/kleeblatt) uses; if you already have it there, that one is enough. On the PC, run
`sudo visudo -f /etc/sudoers.d/hearthguard` and add, replacing `USER`:

```
USER ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot
```

Store your SSH key there (`ssh-copy-id USER@PC`) and leave the password empty in "Connect PC (SSH)". Hearthguard notices the
rule by itself. It covers updates, installing and removing packages, and restarting right away. For shutting down and
for appointments ("in 15 minutes"), append `, /usr/bin/systemctl poweroff, /usr/sbin/shutdown`; if somebody else is logged in, appointments
still ask for the password, so that person can be warned. Flatpaks and Snaps still ask for
the password.

**Good to know:** `apt-get` can run any command as `root`. Whoever gets into this account therefore has full rights on that PC.
To undo it: `sudo rm /etc/sudoers.d/hearthguard`.

> [!WARNING]
> **Do not use agent versions 0.5.0 and 0.6.0:** their program-start lock could freeze the managed PC
> completely – no program would start any more, not even for the admin. It was removed in 0.7.0.
> Affected PCs: run the setup again (replaces the agent), or run `sudo systemctl disable --now hearthguard-agent` there.

## More details

<details>
<summary><b>The app in detail: AppImage, autostart, PC page, console</b></summary>

**As an AppImage** (one file, nothing to install; 64-bit Intel/AMD, Debian 12, Ubuntu 23.04, Fedora 37 or newer,
`ssh` must be available; if Ubuntu/Debian reports `libOpenGL.so.0`: `sudo apt install libopengl0`).

**[⬇ Download the AppImage](https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage)** ([all versions](https://github.com/Woitzi/hearthguard/releases)), then:

```sh
chmod +x Hearthguard-x86_64.AppImage             # make it executable (once)
./Hearthguard-x86_64.AppImage                    # start the app
./Hearthguard-x86_64.AppImage cli status         # command line
```

You only need it on the main PC.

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

The app syncs every 30 seconds and keeps running in the system tray after you close the window.

**Layout:** all PCs, the warnings, the groups, the program profiles and the settings are on the left, the right side always shows exactly one
page. A row with "›" opens another page, the button at the top left leads back.

**Page of a PC:** click the PC. *Device information* shows what is built in; *CPU*, *Memory*, *Graphics card*, *Storage* and
*Network* show the course over the last minute and exact values. *Programs* is a small store with everything that PC
can install: Flatpaks, and on Debian and Ubuntu the packages of the distribution and snaps. *Updates* finds and installs
updates, *Settings* changes the name, address, admin account and group. The program catalog comes from the managed
PC itself; only preview pictures and the icons of snaps are loaded from the internet (Flathub, Ubuntu, Debian,
Snap Store) by the main PC when you look at them. On Debian and Ubuntu the search also finds packages
without a catalog entry, such as `htop` or `nginx` – even on a server without a software center. A package that others need is not removed, nor is anything the PC needs to
start and stay reachable (kernel, boot loader, network, `openssh-server`, `sudo`).

**User accounts:** on the page of a PC. Hearthguard shows the accounts of the people there, creates new ones, locks them and sets
new passwords; a safe password is already filled in. Locking logs the person out right away and also applies to SSH keys, the
files stay. The account Hearthguard logs in with and the last administrator who can still log in cannot be locked. Accounts
that are managed centrally (LDAP, domain) are not included.

**Backup:** on the page of a PC, or "Back up all" on the page of a group. Every PC saves its home folders by itself once a day, also
while the main PC is off, and catches up if it was off. Only changes are transferred, and everything is encrypted before it leaves the
PC ([restic](https://restic.net), installed automatically). Left out are caches, the trash, installed Steam games, images of containers (not their volumes) and other drives.
The page shows the last backup, its size and errors; after three days without one there is a warning. "Restore files …" puts
everything or a single file into a new folder in the home folder, also on another PC, e.g. a new one with the same account name.

The destination is a server or NAS with [rest-server](https://github.com/restic/rest-server). With `--append-only`, the PCs can only add
backups and never delete any, so malicious software on a PC cannot destroy them:

```
docker run -d --name rest-server --restart unless-stopped -p 8000:8000 -v /path/for/backups:/data \
  -e OPTIONS="--append-only --private-repos" restic/rest-server
docker exec -it rest-server create_user hearthguard     # asks for a new password
```

In Hearthguard: "New destination …", address `http://SERVER:8000`, that user and password. Several destinations at once are possible.
Good to know:
- **Keep the recovery data** (Settings → Backup destinations) in a password manager as well. If the main PC breaks, nobody can read the
  backups without the keys.
- Old backups are not deleted yet, so the space needed grows with the changes.
- With `http://` the server's password crosses the network unencrypted; outside your own network use `https://`.

**All PCs of a group:** the page of a group has "Update all", "Restart all" and "Shut down all", the page of a program has "On all
PCs". A window shows the result of each PC. Command line: `hearthguard update-group GROUP`,
`install-group GROUP PROGRAM-ID`, `restart-group GROUP [MINUTES]`.

**Load over time:** on the page of a PC, small graphs show CPU, memory, network, graphics card and storage over 10 minutes,
24 hours, 7 or 30 days. The main PC stores the values (`~/.config/hearthguard/history`) while Hearthguard runs there;
a gap means that nothing was measured.

**Warnings:** once an hour Hearthguard checks every PC and reports storage that is almost full (less than 10 % and 50 GB free),
security updates that are waiting, a restart that has been due for three days, crashed services and PCs that have not answered for two
weeks (and on five days on which Hearthguard was running). Atomic systems such as Bazzite do not say which updates concern security; there a warning appears if the system is over two weeks
old and a newer one exists. Every warning is reported only once, security updates only after two days, because many PCs install
them by themselves. "Ignore" hides a warning until the problem is solved. Checks only happen while Hearthguard is running. Command line:
`hearthguard warnings`.

**Program profiles:** a profile is a list of programs that the PCs of a group should have. "Office standard", "Working from
home", "Learning" and "Creative" are there from the start and can be changed. Under "Program profiles" you put them
together and switch them on for your groups. On the page of the group, Hearthguard shows what is missing on each PC and installs it; new PCs
of the group can get it right when you connect them. Nothing is ever removed because of a profile. Command line:
`hearthguard profiles`, `group-profile GROUP PROFILE`, `check-group GROUP`, `complete-group GROUP`.

**During an update** the page shows what is being updated, a progress bar, the current step and the log as it is
written. You may leave the page; the update continues and the log is there when you come back.

**Console:** for each managed PC, "Console" opens a terminal with SSH to that PC's admin account (e.g. to
install something there); on the command line `hearthguard console DEVICE [ADMINACCOUNT]`.

</details>

<details>
<summary><b>The Hearthguard service: screen time and lockdown (paused)</b></summary>

Hearthguard started as parental controls. That part needs a service on the managed PC and is **switched off at the
moment**: it does not appear in the app. The code is still there (`ScreenTimeEnabled` in `internal/parent/defaults.go`),
and PCs that already have the service keep working with it.

It adds a daily limit, allowed hours, "+30 min", "Lock now", play time per game and a lockdown (installing software and
system settings only with an admin password). The rules keep working while the main PC is off.

| | At home | In the office |
|---|---|---|
| Entry | one child with one or more PCs | a group of PCs |
| Daily limit, allowed hours, "Lock now" | yes | no |
| Usage and play times | counted | **not recorded** (existing ones are deleted) |
| Lockdown, shutdown, console, load, overview | yes | yes |

**Admin access and emergency off**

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

</details>

<details>
<summary><b>Service: setting up by hand, what gets installed, removing</b></summary>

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

</details>

<details>
<summary><b>Command line (main PC)</b></summary>

```sh
hearthguard add-office Accounting        # add a group
hearthguard connect office-pc Accounting admin   # connect a PC over SSH (its key must be accepted there)
hearthguard status                       # sync and show everything
hearthguard shutdown office-pc 15 | restart office-pc 15 | cancel-shutdown office-pc
hearthguard console office-pc            # SSH console
```

With the service: `add-child Mia 90`, `rules Mia 90 08:00 20:00`, `add-device child-pc Mia`, `time Mia +30`,
`lock Mia`, `unlock Mia`.

Data: `~/.config/hearthguard/household.json`. Day changes and bedtimes follow the time zone of the
main PC (to override: `HEARTHGUARD_TZ=Europe/Berlin`); the managed PCs adopt it.

</details>

<details>
<summary><b>Service: what the agent does</b></summary>

| Event | Effect |
|---|---|
| 5 / 1 minute before the end | desktop notification |
| time used up, bedtime or "lock" | the account is locked (expiry date, also works against auto-login) and logged out – immediately with "lock" |
| "time +30" or "unlock" | the account is unlocked immediately |
| "shutdown", "restart" | notifications 5/1 minute before, then `systemctl poweroff` or `systemctl reboot` |
| main PC off | keeps working with the last rules (limit, bedtime, scheduled shutdown) |
| state file damaged | locks as a precaution until new rules arrive |

Games are recognized by Steam's launch process (`reaper SteamLaunch AppId=…`).
Testing without any effect: `hearthguard-agent run -dry-run -config … -state … -socket …` (also without root).

</details>

<details>
<summary><b>Languages</b></summary>

English and German. App, command line and the notices on the managed PC follow the system language.
To choose one yourself: tray icon → "Language / Sprache", or `hearthguard language de|en|auto`.
Every command also has a German name (`hearthguard sperren Mia`); both always work.

</details>

<details>
<summary><b>Building</b></summary>

```sh
desktop/build.sh          # app + command line + agent into dist/ (Qt part in a Distrobox, see the script)
go test ./...
```

</details>

## Contributing and security

Please report bugs and ideas as issues. Security problems should not be posted
publicly; please use GitHub's private reporting ("Report a vulnerability"). Known limits are listed openly
in [CONCEPT.md](CONCEPT.md).

## Support

Do you like Hearthguard? I am happy about a coffee: ☕ https://buymeacoffee.com/woitzi

## Thanks

Thanks to [FamilyTux](https://github.com/mordu646/familytux) by mordu646 (GPL-3.0) for the ideas behind updates and programs over SSH.

Thanks to [Kleeblatt](https://github.com/mordu646/kleeblatt) – a small server manager for Debian
over SSH – for the inspiration.

## License

GPL-3.0, see [LICENSE](LICENSE).
