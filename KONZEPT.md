# Hearthguard – Kinderschutz für Linux (Konzept)

Stand: 26.12.2026 · Markierung: **[fest]** = Entscheidung des Entwicklers, **[Vorschlag]** = Claude, noch zu bestätigen.

## Ziel

Ein Eltern-PC verwaltet mehrere Kinder-PCs zentral: Zeitlimits, Altersfreigaben,
Fernsteuerung, Installationssperre. **[fest]**

- Zuerst Bazzite, danach Fedora und alle anderen Linux-Distributionen. **[fest]**
- Später öffentliches Git-Repo (Open Source). **[fest]** Lizenz: GPL-3.0. **[Vorschlag]**
- Ehrliche Grenze: Schutz gegen Kinder, nicht gegen Profis mit physischem Zugriff und Zeit.

## Funktionen

### Wünsche des Entwicklers **[fest]**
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
- **Sicherheit (wichtig, weil der Agent root ist):** Der Eltern-Schlüssel steht in `/root/.ssh/authorized_keys` mit `command="… ssh",restrict` – er kann **nur** Hearthguard-Befehle schicken, keine Shell. `PermitRootLogin forced-commands-only`. Der Agent nimmt nur bekannte JSON-Felder an; der Socket ist nur für root.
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
| polkit-Aktionen (Flatpak-, rpm-ostree-, PackageKit-Installation, Systemeinstellungen) | `/etc/polkit-1/rules.d/00-hearthguard.rules`: Freigabeliste fürs Kinderkonto (Ausschalten, WLAN, USB-Sticks, Ton, Energie) – alles andere „nein“; wird beim Entfernen gelöscht |
| `flatpak install --user` braucht **keinen** Admin | Bazzite hat die malcontent-Schnittstelle nicht → Installieren geht, aber der Agent beendet Programme aus Benutzer-Installationen (erkannt an `.flatpak-info`, `app-path` im Home-Ordner) |
| AppImages, entpackte Programme, `distrobox`/`podman` im Home-Ordner | Ausführsperre: Agent prüft jedes gestartete Programm (Linux-Funktion **fanotify** mit `FAN_OPEN_EXEC_PERM`) gegen Positivliste. `noexec` auf /home geht nicht, weil Steam-Spiele im Home liegen. |
| GRUB-Menü: Startparameter ändern → root-Shell | GRUB-Passwort setzen |
| Vom USB-Stick booten | BIOS-Passwort + USB-Boot aus (nur Anleitung, nicht automatisierbar) |
| Agent-Dateien manipulieren | Liegen root-eigen in `/etc` bzw. `/var`; zusätzlich Manipulations-Alarm |

Bazzite/Fedora Atomic: `/usr` ist ohnehin schreibgeschützt; Agent liegt in `/usr/local` (= `/var/usrlocal`) + Unit in `/etc/systemd/system/` → übersteht Updates und auch das Booten eines älteren Systemstands.

### 2c: Programmstart-Sperre **[fest, 26.12. – umgesetzt, echter Test steht aus]**
**Grundregel:** Das Kind darf nur Programme starten, die es **nicht selbst verändern kann**. Gemeint sind Dateien, die nicht dem Kinderkonto gehören, also alles, was ein Admin unter `/usr`, `/opt` oder systemweit per Flatpak installiert hat. Was das Kind selbst heruntergeladen, entpackt oder auf einen USB-Stick kopiert hat, gehört ihm und wird gesperrt.

- **Technik:** Der Agent (root) nutzt fanotify mit `FAN_OPEN_EXEC_PERM`. Der Kernel fragt den Agenten bei jedem Programmstart, bevor er ausgeführt wird. Beobachtet werden alle Dateisysteme, auch USB-Sticks und /tmp; neue Einhängungen erkennt der Agent sofort. Benötigt wird Kernel ≥ 5.0, das haben alle aktuellen Distributionen.
- **Entscheidung pro Start:**
  - Startet ein anderes Konto als das Kind das Programm, ist es sofort erlaubt.
  - Gehört die Datei nicht dem Kind, ist es erlaubt.
  - Gehört die Datei dem Kind, ist es gesperrt, außer die Datei ist freigegeben oder es greift die Steam-Ausnahme.
  - FUSE-Dateisysteme, die das Kind selbst einhängt (sshfs, AppImages), stellt der Agent auf `noexec`, statt sie zu überwachen. Deren Programm könnte die Prüfung sonst endlos aufhalten und damit jeden Programmstart am PC. AppImages lassen sich deshalb nicht freigeben, nur entpackt (`--appimage-extract`) als einzelne Datei.
