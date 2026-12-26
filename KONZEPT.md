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

## Aufbau **[Vorschlag]**

```
[Eltern-Dashboard / Server]  ←── HTTPS + WebSocket (Agent baut Verbindung auf) ──  [Agent Kinder-PC 1..n]
 Docker (z. B. Unraid) oder                                                          root-Dienst (systemd)
 direkt auf dem Eltern-PC                                                            + Sitzungs-Helfer im Kinderkonto
```

| Teil | Aufgabe |
|---|---|
| **Server** | Weboberfläche, Regeln, Statistik, Befehle. Eine Programmdatei, Daten als JSON-Datei. Läuft auf **einem festen Haupt-PC** (z. B. ein Bazzite-PC). **[fest, 26.12.]** |
| **Agent** (root) | Regeln abholen + lokal speichern, Zeit zählen, Spiele erkennen, sperren, ausschalten, Systemschutz. **Schutz muss auch wirken, wenn der Haupt-PC aus ist** **[fest, 26.12.]**: Agent kennt Limit, Restzeit, Sperrzeit und Ausschalt-Timer lokal, zählt weiter und meldet die Zeit nach. |
| **Sitzungs-Helfer** (läuft als Kind) | Nur Anzeige: Restzeit, Warnungen, „Anfrage stellen“. Darf nichts entscheiden – kann vom Kind beendet werden, ohne dass der Schutz fällt. |

- **Verbindung geht vom Kinder-PC aus** (kein offener Port am Kinder-PC, klappt hinter jedem Router). Für sofortige Befehle (Ausschalten) hält der Agent eine WebSocket-Verbindung offen.
- **Sicherheit (wichtig, weil der Agent root ist):** Kopplung per Einmal-Code, danach gegenseitige Zertifikate (mTLS); Befehle signiert. Wer den Server übernimmt, hätte sonst root auf allen Kinder-PCs.
- **Uhrzeit** vom Server, nicht vom Kinder-PC (Uhr verstellen bringt nichts).
- **Sprache:** Go für Agent und Server – eine statische Programmdatei, läuft auf jeder Distribution ohne Abhängigkeiten. **[fest, 26.12.]**

## Umsetzung der Kernfunktionen

### 1 + 4: Systemschutz & Installationssperre **[Vorschlag]**
Unter Linux darf ein normaler Benutzer ohnehin keine Systemdateien ändern. Die echten Lücken sind:

| Lücke | Gegenmittel |
|---|---|
| Kind ist Admin (Gruppe `wheel`/`sudo`) – Bazzite/Fedora-Standard für den ersten Benutzer | Eigenes Kinderkonto ohne Admin-Gruppe; Autologin (Gaming Mode) auf dieses Konto |
| polkit-Aktionen (Flatpak-, rpm-ostree-, PackageKit-Installation, Systemeinstellungen) | polkit-Regel in `/etc/polkit-1/rules.d/` „Gruppe kinder → nein“ |
| `flatpak install --user` braucht **keinen** Admin | Flatpak-Benutzerinstallationen sperren (malcontent-Einstellung bzw. polkit/Flatpak-Konfiguration) |
| AppImages, entpackte Programme, `distrobox`/`podman` im Home-Ordner | Ausführsperre: Agent prüft jedes gestartete Programm (Linux-Funktion **fanotify** mit `FAN_OPEN_EXEC_PERM`) gegen Positivliste. `noexec` auf /home geht nicht, weil Steam-Spiele im Home liegen. |
| GRUB-Menü: Startparameter ändern → root-Shell | GRUB-Passwort setzen |
| Vom USB-Stick booten | BIOS-Passwort + USB-Boot aus (nur Anleitung, nicht automatisierbar) |
| Agent-Dateien manipulieren | Liegen root-eigen in `/etc` bzw. `/var`; zusätzlich Manipulations-Alarm |

Bazzite/Fedora Atomic: `/usr` ist ohnehin schreibgeschützt; Agent liegt in `/usr/local` (= `/var/usrlocal`) + Unit in `/etc/systemd/system/` → übersteht Updates und auch das Booten eines älteren Systemstands.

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
- Server als Docker-Image.
- Englische README + Doku für öffentliches Repo; vor Veröffentlichung Sicherheitsprüfung.

## Bekannte Grenzen (Stand Stufe 0)
- **Zeitfenster über Mitternacht** (z. B. 18–02 Uhr): Die Zeit nach 0 Uhr zählt zum neuen Tag, das Tageslimit beginnt also um Mitternacht neu.
- **Uhr verstellen:** Im laufenden System bringt es nichts (Agent rechnet mit der Laufzeit seit Systemstart). Wer aber bei ausgeschaltetem Haupt-PC die **BIOS-Uhr** vorstellt und neu startet, bekommt einen neuen Tag → BIOS-Passwort setzen (steht schon unter Systemschutz).
- **Reverse-Proxy auf einem anderen Rechner:** Die Anmeldesperre nach Fehlversuchen gilt dann für alle Browser gemeinsam (nur ein Proxy auf demselben Rechner wird erkannt).
- **Gaming Mode:** Hinweise („noch 5 Minuten“) dort noch nicht getestet.

## Abgrenzung / vorhandene Werkzeuge
- GNOME malcontent: nur GNOME, nur ein Gerät – evtl. mitnutzen.
- Timekpr-nExT, LiFE Parental Control: nur ein Gerät.
- Steam-Familie: nur Steam-Konto – ergänzt sich gut, ersetzt aber nichts am System.

## Stufenplan **[Vorschlag]**
0. **Machbarkeit (nur Bazzite, ein PC):** Agent erkennt laufendes Steam-Spiel im Gaming Mode, zählt Zeit, beendet nach Limit; Anzeige im Gaming Mode testen.
1. **Grundversion:** Server + Kopplung + Tageslimit/Sperrzeiten + Ausschalten/Timer + „+30 min“ + Statistik.
2. **Abriegeln:** Einrichtungs-Assistent (Kinderkonto, polkit, Flatpak-Sperre, GRUB-Passwort), Ausführsperre per fanotify.
3. **Altersfreigaben:** USK/PEGI-Abfrage, Positivliste, Freigabe-Anfragen.
4. **Ausbau:** Webfilter (DNS), Handy-Ansicht, Pakete für Fedora/Debian/Arch, öffentliches Repo.

## Offene Entscheidungen
- [x] Projektname: **Hearthguard** **[fest, 26.12.]**
- [x] Sprache: **Go** **[fest, 26.12.]**
- [x] Server: auf **einem festen Haupt-PC** (z. B. ein Bazzite-PC) **[fest, 26.12.]**; Docker/Unraid optional später
- [x] Bei Zeitende: **Kinderkonto abmelden** (nicht ausschalten) **[fest, 26.12.]**
- [ ] Altersstufen-System: USK als Standard, PEGI/ESRB wählbar?
