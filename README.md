<p align="center"><img src="docs/wordmark.png" alt="Hearthguard" width="640"></p>

<h3 align="center">Manage Linux PCs from one place – at home and in the office</h3>

<p align="center"><b>English</b> · <a href="README.de.md">Deutsch</a></p>

<p align="center">
  <a href="LICENSE"><img src="docs/badge-license-en.svg" alt="GPL-3.0"></a>
  <img src="docs/badge-linux.svg" alt="Linux: Bazzite, Fedora, Debian, Ubuntu">
  <a href="https://buymeacoffee.com/woitzi"><img src="docs/badge-coffee.svg" alt="Buy Me a Coffee"></a>
</p>

<p align="center"><a href="https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage"><img src="docs/download-en.svg" alt="Download the AppImage"></a>
<a href="https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-Pair-x86_64"><img src="docs/download-pair-en.svg" alt="Download the small pairing program"></a></p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#warnings">Warnings</a> ·
  <a href="#backup">Backup</a> ·
  <a href="#system-snapshots">Snapshots</a> ·
  <a href="#remote-screen">Remote screen</a> ·
  <a href="#services-and-docker">Docker</a> ·
  <a href="#user-accounts">User accounts</a> ·
  <a href="#groups-and-program-profiles">Groups</a> ·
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
    <td width="33%"><img src="docs/warnings-en.png" alt="Warnings of all PCs"><br><sub>Warnings: what needs your attention</sub></td>
    <td width="33%"><img src="docs/backup-en.png" alt="Backup page of a PC with two destinations"><br><sub>Backup with status and restore</sub></td>
    <td width="33%"><img src="docs/accounts-en.png" alt="User accounts of a PC"><br><sub>Manage user accounts</sub></td>
  </tr>
  <tr>
    <td width="33%"><img src="docs/cpu-en.png" alt="CPU page with the load of the last minute"><br><sub>Load over the last minute</sub></td>
    <td width="33%"><img src="docs/store-en.png" alt="Program store of a PC"><br><sub>Install programs remotely</sub></td>
    <td width="33%"><img src="docs/update-en.png" alt="Running update with progress bar and log"><br><sub>Updates with progress and log</sub></td>
  </tr>
  <tr>
    <td width="33%"><img src="docs/pc-en.png" alt="Page of a PC with load, programs, services and accounts"><br><sub>Everything about a PC on one page</sub></td>
    <td width="33%"><img src="docs/docker-en.png" alt="Docker containers of a PC, sorted by project"><br><sub>Control and update Docker containers</sub></td>
    <td width="33%"><img src="docs/settings-en.png" alt="Settings with main PCs, VPN and appearance"><br><sub>Settings: main PCs, VPN, light or dark</sub></td>
  </tr>
</table>

## What it does

