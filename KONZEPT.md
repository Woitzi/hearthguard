# Hearthguard – Linux-PCs verwalten (Konzept)

[English](CONCEPT.md) · **Deutsch**

Stand: 28.12.2026 · Markierung: **[fest]** = entschieden, **[Vorschlag]** = noch zu bestätigen.

> **Seit dem 28.12.** steht das Verwalten von PCs über SSH im Mittelpunkt, ohne dort etwas zu installieren (siehe
> [README](README.de.md)). Bildschirmzeit und Dienst sind pausiert; die Teile darüber unten beschreiben weiterhin ihren Aufbau.

## Ziel

Ein Eltern-PC verwaltet mehrere Kinder-PCs zentral: Zeitlimits, Altersfreigaben,
Fernsteuerung, Installationssperre. **[fest]**

- Zuerst Bazzite, danach Fedora und alle anderen Linux-Distributionen. **[fest]**
- Öffentliches Git-Repo (Open Source). **[fest]** Lizenz: GPL-3.0. **[fest]**
- Ehrliche Grenze: Schutz gegen Kinder, nicht gegen Profis mit physischem Zugriff und Zeit.

## Zuhause und Büro **[fest, 27.12.]**

Hearthguard verwaltet Linux-PCs allgemein; der Kinderschutz ist eine von zwei Arten. Beim Anlegen wird gefragt:

- **Zuhause:** ein Kind mit Zeitlimits, erlaubten Uhrzeiten und Spielzeiten (alles Weitere unten).
- **Büro:** eine Gruppe von PCs. Keine Zeitregeln, und Nutzungszeiten werden **gar nicht erst erfasst** – nicht nur
  ausgeblendet, denn die Überwachung von Beschäftigten ist rechtlich heikel. Abriegeln, Ausschalten, Konsole,
  Auslastung und Übersicht bleiben.

Feste Sicherheitsregeln für beide, eine Folge der blockierten PCs mit 0.5.0/0.6.0:

1. Ein Administrator wird nie gesperrt oder abgemeldet.
2. Die Einrichtung ändert nichts, wenn sich danach kein anderes Admin-Konto am PC anmelden könnte.
3. Der Not-Aus hebt alles auf – aus der Ferne oder direkt am PC, ohne Netzwerk und ohne funktionierenden Agenten.

Nächste Schritte **[fest, 28.12.]**: PCs über SSH ohne den Dienst, den nur noch Zeitregeln brauchen ✔; Updates und Flatpak-Programme aus der Ferne ✔; Koppeln per Code ✔ (`internal/pair`: TLS 1.3, beide Seiten beweisen den Code für diese Verbindung, danach nur SSH-Schlüssel); Programme über apt und Snaps ✔ (die Suche findet alle Pakete, auch ohne Katalog); Programme über dnf ✔; Sperren und Abriegeln ohne Dienst.

### Büro verwalten **[fest, 28.12.]**, in dieser Reihenfolge
1. **Gruppenaktionen** ✔: Updates, Programme und Neustart für alle PCs einer Gruppe, mit einem Ergebnis je PC. Ein PC, der nicht antwortet, hält die anderen nicht auf.
2. **Programmprofile** ✔: eine benannte Programmliste je Gruppe (z. B. „Büro-Standard“); Hearthguard zeigt je PC, was fehlt, und installiert es. Es entfernt nichts von selbst.
3. **Warnungen** ✔: Speicherplatz fast voll, Sicherheitsupdates offen, Neustart überfällig, Dienst abgestürzt, PC lange nicht gesehen.
4. **Benutzerkonten** ✔: anlegen, sperren, Passwort zurücksetzen. Das Konto, mit dem Hearthguard sich anmeldet, und das letzte Admin-Konto lassen sich nicht sperren.
5. **Backup mit Status:** die Benutzerordner sichern, dazu letzte erfolgreiche Sicherung, Größe und Fehler je PC; Warnung, wenn sie zu alt ist. Ziel je Gruppe wählbar: eigenes NAS/Server oder Cloud, auch beides zugleich **[fest]**. **[Vorschlag]** restic (verschlüsselt, speichert nur Änderungen) **[fertig]** zu einem Server oder NAS mit rest-server, wo die PCs nichts löschen können; auch zu SFTP (z. B. der Hetzner Storage Box), Nextcloud und S3 **[fertig]**, wo sie es können; Sicherungen mit Namen **[fertig]**; Fortschrittsbalken und Auswahl, was gesichert wird **[fertig]**; Snapshots der Storage Box, die die PCs nicht löschen können **[fertig]**. System-Snapshots am PC (btrfs), auch vor Updates, samt Zurückkehren **[fertig]**. Alte Sicherungen auf einem rest-server löschen, mit einem Zugang, den nur der Haupt-PC hat **[erledigt]**. Fertig ist es erst, wenn auch das Wiederherstellen getestet ist.