- **Freigabe durch die Eltern:**
  - Der Kinder-PC meldet jeden gesperrten Start („Mia wollte *Spiel.AppImage* starten“), und die App zeigt ihn an.
  - Mit „Erlauben“ wird genau diese Datei freigegeben (Prüfsumme). Eine neue Version braucht eine neue Freigabe, und eine umbenannte oder ausgetauschte Datei bleibt gesperrt.
  - Das Kind bekommt den Hinweis „Programm gesperrt – deine Eltern wurden gefragt“.
- **Steam-Ausnahme:** Steam liegt im Home-Ordner des Kindes (`~/.local/share/Steam`) und gehört ihm. Dort sind Starts nur erlaubt, wenn Steam sie selbst auslöst, also wenn der Prozess von Steam abstammt. Ein Programm, das das Kind in den Steam-Ordner legt und im Terminal startet, bleibt gesperrt. Welche Spiele laufen dürfen, entscheidet Stufe 3 (Altersfreigaben), auch für „Nicht-Steam-Spiele“, die man in Steam selbst eintragen kann.
- **Wine (Windows-Programme):** Wine ist auf Bazzite systemweit installiert. Damit könnte das Kind jede heruntergeladene `.exe` starten, ohne dass ein Programmstart der `.exe` selbst stattfindet. Vorschlag: Wine ist für das Kind nur erlaubt, wenn Steam, Heroic oder Lutris es startet.
- **Programmlader-Trick:** Der direkte Aufruf von `ld-linux` mit einem eigenen Programm wird erkannt und gesperrt. Ein normaler Start meldet erst das Programm und dann den Lader, beim Trick erscheint der Lader allein.
- **Sicherheit des Systems:**
  - Hängt der Agent, hängen alle Programmstarts. Deshalb entscheidet er ohne langsame Zugriffe und verwendet Prüfsummen aus einem Zwischenspeicher.
  - Ein systemd-Watchdog startet den Agenten neu, wenn er nicht mehr reagiert.
  - Stürzt der Agent ab, gibt der Kernel alles frei. Der PC bleibt also bedienbar, ist bis zum Neustart des Agenten (wenige Sekunden) aber ungeschützt.
- **Ersetzt:** Die Flatpak-Suche aus 2a wird zur Rückfallebene, weil selbst installierte Flatpaks schon am Start scheitern (ihre Dateien gehören dem Kind).
- **Bleibt offen (Grenzen):**
  - Skripte über vorhandene Interpreter (`python3 spiel.py`, `bash`).
  - Python-Erweiterungen, die per `pip --user` installiert wurden.
  - Eigene Dateisysteme in einem eigenen Namensraum (nur mit Fachwissen).

### 2: Spiele nach Altersfreigabe **[Vorschlag]**
- **Erkennen, was läuft:** Steam startet jedes Spiel über `reaper` mit `SteamAppId` in der Umgebung → Agent liest das aus `/proc/<pid>/environ`. Proton-Spiele (Windows-.exe) sind kein normaler Programmstart, daher über die Steam-ID, nicht über die Datei.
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

Agent baut nur auf **systemd/logind, polkit, D-Bus, fanotify** – das haben praktisch alle großen Distributionen. Distributionen ohne systemd (Void, Alpine, Artix) erst später.

## Verteilung (später, öffentlich) **[Vorschlag]**
- Pakete `.rpm` / `.deb` (z. B. mit nfpm/goreleaser), Fedora-COPR, AUR.
- Atomic-Systeme (Bazzite, Bluefin, Silverblue): Installationsskript nach `/usr/local` + `/etc`; ggf. `ujust`-Befehl vorschlagen.
- Eltern-App als Flatpak.
- Englische README + Doku für öffentliches Repo; vor Veröffentlichung Sicherheitsprüfung.