| Feature | What you get |
|---|---|
| 🖥️ **Overview** | All PCs in groups: processor, graphics card, memory, storage, Linux version, who is logged in, restart needed |
| 📈 **Live load** | CPU, memory, graphics card, storage and network as graphs over the last minute, with clock and temperature |
| 📦 **Programs** | A small store per PC: search, install and remove Flatpaks, on Debian, Ubuntu and Fedora also all packages of the distribution (apt, dnf), plus snaps, Docker, a selection for servers and files of your own |
| ⬆️ **Updates** | See what is new, then install it with a progress bar and a live log – for rpm-ostree, dnf, apt, Flatpak and Snap |
| ⚠️ **Warnings** | Storage almost full, security updates waiting, restart overdue, service crashed, backup missing, PC not seen for long |
| 💾 **Backup** | Every PC saves its home folders daily, encrypted, to your own server or NAS, a Hetzner Storage Box (SFTP), Nextcloud or S3; with status and restore. **Whole PCs** can be brought back onto an empty disk (Debian, Ubuntu); on a rest-server, old backups are deleted every week if you like |
| 🔗 **Connect with a code** | The other PC shows a code, you enter it – no terminal, no password on the main PC |
| 📸 **System snapshots** | Keep the system before an update and go back if it goes wrong (btrfs, e.g. Fedora) |
| ⚙️ **Services and Docker** | See crashed services and restart them, read logs, control containers and update them with Docker Compose |
| 👤 **User accounts** | Create and lock accounts, set a new password |
| 🏡 **Home office** | Manage PCs outside your network through a VPN of your own (WireGuard) or the one of your router |
| 🖥️ **Remote screen** | See and control the screen of a PC, once the person there agrees |
| 🏢 **Groups** | Update, back up, restart or shut down all PCs of a group; program profiles say what every PC should have |
| 🔌 **Remote control** | Shut down or restart now or by timer, open an SSH console |
| 👑 **Main PCs** | [Manage the main PC itself](#managing-the-main-pc-itself) as well, without SSH; a [second main PC](#a-second-main-pc) takes over everything with a code |
| 🌗 **Light and dark** | Like the desktop, or set to one of them |
| 🌍 **English and German** | App and command line |

<p align="center"><img src="docs/how-en.svg" alt="Your main PC manages the other PCs over SSH; they save their backups to your server or NAS and cannot delete them" width="820"></p>

Everything runs over **SSH**, without a cloud, an account or a server. **Nothing needs to be installed** on the managed PCs.
Only the backup needs more: a server, a NAS or cloud storage as the destination, and the program restic, which Hearthguard installs there by itself.

> [!NOTE]
> Hearthguard is still young. It has been tried on Bazzite, Fedora, Debian and Ubuntu. Use it at your own risk.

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

**Even easier:** steps 2 and 3 also work [with a code](#connect-a-pc-with-a-code), without a terminal and without a password on the main PC.

**What next?** Click a PC to see its page. [Set up the backup](#backup), and have a look at the [warnings](#warnings) now and then.

## Connect a PC with a code

1. **On the PC you want to manage,** start the small program `Hearthguard-Pair-x86_64` (about 7 MB, make it executable first) and choose "Continue".
   After your admin password it shows a code such as `ABCD-EFGH`. The AppImage can do the same: "Let this PC be managed", on the start page or in the settings.
2. **On your main PC,** choose "Connect PC with a code" in the group and enter it. Hearthguard looks for the other PC in your network by itself;
   if it does not find it, enter the address below the code as well.

<p align="center"><img src="docs/code-en.png" alt="Window with the code that is entered on the main PC" width="480"></p>

After that it is managed over SSH like every other PC, and nothing asks for a password. The small program has done its job then: nothing of it keeps running, you can delete it.

**What happens on that PC:** SSH is switched on (and let through by firewalld or ufw), and the SSH key of your main PC is stored for the admin account and for `root`, [as described below](#no-password-just-the-ssh-key).
Nothing is installed; only if the SSH server is missing on Fedora, Debian or Ubuntu, `openssh-server` is added. Bazzite brings it along. If you close
the window without connecting, SSH and the firewall go back to how they were.

**Why this is safe:**

- A code is valid for **one connection, 10 minutes and 5 attempts**. Port 47148 is only open while it is shown.
- **Both sides prove** to each other that they know the code, and the proof only fits that very connection. Somebody in between who passes everything on gets nowhere.
- The main PC also learns the **SSH host key** this way, so it does not have to trust the first contact blindly.
- Only public keys and the name of the account are transferred, no password.

The small program opens its windows with `kdialog` or `zenity`, which KDE and GNOME usually bring along; without them it shows the code in a terminal.

On the command line: `hearthguard show-code` there and `hearthguard pair GROUP CODE [ADDRESS]` here. A PC whose SSH server does not use port 22 has to be connected by hand.

## Managing the main PC itself

*Settings* → *Manage this PC*. It then appears in the list like the others, with programs, updates, services, Docker, user accounts and warnings.

- **Without SSH:** Hearthguard works directly on the PC. The SSH server does not have to run, and root gets no key.
- **Password:** With your password, updates and programs need none afterwards. Other programs in your account can then start such installations as well. For everything else that needs admin rights, Hearthguard asks once until it is closed.
- **What is missing:** the screen and the VPN for the home office. A second main PC does not get this entry; connect the PC there [with a code](#connect-a-pc-with-a-code).

**Light or dark:** *Settings* → *Appearance*. By default, Hearthguard looks like the desktop.

## A second main PC

A new main PC can take over everything from the current one and go on right away.

1. **On the new main PC,** choose "Take over from another main PC", on the empty start page or in the settings. It shows a code.
2. **On the current main PC,** switch on "Second main PC" in the settings and enter the code. Both PCs have to be in the same network.

**What is transferred:** groups, PCs, program profiles, VPN, the backup destinations with their logins and keys, the SSH host keys of the PCs and
the usage histories. The current main PC then stores the public key of the new one on all PCs. PCs that are off follow as soon as they answer
while Hearthguard is running; until then, the new one shows them as waiting.

**What is not transferred:** the private SSH key (each main PC has its own), admin passwords (Hearthguard never stores them), entries in `~/.ssh/config`
and PCs with the Hearthguard service, which obeys a single main PC. Hearthguard names the PCs concerned beforehand.

- **Make changes on one of the two only.** They are not kept in step. "Transfer again …" with a new code brings the other one up to date; what was changed
  there on transferred PCs, groups and profiles is replaced. What only that PC knows stays, and no key of a backup is ever overwritten.
  Its settings from before are in `~/.config/hearthguard/household-before-transfer.json`.
- **Deleting old backups** stays the job of the current main PC; on the new one it is off.
- **Switching it off again** takes the key of the second main PC back on all PCs and ends its open connections. It still knows the logins of the backup
  destinations: if it is lost or stolen, change those passwords as well.

The code works [as described above](#connect-a-pc-with-a-code), but the logins are only sent once the new PC has proved that it knows the code.
A code for one purpose never works for the other.

## Warnings

Once an hour Hearthguard checks every PC and shows what needs your attention:

| Warning | When it appears |
|---|---|
| Storage almost full | less than 10 % and less than 50 GB free |
| Security updates | they are waiting; you are notified after two days, because many PCs install them by themselves |
| System is old | on atomic systems such as Bazzite, which do not say what concerns security: over two weeks old and a newer version exists |
| Restart overdue | an installed update has been waiting for it for three days |
| Service crashed | with the command that shows the reason |
| No backup | no successful backup for three days |
| PC not seen | no answer for two weeks, on at least five days on which Hearthguard was running |

You are notified of every warning only once. "Ignore" hides it until the problem is solved. **Checks only happen while Hearthguard is
running** on your main PC; switch on "Start at login" in the settings for that.

## Backup

Every PC saves its home folders **by itself once a day**, also while your main PC is off. If the PC was off, it catches up on that. Only
changes are transferred, and everything is encrypted before it leaves the PC. The work is done by [restic](https://restic.net).

**Left out** are caches, the trash, installed Steam games, images of containers (not their volumes) and other drives.

### 1. Choose the destination

| Destination | Good to know |
|---|---|
| **Your own server or NAS** with [rest-server](https://github.com/restic/rest-server) | the safest: the PCs can add backups but never delete any |
| **Hetzner Storage Box** or any other server with SSH (**SFTP**) | outside your home, so also safe from fire and theft |
| **Nextcloud** | your own or one you rent |
| **S3 cloud storage** | Hetzner Object Storage, Backblaze B2, Wasabi, MinIO, Amazon … |

Several at once are possible, for example the NAS and a Storage Box.

> [!WARNING]
> With SFTP, Nextcloud and S3, malicious software that has full rights on a PC could also **delete the backups there**. Nobody can read them, though.
> Protect yourself with a second destination or with [snapshots of the Storage Box](#1-choose-the-destination).

<details>
<summary><b>Your own server or NAS: rest-server with Docker</b></summary>

```sh
docker run -d --name rest-server --restart unless-stopped -p 8000:8000 -v /path/for/backups:/data \
  -e OPTIONS="--append-only --private-repos" restic/rest-server
docker exec -it rest-server create_user hearthguard     # asks for a new password
```

The new user works after about half a minute.

- `--append-only`: the PCs can add backups, but **never delete any**. Malicious software that encrypts a PC cannot destroy its backups. Hearthguard checks this and warns you if the option is missing.
- `--private-repos`: a user only gets at the folder with their own name.

</details>

<details>
<summary><b>rest-server on Unraid</b></summary>

1. *Docker* → *Add Container*, name `rest-server`, repository `restic/rest-server`.
2. *Add another Path, Port, Variable …* three times:
   - Port: container port `8000`, host port `8000` (or another free one)
   - Path: container path `/data`, host path e.g. `/mnt/user/backups/hearthguard`
   - Variable: key `OPTIONS`, value `--append-only --private-repos`
3. *Apply*, then click the container's icon → *Console* and enter `create_user hearthguard`. It asks for a new password.

</details>

<details>
<summary><b>Hetzner Storage Box or another server with SFTP</b></summary>

1. In the Hetzner console, open the Storage Box and switch on *SSH support* and *External reachability*. For a server of your own, SSH is enough.
2. Best create a **sub-account** for Hearthguard with a folder of its own, so that the PCs cannot get at anything else there.
3. In Hearthguard: address `u12345.your-storagebox.de`, user and password as shown by Hetzner. The port of a Storage Box (23) is filled in by itself; for other servers use `SERVER:PORT` if it is not 22.

If you leave the password empty, Hearthguard creates an SSH key and shows the line that belongs into `.ssh/authorized_keys` on the server.
The folder starts in the home folder of the user; with a `/` in front it starts at the very top.

**Recommended: snapshots of the Storage Box.** A snapshot keeps the whole box as it is. The PCs cannot delete it, so your backups survive even if malicious
software deletes them. In Hearthguard: *Settings* → *Backup destinations* → click the box → *Snapshots of the Storage Box …*. There you make one by hand or
switch on *One every day*; Hetzner then makes it by itself, even while your main PC is off, and keeps the last ones (up to 10).

- You need an **API token**: Hetzner console → project with the Storage Box → *Security* → *API tokens* → *Generate*, with *Read & Write*.
- The token is stored only on your main PC, never on the managed PCs. It is valid for everything in that project, so give the box a project of its own.
- Snapshots need space on the box. To go back to one, use the Hetzner console; everything saved after it is lost then.

</details>

<details>
<summary><b>Nextcloud</b></summary>

1. In Nextcloud: *Settings* → *Security* → *Create new app password*. Best use a **separate Nextcloud user**, because the app password gives access to all of its files.
2. In Hearthguard: address `https://cloud.example.org`, the user and the app password shown there.

**If a PC syncs this Nextcloud**, take the folder `hearthguard` out of the sync there, otherwise that PC downloads all backups. The connection is made by
[rclone](https://rclone.org), which Hearthguard installs by itself.

</details>

<details>
<summary><b>S3 cloud storage</b></summary>

Create a bucket and an access key at the provider. In Hearthguard: the address of the provider (e.g. `https://fsn1.your-objectstorage.com`), the bucket,
optionally with a folder (`BUCKET/FOLDER`), and both parts of the key.

</details>

### 2. Switch it on in Hearthguard

- **One PC:** page of the PC → *Backup* → *Back up to …* → *New: …*
- **A whole group:** page of the group → *Back up all*

Enter the address (for rest-server `http://SERVER:8000`), the user and the password. The first backup starts right away and may take a while.

**Backups with a name:** click the destination on the *Backup* page → *Back up now with a name …*, for example "before the move". You find it again under that name when restoring.

**Progress:** while a backup is running, the page shows a bar with the GB and the time left. It may jump at first, because the files are still being counted. Afterwards you see how much of it was new.

**Choose what is saved:** click the destination on the *Backup* page → *Choose what is saved …*. There you choose accounts, folders such as *Videos*, Steam games, folders of the system such as `/etc` and `/srv`,
Docker volumes and any folders of your own, with their sizes. Without a choice all home folders are saved, on a server without other accounts that of root.

- Disks that are mounted in a chosen folder are saved as well. If one is missing later, the *Backup* page says so. Please add btrfs subvolumes in there one by one.
- *Pause containers* first saves everything while it is running, and then once more what changed, while the containers with data in the chosen folders stand still, for ten minutes at most. That keeps databases intact. It makes two backups, the newer one is the better one.
- Folders outside of the home folders come back with *Restore files …* → account *Other folders*. They are put into the home folder of root, nothing is overwritten.

### 3. Keep the recovery data

> [!IMPORTANT]
> *Settings* → *Backup destinations* → click the destination → *Show recovery data*. Put that into your password manager.
> If your main PC breaks, **nobody can read the backups without these keys**.

### Getting files back

Page of the PC → *Backup* → *Restore files …*: choose the backup, the account, and one file or folder, or everything. The files come
into a **new folder** in the home folder, nothing is overwritten. This also works on another PC, for example a new one with the same account name.
Try it once, before you need it.

<details>
<summary><b>Without Hearthguard, with restic alone</b></summary>

With the values from the recovery data: Backups of the whole PC have the tag `hearthguard-system`; it is best to use an ID from the list instead of `latest`.

```sh
export RESTIC_PASSWORD='KEY'
restic -r REPOSITORY snapshots
restic -r REPOSITORY restore latest --target ./restored
```

- **rest-server:** put the password into the address: `rest:http://hearthguard:PASSWORD@SERVER:8000/…`. Special characters have to be written as in web addresses (`@` as `%40`).
- **SFTP:** restic asks for the password. With an SSH key, store it as a file and enter it for this server in `~/.ssh/config`.
- **S3:** `export AWS_ACCESS_KEY_ID=… AWS_SECRET_ACCESS_KEY=…` first.
- **Nextcloud:** set up a WebDAV connection called `HG` with `rclone config` first (address `https://cloud.example.org/remote.php/dav/files/USER/`).

</details>

### Delete old backups (rest-server)

Without this, the server keeps every backup. Once it is set up, these stay: **everything of the last 7 days**, then the last backup of each week for **4 weeks** and of each month
for **6 months**, and **all backups with a name**. The backups of the whole PC count separately.

The PCs still cannot delete anything. That takes a **second rest-server** for the same folder, whose password only your main PC knows:

```sh
docker run -d --name rest-server-delete --restart unless-stopped -p 8001:8000 -v /path/for/backups:/data \
  -e PASSWORD_FILE=/data/.htpasswd-delete -e OPTIONS="--private-repos" restic/rest-server
docker exec -it rest-server-delete create_user hearthguard     # same user, but a DIFFERENT password
```

On Unraid, add a second container like the first one: a free host port, the **same** host path, `OPTIONS` with only `--private-repos`, and one more variable
`PASSWORD_FILE` with the value `/data/.htpasswd-delete`. Then `create_user hearthguard` in the console of this container.

Then in Hearthguard: *Settings* → *Backup destinations* → click the destination → *Delete old backups …*. Enter the address of the second server and its password.
Hearthguard first **shows what would be deleted** and asks. After that it happens every week while Hearthguard is running on your main PC.

<p align="center"><img src="docs/clean-en.png" alt="List of the old backups that would be deleted, for each PC" width="540"></p>

- Hearthguard refuses a login that the PCs could use as well.
- Backups that malicious software adds with an old date do not push out the real ones: what counts is when your main PC first saw a backup.
- Still, whoever controls a PC for months fills its backups with their own data. Make a backup with a name now and then, those are never deleted.
- With SFTP, Nextcloud and S3, Hearthguard does not delete old backups yet.

### Back up a whole PC and bring it back

Page of the PC → *Backup* → click the destination → *Save the whole PC as well …*. In addition to the home folders, the system, programs and settings are then
saved every day. Each backup is a state outside of the PC that it can return to, also on a new disk.

**Bringing it back**

1. Start the PC from a USB stick with Ubuntu ("Try Ubuntu"; a VM from the ISO) and connect it to the network.
2. Enter `sudo apt update; sudo apt install -y openssh-server; sudo passwd $USER; hostname -I` in a terminal there. This allows access over SSH and shows the address.
3. On the main PC: *Settings* → *Backup destinations* → *Bring back a whole PC …*, choose the state and the disk, and type the name of the PC.

> [!WARNING]
> The chosen disk is **erased completely**.

- **Works so far with** Debian, Ubuntu and relatives that start with UEFI and use the file system ext4. With encrypted disks, LVM, RAID, several systems on one disk or Bazzite, Hearthguard refuses and says why.
- A smaller disk is enough if the data fits; a bigger one is used completely.
- The backup is made while the PC is running. Databases that are writing at that moment should have an export of their own as well.
- Data on other disks is not included; Hearthguard shows which folders that affects.
- Left out are caches, trash folders and installed Steam games.

**Limits so far:** with `http://` the server's password
crosses the network unencrypted; outside your own network use `https://`.

## System snapshots

Page of a PC → *System snapshots*. A snapshot keeps the system as it is: programs, their settings and data outside the home folders. If an update goes wrong,
*Go back to it …* restarts the PC with the old state. The home folders stay as they are, and the present state is kept as a snapshot as well, so you can also return.

- **By hand**, with a name if you like, or automatically **before every update** that Hearthguard installs (the last 5 are kept).
- **Only with the file system btrfs**, the default on Fedora. Debian and Ubuntu normally use ext4, where it does not work; Hearthguard then says so.
- **Bazzite and other atomic systems** keep the previous version by themselves: `rpm-ostree rollback` in the console, then restart.
- Going back is refused if the PC would not start properly afterwards (no matching kernel left) or if data would be lost (Docker with btrfs, virtual machines).
- Data outside the home folders, e.g. of databases, goes back as well, and so does a backup set up in Hearthguard after the snapshot: switch it on again.
- User accounts, passwords and locks stay as they are now, so nobody who was locked out gets back in.
- A snapshot is on the same disk. **It does not replace a backup.**

## Remote screen

Open a PC and choose *See and control the screen*. Whoever sits there is asked; only after *Allow* do you see the picture and can use keyboard and mouse. Nothing has to be prepared on that PC.

- **Never in secret:** A red bar stays at the top of the screen there as long as you are connected. *End* on it ends the connection at once, and so does closing it in any other way.
- **Nobody logged in:** Then nobody can agree, so you do not get in. In the settings of a PC you can allow it for this case, for example to log in there. If you log in there yourself through the open screen, the picture simply comes back, with the red bar. If somebody else logs in, it stops until they agree.
- **Little delay:** The picture comes straight from the graphics card and is sent as H.264 video through the existing SSH connection, also through the VPN.
- **What it cannot do:** BIOS, boot menu and the password of an encrypted disk come before Linux and need a hardware KVM. It works with AMD, Intel and NVIDIA (with the kernel mode setting of the driver, which is the default today) on 64-bit PCs, and needs a desktop with X11 or Xwayland (KDE, GNOME and most others). There is no sound.
- **What stays there:** two small programs in `/var/lib/hearthguard-screen`, which only run while you are connected. The system log records who was connected (`journalctl -t hearthguard-screen`).

## VPN for the home office

With this, Hearthguard also manages PCs that are not in your network. They connect by themselves to one of your PCs that is always on (the *server*), and Hearthguard reaches them through it. It uses WireGuard, which is installed if it is missing.

1. Connect the PC that is to be the server. Then *Settings* → *Set up VPN …*: enter the server and the address of your network on the internet (a fixed IP or DynDNS).
2. In your router, forward the UDP port shown (51830) to the server. Hearthguard cannot do that for you.
3. Switch on *Home office* for each PC that leaves, while it is still in your network.

Good to know:

- **Only for managing:** These PCs get no access to your network, to the server or to each other. Their other internet traffic does not go through the VPN. Backups to a NAS in your network therefore only continue once the PC is back.
- Every PC makes its private key itself, and the key never leaves it. Nothing has to be changed on the router in the home office.
- **Lost a PC?** Switch *Home office* off: the server no longer lets it in, even if the PC itself cannot be reached.
- The server needs a public address. With a connection without an IPv4 address of its own (DS-Lite), it only works over IPv6.
- **Your router already has a WireGuard VPN** (UniFi, FRITZ!Box …)? Then you need neither a server nor a port forwarding. Under *Settings* → *Set up VPN …* choose *On my router* and enter its address once. For every PC, create a client of its own in the router, download its file (`.conf`), switch on *Home office* for the PC in Hearthguard and choose that file. The VPN then stays on, but only for managing: what else the PC does on the internet does not go through it, and it does not get in the way in your own network either. What the PC may reach is up to the rules of your router. The file contains the private key of the PC; Hearthguard does not keep it and offers to delete it afterwards.
- Command line: `hearthguard vpn-server DEVICE ADDRESS [PORT]`, `vpn-router ADDRESS[:PORT]`, `vpn-on DEVICE [FILE]`, `vpn-off DEVICE`, `vpn`, `vpn-end yes`.

## Services and Docker

*Services* on the page of a PC shows what runs in the background, crashed services first. You can restart, stop and start them, switch them off for good and read their log. System services are hidden until you untick the box. SSH, the network, logging in and Hearthguard's own services cannot be changed from here: without them, nobody might get to the PC any more.

*Docker* only appears where it is installed. The containers are grouped by their Compose project and can be restarted, stopped, started and updated, one by one, by project or all at once.

- **Search for updates** asks the registries from this PC and downloads nothing. Images from registries with a login or in your own network cannot be checked; to update them, root has to be logged in to the registry on that PC.
- **Update** fetches the newest image and makes the container again from its Compose file. What it stored in volumes or folders of the PC stays, everything else in it is lost; Hearthguard names containers without any storage first. Some programs convert their data then and cannot go back, so please make a backup first. The old images stay on the PC.
- Hearthguard first compares the Compose file with the running container. If they no longer match, it asks before it applies the file.
- Containers started without Compose, built on the PC itself, stopped, or running several times cannot be updated from here.
- Containers that use the network of another one are restarted together with it.
- Command line: `hearthguard services DEVICE [all]`, `service DEVICE restart|stop|start|enable|disable|log NAME`, `docker DEVICE [updates]`, `docker DEVICE restart|stop|start|update|log NAME|PROJECT|all`.

## User accounts

Page of a PC → *User accounts*. Hearthguard shows who has an account there, who is an administrator, logged in or locked.

- **New account:** a safe password is already filled in. It is shown once more to pass it on; Hearthguard does not keep it.
- **Lock:** the person is logged out right away, unsaved work is lost. It also applies to SSH keys. The files stay.
- **New password**, if you like with the duty to change it at the next login.

The account Hearthguard logs in with and the last administrator who can still log in cannot be locked. Accounts that are managed
centrally (LDAP, domain) are not included, and accounts cannot be deleted yet.

## Groups and program profiles

<p align="center"><img src="docs/group-en.png" alt="Page of a group with actions for all of its PCs" width="640"></p>

**All PCs at once:** the page of a group has "Update all", "Back up all", "Restart all" and "Shut down all", the page of a program has "On all
PCs". A window shows the result of each PC; one that does not answer does not hold up the others.

**Program profiles:** a list of programs that all PCs of a group should have. "Office standard", "Working from home", "Learning" and "Creative"
are there from the start and can be changed. Hearthguard shows what is missing on each PC and installs it; new PCs of the group can
get it right when you connect them. Nothing is ever removed because of a profile.

## Passwords and security

- **Looking needs no password:** overview, load, the program list and the search for updates.
- **Neither does anything else**, once a PC was connected with a code or its password: the SSH key is enough ([how this works](#no-password-just-the-ssh-key)).
- **Your main PC is the key:** whoever can use your account there can log in to the managed PCs.

## No password, just the SSH key

**First contact:** if you connect a PC with its password instead of a code, Hearthguard first shows the fingerprint of its SSH key.
Compare it with the one on that PC (the command for it is shown as well). Only then is the password sent, so no other device can get hold of it.

The admin account's password is needed once per PC, normally when connecting it ([with a code](#connect-a-pc-with-a-code) you enter it on that PC). With it, Hearthguard stores the SSH key of
your main PC for `root` as well, so the rights belong to the key, not to the admin account. The password is never saved.
**This also means:** whoever has your key has full rights on all managed PCs.

If the SSH server of a PC does not let `root` log in with a key, Hearthguard uses a sudo rule there instead that allows exactly
one helper program (`/etc/hearthguard-update`), which only installs updates and programs from the sources set up there,
plus restarting and shutting down. Everything else keeps asking for the password on that PC. Removing a PC without the Hearthguard service undoes both. By hand, run this on that PC:
`sudo sh -c 'rm -f /etc/hearthguard-update /etc/sudoers.d/zz-hearthguard-update-*; sed -i /hearthguard-root/d /root/.ssh/authorized_keys'`.

### The key

Hearthguard has an SSH key of its own: `~/.ssh/hearthguard_ed25519`. At the first start, the app asks once whether to create it; otherwise it is made when the first PC is connected.
Your other keys stay as they are and are not handed out. It has no passphrase, because Hearthguard also works in the background. Under *Settings* → *SSH key*:

- **Copy public key:** to enter it by hand, e.g. in the web interface of a server. Then leave the password empty in "Connect PC (SSH)".
- **Give the key to PCs …:** for PCs that were connected before this was added. They still know your usual key (e.g. `id_ed25519`), which is used to bring the new one there.
  The old one stays valid until you delete its line in `~/.ssh/authorized_keys` and `/root/.ssh/authorized_keys` on that PC.

With six or more keys in your SSH agent, Hearthguard only offers its own key, the usual ones and those named in `~/.ssh/config`; otherwise the PC could end the login before it gets to the right one.
If a PC only accepts a key from the agent, name it there with `IdentityFile`.

### With your own sudo rule

If you would rather not enter a password in Hearthguard at all, add the rule yourself (Debian, Ubuntu). It is the same one that
[Kleeblatt](https://github.com/mordu646/kleeblatt) uses; if you already have it there, that one is enough. On the PC, run
`sudo visudo -f /etc/sudoers.d/hearthguard` and add, replacing `USER`:

```
USER ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot
```

Store your SSH key there (`ssh-copy-id -i ~/.ssh/hearthguard_ed25519.pub USER@PC`) and leave the password empty in "Connect PC (SSH)". Hearthguard notices the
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
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o dist/Hearthguard-Pair-x86_64 ./cmd/hearthguard-pair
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
can install: Flatpaks, on Debian, Ubuntu, Fedora and relatives (Rocky, AlmaLinux) also the packages of the distribution, plus snaps. *Updates* finds and installs
updates, *Settings* changes the name, address, admin account and group. The program catalog comes from the managed
PC itself; only preview pictures and the icons of snaps are loaded from the internet (Flathub, Ubuntu, Debian,
Snap Store) by the main PC when you look at them. There the search also finds packages
without a catalog entry, such as `htop` or `nginx` – even on a server without a software center. A package that others need is not removed, nor is anything the PC needs to
start and stay reachable (kernel, boot loader, network, `openssh-server`, `sudo`).

**Servers:** if a PC has no catalog, *Programs* shows a small selection *For servers* with explanations, such as web servers, databases and
backup. *Docker* can be installed there with one click, including Docker Compose (Fedora, Debian, Ubuntu). Note: ports that a container
opens can often be reached from the internet even if a firewall on the PC blocks them.

**Files of your own:** *Own file …* sends a `.rpm`, `.deb` or `.flatpak` from this PC and installs it there. Before that, Hearthguard shows what the
file says about itself and whether a source that PC trusts has signed it. A package gets full rights: please only install it if you trust its source.

**Load over time:** on the page of a PC, small graphs show CPU, memory, network, graphics card and storage over 10 minutes,
24 hours, 7 or 30 days. The main PC stores the values (`~/.config/hearthguard/history`) while Hearthguard runs there;
a gap means that nothing was measured.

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
hearthguard key                          # show the public SSH key, created the first time
hearthguard share-key all                # store it on the PCs, also for root: then nothing needs a password
hearthguard root-command                 # or show the command for that, to enter on the PC itself
hearthguard takeover-code                # on a new main PC: show a code to take over everything
hearthguard handover ABCD-EFGH           # on the current one: transfer it; also main-pcs, main-pc-remove NAME
hearthguard show-code                  # on the PC to be managed: show a code
hearthguard pair Accounting ABCD-EFGH  # on the main PC: connect the PC that shows it
hearthguard status                       # sync and show everything
hearthguard shutdown office-pc 15 | restart office-pc 15 | cancel-shutdown office-pc
hearthguard console office-pc            # SSH console

hearthguard update-group Accounting      # also restart-group GROUP [MINUTES], install-group GROUP PROGRAM-ID
hearthguard profiles                     # also group-profile GROUP PROFILE, check-group GROUP, complete-group GROUP
hearthguard warnings                     # check all PCs now
hearthguard accounts office-pc           # also account-new, account-lock, account-unlock, account-password
hearthguard backup-target NAS http://192.168.1.10:8000 hearthguard   # add a destination
hearthguard backup-on office-pc NAS      # back up daily; "backup office-pc" shows how it is going
hearthguard backup-target Box u12345.your-storagebox.de u12345 sftp hearthguard   # also nextcloud, s3
hearthguard system-snapshots office-pc   # also system-snapshot DEVICE [NAME], system-back DEVICE ID
hearthguard box-snapshots Box            # also box-token Box, box-snapshot Box NAME
hearthguard backup-now office-pc NAS before the move   # with a name
hearthguard restore office-pc NAS latest anna Documents/Letter.odt   # get back one file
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
screen/build.sh           # the picture part of the remote screen (in a container, needs podman)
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

Thanks to [FamilyTux](https://github.com/mordu646/familytux) by mordu646 (GPL-3.0) for the ideas behind updates and programs over SSH and connecting with a code.

Thanks to [Kleeblatt](https://github.com/mordu646/kleeblatt) – a small server manager for Debian
over SSH – for the inspiration.

## License

GPL-3.0, see [LICENSE](LICENSE).