### VPN fürs Homeoffice **[fertig 29.12.]**
WireGuard in Sternform: Ein verwalteter PC, der immer läuft, ist der Server, die anderen wählen sich dort ein. Der Haupt-PC ist nicht im VPN, seine SSH-Verbindungen gehen über den Server (`ProxyCommand`). Nur zum Verwalten: Eigene nftables-Regeln am Server verhindern, dass jemand aus dem VPN den Server, das Netz dahinter oder andere erreicht, auch wenn dort z. B. Docker das Weiterleiten eingeschaltet hat. Hearthguard probiert zuerst den Weg, der zuletzt ging, dann den anderen. In VMs mit Debian 13, Ubuntu 26.04 und Fedora 45 getestet, samt Neustart. Offen: PCs koppeln, die schon im Homeoffice stehen; Zugriff auf Dateien im Büro.

**VPN des Routers [fertig 29.12.]:** Statt des Servers kann ein PC einen WireGuard-Client des Routers nutzen (UniFi, FRITZ!Box), eingerichtet aus dessen `.conf`. Nur Pakete von der VPN-Adresse gehen in den Tunnel (eigene Routing-Tabelle, `ip rule from`), deshalb kann er überall an bleiben. SSH geht dann direkt an die VPN-Adresse. Server ist entweder der Router oder ein PC, nie beides; seine Adresse wird einmal gespeichert. Der private Schlüssel kommt hier vom Router; er wird weitergegeben, nicht gespeichert.

### Dienste und Docker **[fertig 29.12.]**
Zwei Seiten je PC. Die Dienste kommen von systemd; was uns aussperren würde (SSH, Netzwerk, Anmeldung, eigene Dienste), lehnt der PC selbst ab, unter dem echten Namen des Dienstes. Docker wird als root mit seinem eigenen Befehl gesteuert. Aktualisiert wird nur über Docker Compose und nur, wenn die Prüfsumme der Datei zur Markierung des laufenden Containers passt: Sonst könnte ein `$HOME` oder eine geänderte Datei ihn mit leeren Ordnern starten. Ob ein Abbild neuer ist, fragt der Haupt-PC selbst (Prüfsumme aus der Registry), dafür wird nichts heruntergeladen. Podman wird nicht unterstützt.