## Bekannte Grenzen
- **Zeitfenster über Mitternacht** (z. B. 18–02 Uhr): Die Zeit nach 0 Uhr zählt zum neuen Tag, das Tageslimit beginnt also um Mitternacht neu.
- **Uhr verstellen:** Im laufenden System bringt es nichts (Agent rechnet mit der Laufzeit seit Systemstart). Wer aber bei ausgeschaltetem Haupt-PC die **BIOS-Uhr** vorstellt und neu startet, bekommt einen neuen Tag → BIOS-Passwort setzen (steht schon unter Systemschutz).
- **Einrichten per SSH:** Beim ersten Verbinden merkt sich die App den Schlüssel des Kinder-PCs ohne Rückfrage (wie `ssh -o StrictHostKeyChecking=accept-new`) und schickt dann das Admin-Passwort. Adresse also genau prüfen; später würde ein anderer PC unter derselben Adresse abgelehnt.
- **Zwei PCs, Netz getrennt:** Die PCs eines Kindes gleichen sich direkt ab (UDP-Port 47474 im Heimnetz, signiert). Ist ein PC vom Netz getrennt, zählt er für sich weiter und holt den Stand der anderen nach, sobald er wieder verbunden ist – bis dahin kann das Kind auf beiden PCs zusammen mehr als das Limit nutzen.
- **Zwei PCs nacheinander, Eltern-PC aus:** Ist PC A schon aus, wenn PC B startet, erfährt B nichts von A – der Abgleich braucht zwei gleichzeitig laufende PCs (oder den Eltern-PC). Erst beim nächsten gemeinsamen Lauf wird nachgezählt.
- **Eigene WLAN-Zugänge:** Abgeriegelt darf das Kind nur WLAN-Verbindungen *für sich selbst* anlegen. Die Dialoge in KDE/GNOME schlagen aber „für alle Benutzer verfügbar“ vor – das ist gesperrt (darüber ließe sich die Firewall-Zone für alle verstellen). Das Kind muss das Häkchen also abwählen, sonst kommt „nicht berechtigt“. Auch über eine eigene Verbindung ließe sich theoretisch eine Firewall-Zone setzen, die den Abgleich blockiert – die App warnt dann („hört nichts von …“).
- **Programmstart-Sperre (2c):** dicht für heruntergeladene Programme, AppImages, USB-Sticks und selbst installierte Flatpaks. Offen bleiben (nur mit Fachwissen):
  - Skripte über vorhandene Interpreter (`python3 spiel.py`) und per `pip --user` installierte Python-Erweiterungen.
  - Eigener Code als Bibliothek, die ein erlaubtes Programm mitlädt (`LD_PRELOAD`, `dlopen`). Der Kernel meldet nur Programmstarts, nicht das Nachladen von Bibliotheken.
  - Programme aus dem Arbeitsspeicher (`memfd_create` + `fexecve`, z. B. mit einer Zeile Python). Sie liegen in keinem überwachten Dateisystem. Die Kernel-Einstellung `vm.memfd_noexec=2` würde das verbieten, gilt aber für den ganzen PC; sie bleibt dem Admin überlassen.
  - Wine unter anderem Namen, in einem eigenen Namensraum eingehängt. Erkannt wird Wine am Dateinamen, Lader dagegen auch am Inhalt.
  - Lader-Trick mit Wettlauf: Die Prüfung „gehört der Lader zum gerade startenden Programm?“ liest den Startaufruf aus dem Speicher des Prozesses. Ein eigenes Programm mit mehreren Threads könnte ihn im selben Moment umschreiben. Das ist nicht einfacher als der `LD_PRELOAD`-Weg oben; sicher wäre nur ein Kernel-Haken (BPF-LSM). Dasselbe gilt für eine im selben Moment umgebogene Verknüpfung.
  - Gestapelte FUSE-Einhängungen: Hängt das Kind ein zweites FUSE-Dateisystem über ein erstes, kommt der Agent an das untere nicht heran (es bleibt ausführbar und wird den Eltern als „nicht überwacht“ gemeldet). FUSE-Einhängungen anderer Konten (mit `allow_other`) fasst der Agent nicht an.
  - Steam-Startoptionen: Ein Pfad mit `/steamapps/` (auch auf einem USB-Stick) gilt unter einem echten Steam-Spiel als Steam-Datei. Nicht-Steam-Spiele, die das Kind selbst in Steam einträgt, bekommen diese Ausnahme nicht.
  - Eigene Dateisysteme in eigenen Namensräumen (`unshare` + `mount`). Diese sieht der Agent nicht. Abhilfe wäre, Namensräume für das Kind zu verbieten, das würde aber Flatpak und Steam zerstören.
  - Neu eingehängte Datenträger: Sie werden sofort überwacht, ein Start in derselben Millisekunde rutscht aber durch.
  - Tricks über Steam selbst: Die Steam-Dateien im Home-Ordner gehören dem Kind, also auch das Startskript und die Startoptionen eines echten Steam-Spiels.
  - Gefälschte Flatpak-Hüllen für Heroic/Lutris: Sie werden über den echten App-Ordner geprüft, ein Experte könnte ihn aber nachbauen.