### Bildschirm aus der Ferne (KVM) **[fertig 29.12.]**
Den Bildschirm eines PCs sehen und bedienen, mit so wenig Verzögerung wie möglich.
- **Feste Regeln:** nur wenn die Person am PC zustimmt, und mit sichtbarer Leiste, solange es dauert; ohne Leiste kein Bild. Ausnahme je PC, ab Werk aus: ohne Frage, solange niemand angemeldet ist; wer sich anmeldet, wird gefragt, außer die Anmeldung kam vom Haupt-PC selbst (Enter oder Klick von dort höchstens 15 s, bevor die Sitzung da war); die Leiste erscheint auch dann.
- **Aufbau:** `hearthguard-screen` (Go) läuft dort als root nur während der Verbindung, gestartet über SSH. Es fragt, zeigt die Leiste (X11/Xwayland, dazu eine Benachrichtigung), prüft jede Sekunde, wer angemeldet ist, und legt eine virtuelle Tastatur und Maus an (uinput). `hearthguard-video` (C) liest das Bild über DRM/KMS, lässt es die Grafikkarte umrechnen (EGL) und komprimiert es mit x264; höchstens drei Bilder sind unterwegs, damit sich auf langsamen Leitungen nichts staut. Der Haupt-PC entpackt mit FFmpeg in gemeinsamen Speicher.
- **Gemessen:** 2560×1440 auf AMD und NVIDIA rund 4 ms für Lesen und Komprimieren; Taste bis Bild rund 40 ms in einer virtuellen Maschine.
- **Später:** Ton, Zwischenablage, gedrehte Monitore.
- **Grenze:** BIOS, Bootmenü und das Passwort einer verschlüsselten Platte brauchen Hardware (z. B. JetKVM, PiKVM). Geplant ist je PC ein Feld, das deren Seite öffnet.

### Haupt-PC selbst verwalten, Darstellung **[fertig 01.01.]**
- **Haupt-PC:** dieselben Skripte wie bei den anderen, aber direkt mit `sh` statt über SSH (internal/remote/local.go). Verworfen: SSH mit sich selbst, denn der Schlüssel hat keine Passphrase; läge er bei root, könnte jedes Programm im Konto sofort root werden. Der Eintrag geht nicht an einen zweiten Haupt-PC.
- **Darstellung:** Automatisch, Hell oder Dunkel. Automatisch fragt das Portal des Desktops, weil Qt unter GNOME immer helle Farben meldet.

### Noch offen (Stand 29.12.)

**Bauen**
- Alte Sicherungen auch bei SFTP, Nextcloud und S3 löschen
- **[erledigt 29.12.]** Alte Sicherungen auf einem rest-server löschen, mit einem eigenen Zugang, den nur der Haupt-PC kennt
- Programme über dnf (Fedora) suchen, installieren und entfernen
- Benutzerkonten löschen; ein Konto für eine ganze Gruppe anlegen
- **[fertig 31.12.]** Zweiter Haupt-PC übernimmt per Code alles vom ersten. Offen: laufender Abgleich zwischen beiden
- Befehl für „Snapshot vor jedem Update“ (bisher nur in der App)
- **[fertig 29.12.]** Ganzen PC sichern und aus einem Live-System zurückspielen (ext4, UEFI). In VMs mit Debian 13 und Ubuntu 26.04 getestet. Offen: Fedora/Bazzite (btrfs), verschlüsselte Platten, PCs ohne UEFI

**An echten Geräten prüfen**
- Snapshots einer echten Hetzner Storage Box (bisher nur gegen eine nachgestellte Schnittstelle getestet)
- System-Snapshots außerhalb einer virtuellen Maschine
- Systemupdate mit Fortschrittsanzeige auf Bazzite
- PC per Code verbinden, mit dem Passwortfenster von KDE und GNOME, auf Bazzite

## Funktionen

### Grundwünsche **[fest]**
1. **Systemdateien schützen** – Kind kann nichts am System schreiben/ändern.
2. **Spiele nach Altersfreigabe** – nur freigegebene Altersstufen (z. B. USK 12/16/18) erlaubt, **alles andere gesperrt** (Positivliste).
3. **Vom Haupt-PC ausschalten** – sofort oder per **Timer** („in 30 min aus“).
4. **Installationen sperren**.

### Aus dem ersten Vorschlag **[fest, übernommen]**
5. Tageslimit + Sperrzeiten (Schlafenszeit) pro Kind, Warnung vor Ablauf.
6. Spielzeit pro Spiel/Tag im Dashboard.
7. Fernknöpfe: „+30 Minuten“, „Jetzt sperren“.
8. Später: Webfilter über DNS, Ansicht/Steuerung vom Handy.