- **Heroic/Lutris:** Ohne Nachfrage starten nur deren mitgelieferte Wine-Versionen. Eigene Linux-Spiele (z. B. in `~/Games`) brauchen eine Freigabe, weil das Kind dort über „Spiel hinzufügen“ alles unterbringen könnte. Windows-Spiele laufen über Wine (Altersfreigaben: Stufe 3).
- **Datenträger:** Programme auf USB-Sticks und anderen eingesteckten Datenträgern (`/run/media`) brauchen immer eine Freigabe, auch wenn sie dort „root“ gehören. Eine freigegebene Datei, die das Kind in genau dem Moment des Starts umschreibt, könnte durchrutschen.
- **Konsole:** öffnet ein Terminal mit `ssh ADMIN@PC` (Passwort im Terminal); der Schlüssel der Eltern-App gilt weiterhin nur für Hearthguard-Befehle.
- **Polkit-Freigabeliste:** genaue Aktionsnamen (z. B. USB-Stick einhängen ja, interne Platten/Bootpartition nein; Neustart ja, Neustart ins BIOS/in einen alten Systemstand nein).
- **GRUB-Passwort** bleibt nach dem Entfernen eines Geräts bestehen (am Kinder-PC mit `sudo rm /boot/grub2/user.cfg` löschen).
- **Abgleich und Stromausfall:** Gehörte Stände der anderen PCs werden wie die eigenen höchstens einmal pro Minute gespeichert (schont die SSD) – bei Stecker ziehen geht höchstens eine Minute verloren.
- **Gaming Mode:** Hinweise („noch 5 Minuten“) dort noch nicht getestet.

## Abgrenzung / vorhandene Werkzeuge
- GNOME malcontent: nur GNOME, nur ein Gerät – evtl. mitnutzen.
- Timekpr-nExT, LiFE Parental Control: nur ein Gerät.
- Steam-Familie: nur Steam-Konto – ergänzt sich gut, ersetzt aber nichts am System.

## Stufenplan **[Vorschlag]**
0. **Machbarkeit (nur Bazzite, ein PC):** Agent erkennt laufendes Steam-Spiel im Gaming Mode, zählt Zeit, beendet nach Limit; Anzeige im Gaming Mode testen.
1. **Grundversion:** A) Steuerung per SSH + Einrichtungsbefehl ✔ · B) Qt-App mit Kontrollleisten-Symbol ✔ · C) Abgleich zwischen den PCs eines Kindes ✔ · D) Flatpak.
2. **Abriegeln:** a) polkit-Freigabeliste fürs Kinderkonto, Admin-Rechte entziehen, Benutzer-Flatpaks beenden ✔ · b) GRUB-Passwort (Fedora/Bazzite über `/boot/grub2/user.cfg`) ✔ · c) Programmstart-Sperre per fanotify ✔ (echter Test mit `pruefe-start` steht aus) · Kinderkonto anlegen im Assistenten.
3. **Altersfreigaben:** USK/PEGI-Abfrage, Positivliste, Freigabe-Anfragen.
4. **Ausbau:** Webfilter (DNS), Handy-Ansicht, Pakete für Fedora/Debian/Arch, öffentliches Repo.

## Offene Entscheidungen
- [x] Projektname: **Hearthguard** **[fest, 26.12.]**
- [x] Sprache: **Go** **[fest, 26.12.]**
- [x] Eltern-Seite: **Desktop-App (Qt)** auf einem festen Haupt-PC, Steuerung **per SSH**, kein Server **[fest, 26.12.]**
- [x] Bei Zeitende: **Kinderkonto abmelden** (nicht ausschalten) **[fest, 26.12.]**
- [ ] Altersstufen-System: USK als Standard, PEGI/ESRB wählbar?