### Ergänzungen **[Vorschlag]**
9. **Freigabe-Anfrage:** Kind will ein gesperrtes Spiel → Anfrage landet im Dashboard → Eltern erlauben/ablehnen.
10. **Manipulations-Alarm:** Gerät meldet sich nicht mehr / Agent gestoppt → Warnung an Eltern.
11. **Einrichtungs-Assistent** für das Kinderkonto (macht Punkte 1 + 4 automatisch, siehe unten).

> Hinweis: Bei Spielen heißt es **USK** (FSK ist für Filme). International zusätzlich PEGI/ESRB.

## Aufbau **[fest, 26.12.: Desktop-App + SSH, kein Server]**

```
Eltern-PC: Hearthguard-App (Qt)              Kinder-PC 1..n
┌────────────────────────────────┐   SSH    ┌───────────────────────────────────┐
│ Regeln, +Zeit, Sperren,        │ ───────► │ root: „hearthguard-agent ssh“     │
│ Ausschalten, Spielzeit         │ ◄─────── │  (erzwungener Befehl) → Socket →  │
│ Kern: internal/parent          │          │ hearthguard-agent (root-Dienst)   │
└────────────────────────────────┘          └───────────────────────────────────┘
```

| Teil | Aufgabe |
|---|---|
| **Eltern-App** | Qt-Desktop-App mit Kontrollleisten-Symbol **[fest]**; daneben das Kommandozeilen-Programm `hearthguard`. Beide nutzen den Kern `internal/parent` und die Texte aus `internal/view` (Haushalt in `~/.config/hearthguard/household.json`). |
| **Agent** (root) | Regeln lokal speichern, Zeit zählen, Spiele erkennen, sperren, ausschalten. **Schutz wirkt auch, wenn der Eltern-PC aus ist** **[fest]**. |
| **Sitzungs-Helfer** (später, läuft als Kind) | Nur Anzeige: Restzeit, Warnungen, „Anfrage stellen“. Darf nichts entscheiden. |

- **Steuerung per SSH** mit dem normalen `ssh` des Eltern-PCs (Schlüssel, known_hosts wie im Terminal).
- **Sicherheit (wichtig, weil der Agent root ist):** Der Eltern-Schlüssel steht in `/root/.ssh/authorized_keys` mit `command="… ssh",restrict` – er kann **nur** Hearthguard-Befehle schicken, keine Shell. `PermitRootLogin forced-commands-only`. Der Agent ignoriert unbekannte JSON-Felder; der Socket ist nur für root.
- **Befehle sind Gesamtstände** (Regeln, Zusatzzeit je Tag, Sperrtag, Stände der anderen Geräte) – doppelt gesendet schadet nicht.
- **Uhrzeit** vom Eltern-PC, im laufenden System über die Laufzeit seit Start fortgeschrieben.
- **Mehrere PCs pro Kind:** jeder Agent kennt die Stände der anderen Geräte und rechnet mit der Summe. Die Eltern-App verteilt sie beim Abgleich, und die Agenten gleichen sich zusätzlich alle 30 Sekunden direkt ab (UDP 47474, an die bekannten Adressen und per Rundruf, signiert mit einem Schlüssel je Kind) – so stimmt es auch bei ausgeschaltetem Eltern-PC. Pro Gerät und Tag zählt immer der höchste gemeldete Stand; alte oder wiederholte Nachrichten schaden daher nicht.
- **Sprache:** Go **[fest]**; Qt über miqt.

## Umsetzung der Kernfunktionen

### 1 + 4: Systemschutz & Installationssperre **[Vorschlag]**
Unter Linux darf ein normaler Benutzer ohnehin keine Systemdateien ändern. Die echten Lücken sind:

| Lücke | Gegenmittel |
|---|---|
| Kind ist Admin (Gruppe `wheel`/`sudo`) – Bazzite/Fedora-Standard für den ersten Benutzer | Eigenes Kinderkonto ohne Admin-Gruppe; Autologin (Gaming Mode) auf dieses Konto |
| polkit-Aktionen (Flatpak-, rpm-ostree-, PackageKit-Installation, Systemeinstellungen) | `/etc/polkit-1/rules.d/00-hearthguard.rules`: Freigabeliste fürs Kinderkonto (Ausschalten, WLAN, USB-Sticks, Ton, Energie) – Installieren, Systemeinstellungen und Admin-Programme brauchen ein Admin-Passwort, alles andere „nein“; wird beim Entfernen gelöscht |
| `flatpak install --user` braucht **keinen** Admin | Bazzite hat die malcontent-Schnittstelle nicht → Installieren geht, aber der Agent beendet Programme aus Benutzer-Installationen (erkannt an `.flatpak-info`, `app-path` im Home-Ordner) |
| AppImages, entpackte Programme, `distrobox`/`podman` im Home-Ordner | Offen. Der erste Versuch (Programmstart-Sperre, siehe unten) wurde entfernt. `noexec` auf /home geht nicht, weil Steam-Spiele im Home liegen. |
| GRUB-Menü: Startparameter ändern → root-Shell | GRUB-Passwort setzen |
| Vom USB-Stick booten | BIOS-Passwort + USB-Boot aus (nur Anleitung, nicht automatisierbar) |
| Agent-Dateien manipulieren | Liegen root-eigen in `/etc` bzw. `/var`; zusätzlich Manipulations-Alarm |

Bazzite/Fedora Atomic: `/usr` ist ohnehin schreibgeschützt; Agent liegt in `/usr/local` (= `/var/usrlocal`) + Unit in `/etc/systemd/system/` → übersteht Updates und auch das Booten eines älteren Systemstands.

### 2c: Programmstart-Sperre **[in 0.7.0 entfernt]**
**Idee:** Das Kind darf nur Programme starten, die es **nicht selbst verändern kann**. Heruntergeladenes, Entpacktes oder auf einen USB-Stick Kopiertes wäre gesperrt, bis die Eltern es erlauben. Der Agent nutzte dafür die Linux-Funktion **fanotify** (`FAN_OPEN_EXEC_PERM`): Der Kernel fragt den Agenten vor jedem Programmstart und wartet auf die Antwort.

**Warum entfernt:** Sie konnte den ganzen Kinder-PC blockieren. Der Agent sperrte seinen eigenen Zustand und startete dann ein Systemprogramm (`usermod`), während der Teil, der dem Kernel antwortet, auf genau diesen Zustand wartete. Der Agent wartete also auf sich selbst, und der Kernel hielt jeden Programmstart am PC an, auch die des Admins, bis der systemd-Watchdog nach zwei Minuten eingriff – danach begann es von vorn. Betroffen: 0.5.0 und 0.6.0.

**Bedingungen für eine Rückkehr:** ein eigener kleiner Prozess, der nur dem Kernel antwortet, nie ein Programm startet und keine Sperre mit dem Rest teilt; im Zweifel antwortet er „erlaubt“; zuerst als root in einer virtuellen Maschine getestet. Der alte Code liegt in der Git-Historie (Commit `ce163d8`).

### 2: Spiele nach Altersfreigabe **[Vorschlag]**
- **Erkennen, was läuft:** Steam startet jedes Spiel über `reaper` mit `SteamLaunch AppId=<Nummer>` → Agent liest das aus `/proc/<pid>/cmdline`. Proton-Spiele (Windows-.exe) sind kein normaler Programmstart, daher über die Steam-ID, nicht über die Datei.
- **Altersfreigabe holen:**
  - Steam-Shop-API (`appdetails`) – enthält bei vielen Spielen USK/PEGI-Angaben.
  - IGDB-API als Ergänzung (auch für Nicht-Steam: Heroic, Lutris).
  - Flatpak-Apps: OARS-Inhaltsangaben aus AppStream (dasselbe, was GNOME-malcontent nutzt).
- **Regel:** Freigabe ≤ eingestellte Stufe → erlaubt. **Keine Angabe gefunden → gesperrt**, bis Eltern manuell freigeben (Positivliste). Eltern können jede Einstufung überstimmen.
- **Durchsetzen:** Nicht erlaubtes Spiel → sofort beenden + Hinweis „Anfrage stellen?“.

### 3: Ausschalten & Timer **[Vorschlag]**
- Dashboard: „Jetzt aus“, „Aus in X Minuten“, „Aus um HH:MM“.
- Agent zeigt Countdown (5 min / 1 min vorher), beendet Spiel sauber (erst SIGTERM, dann SIGKILL), dann `systemctl poweroff`.
- **Zeitlimit abgelaufen → Kinderkonto abmelden** (`loginctl terminate-user`), PC bleibt an. **[fest]** Ausschalten nur per Befehl/Timer vom Eltern-PC.

### Zeitlimits **[Vorschlag]**
- Zeit zählt nur bei aktiver Sitzung (Leerlauf über logind/Idle-Hinweis abziehen).
- Pro Kind: Tageslimit, Sperrzeiten pro Wochentag, optional eigene Limits pro Spiel.

## Desktop-Unterschiede (größte technische Hürde)

| Umgebung | Anzeige/Warnung | Sperren |
|---|---|---|
| **Bazzite Gaming Mode (gamescope)** | offen: Overlay-Fenster über gamescope (wie MangoHud) – **erst erforschen** | Spiel beenden, Sitzung beenden |
| KDE Plasma | Benachrichtigung über D-Bus | `loginctl lock-session` |
| GNOME | Benachrichtigung über D-Bus | `loginctl lock-session`; ggf. malcontent mitnutzen |
| Andere (XFCE, Cinnamon …) | D-Bus-Benachrichtigung (Standard) | `loginctl` |

Agent baut nur auf **systemd/logind, polkit und D-Bus** – das haben praktisch alle großen Distributionen. Distributionen ohne systemd (Void, Alpine, Artix) erst später.

## Verteilung (später) **[Vorschlag]**
- AppImage der Eltern-App ✔ (`packaging/appimage.sh`).
- Pakete `.rpm` / `.deb` (z. B. mit nfpm/goreleaser), Fedora-COPR, AUR.
- Atomic-Systeme (Bazzite, Bluefin, Silverblue): Installationsskript nach `/usr/local` + `/etc`; ggf. `ujust`-Befehl vorschlagen.
- Eltern-App als Flatpak.
- Deutsch und Englisch ✔ (App, Kommandozeile, README, Konzept).

## Bekannte Grenzen
- **Zeitfenster über Mitternacht** (z. B. 18–02 Uhr): Die Zeit nach 0 Uhr zählt zum neuen Tag, das Tageslimit beginnt also um Mitternacht neu.
- **Uhr verstellen:** Im laufenden System bringt es nichts (Agent rechnet mit der Laufzeit seit Systemstart). Wer aber bei ausgeschaltetem Haupt-PC die **BIOS-Uhr** vorstellt und neu startet, bekommt einen neuen Tag → BIOS-Passwort setzen (steht schon unter Systemschutz).
- **Einrichten per SSH:** Beim ersten Verbinden merkt sich die App den Schlüssel des Kinder-PCs ohne Rückfrage (wie `ssh -o StrictHostKeyChecking=accept-new`) und schickt dann das Admin-Passwort. Adresse also genau prüfen; später würde ein anderer PC unter derselben Adresse abgelehnt.
- **Zwei PCs, Netz getrennt:** Die PCs eines Kindes gleichen sich direkt ab (UDP-Port 47474 im Heimnetz, signiert). Ist ein PC vom Netz getrennt, zählt er für sich weiter und holt den Stand der anderen nach, sobald er wieder verbunden ist – bis dahin kann das Kind auf beiden PCs zusammen mehr als das Limit nutzen.
- **Zwei PCs nacheinander, Eltern-PC aus:** Ist PC A schon aus, wenn PC B startet, erfährt B nichts von A – der Abgleich braucht zwei gleichzeitig laufende PCs (oder den Eltern-PC). Erst beim nächsten gemeinsamen Lauf wird nachgezählt.
- **Eigene WLAN-Zugänge:** Abgeriegelt darf das Kind nur WLAN-Verbindungen *für sich selbst* anlegen. Die Dialoge in KDE/GNOME schlagen aber „für alle Benutzer verfügbar“ vor – das ist gesperrt (darüber ließe sich die Firewall-Zone für alle verstellen). Das Kind muss das Häkchen also abwählen, sonst kommt „nicht berechtigt“. Auch über eine eigene Verbindung ließe sich theoretisch eine Firewall-Zone setzen, die den Abgleich blockiert – die App warnt dann („hört nichts von …“).
- **Selbst heruntergeladene Programme:** Das Kind kann entpackte Programme, AppImages und Skripte aus dem Home-Ordner oder von einem USB-Stick starten (nur selbst installierte Flatpaks werden beendet). Das Zeitlimit gilt trotzdem.
- **Konsole:** öffnet ein Terminal mit `ssh ADMIN@PC` (Passwort im Terminal); der Schlüssel der Eltern-App gilt weiterhin nur für Hearthguard-Befehle.
- **Polkit-Freigabeliste:** genaue Aktionsnamen (z. B. USB-Stick einhängen ja, interne Platten/Bootpartition nein; Neustart ja, Neustart ins BIOS/in einen alten Systemstand nein).
- **GRUB-Passwort** bleibt nach dem *Entfernen* eines Geräts bestehen; das *Deinstallieren* löscht es (außer es wurde vor 0.6.0 gesetzt: am Kinder-PC `sudo rm /boot/grub2/user.cfg`).
- **Abgleich und Stromausfall:** Gehörte Stände der anderen PCs werden wie die eigenen höchstens einmal pro Minute gespeichert (schont die SSD) – bei Stecker ziehen geht höchstens eine Minute verloren.
- **Gaming Mode:** Hinweise („noch 5 Minuten“) dort noch nicht getestet.

## Abgrenzung / vorhandene Werkzeuge
- GNOME malcontent: nur GNOME, nur ein Gerät – evtl. mitnutzen.
- Timekpr-nExT, LiFE Parental Control: nur ein Gerät.
- Steam-Familie: nur Steam-Konto – ergänzt sich gut, ersetzt aber nichts am System.

## Stufenplan **[Vorschlag]**
0. **Machbarkeit (nur Bazzite, ein PC):** Agent erkennt laufendes Steam-Spiel im Gaming Mode, zählt Zeit, beendet nach Limit; Anzeige im Gaming Mode testen.
1. **Grundversion:** A) Steuerung per SSH + Einrichtungsbefehl ✔ · B) Qt-App mit Kontrollleisten-Symbol ✔ · C) Abgleich zwischen den PCs eines Kindes ✔ · D) AppImage ✔, Flatpak offen.
2. **Abriegeln:** a) polkit-Freigabeliste fürs Kinderkonto, Admin-Rechte entziehen, Benutzer-Flatpaks beenden ✔ · b) GRUB-Passwort (Fedora/Bazzite über `/boot/grub2/user.cfg`) ✔ · c) Programmstart-Sperre: entfernt, siehe oben · Kinderkonto anlegen im Assistenten.
3. **Altersfreigaben:** USK/PEGI-Abfrage, Positivliste, Freigabe-Anfragen.
4. **Ausbau:** Webfilter (DNS), Handy-Ansicht, Pakete für Fedora/Debian/Arch.

## Offene Entscheidungen
- [x] Projektname: **Hearthguard** **[fest, 26.12.]**
- [x] Sprache: **Go** **[fest, 26.12.]**
- [x] Eltern-Seite: **Desktop-App (Qt)** auf einem festen Haupt-PC, Steuerung **per SSH**, kein Server **[fest, 26.12.]**
- [x] Bei Zeitende: **Kinderkonto abmelden** (nicht ausschalten) **[fest, 26.12.]**
- [ ] Altersstufen-System: USK als Standard, PEGI/ESRB wählbar?
