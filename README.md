<h1 align="center"><img src="docs/wortmarke.png" alt="Hearthguard" width="640"></h1>

[![Lizenz: GPL-3.0](https://img.shields.io/badge/Lizenz-GPL--3.0-blue)](LICENSE)
[![Buy Me a Coffee](https://img.shields.io/badge/Buy%20Me%20a%20Coffee-woitzi-FFDD00?logo=buymeacoffee&logoColor=black)](https://buymeacoffee.com/woitzi)

Kinderschutz für Linux: Vom Eltern-PC aus mehrere Kinder-PCs verwalten – Tageslimit,
erlaubte Uhrzeiten, „+30 Minuten“, „Jetzt sperren“, Ausschalten per Timer.
Gesteuert wird per **SSH**; der Schutz wirkt auch, wenn der Eltern-PC aus ist.
Zuerst für Bazzite, dann für Fedora und alle systemd-Distributionen.
Konzept und Fahrplan: [KONZEPT.md](KONZEPT.md).

> **Stand:** Eltern-App (Qt) und Kommandozeile, Steuerung per SSH; Zeitlimits und Sperrzeiten, die PCs eines
> Kindes gleichen ihre Zeit direkt ab (UDP 47474), auch wenn der Eltern-PC aus ist; Abriegeln (keine
> Admin-Rechte, keine Installationen, Startmenü-Passwort) und Programmstart-Sperre mit Freigaben.
> Noch jung und nur auf Bazzite/Fedora erprobt – erst im Prüfmodus testen, Nutzung auf eigene Verantwortung.
>
> *English: Hearthguard is a parental-control tool for Linux. A parent PC manages several child PCs over SSH
> (time limits, bedtimes, remote lock/shutdown, install and program-start lock). The UI and docs are German for now.*

## Bauen

```sh
desktop/bauen.sh          # App + Kommandozeile + Agent nach dist/ (Qt-Teil in der Distrobox, siehe Skript)
go test ./...
```

## Eltern-App

**Als AppImage** (eine Datei, nichts zu installieren; 64-Bit-Intel/AMD, Debian 12, Ubuntu 23.04, Fedora 37 oder neuer,
`ssh` muss vorhanden sein; meldet Ubuntu/Debian `libOpenGL.so.0`: `sudo apt install libopengl0`). Bauen braucht nur podman:

```sh
packaging/appimage.sh                            # → dist/Hearthguard-x86_64.AppImage
./dist/Hearthguard-x86_64.AppImage               # App starten
./dist/Hearthguard-x86_64.AppImage cli status    # Kommandozeile
```

Autostart: Rechtsklick auf das Symbol in der Kontrollleiste → „Bei der Anmeldung starten“. Wird die
AppImage-Datei danach verschoben, den Haken einmal aus- und wieder einschalten.

**Oder fest installieren:**

```sh
desktop/installieren.sh               # nach ~/.local/bin, Eintrag im Startmenü
desktop/installieren.sh --autostart   # zusätzlich bei der Anmeldung im Hintergrund starten
```

Die App zeigt pro Kind Restzeit, Spielzeit und Geräte, mit Knöpfen für +15/+30/+60 Minuten,
„Jetzt sperren“, Regeln (Tageslimit, Zeitfenster) und Ausschalten per Timer. Sie gleicht alle
30 Sekunden ab, meldet „Zeit ist um“ und nicht erreichbare Geräte über die Kontrollleiste und
läuft nach dem Schließen des Fensters dort weiter. „Kinder-PC einrichten“ überträgt den Agenten
per SSH auf einen neuen Kinder-PC, richtet ihn dort mit sudo ein und ordnet ihn dem Kind zu
(Admin-Konto und Passwort des Kinder-PCs werden abgefragt, nicht gespeichert). Voraussetzung:
SSH ist auf dem Kinder-PC an (`sudo systemctl enable --now sshd`). Ohne SSH zeigt derselbe
Dialog den Befehl zum Abtippen.

Beim Einrichten lässt sich der Kinder-PC zusätzlich **abriegeln** (Installieren, Systemeinstellungen,
Uhrzeit, Firewall und Admin-Programme gesperrt; Admin-Rechte des Kinderkontos entfernen) und ein
**Startmenü-Passwort** (GRUB) setzen. Abgeriegelt kann das Kind ein neues WLAN nur für sich selbst
anlegen – im WLAN-Dialog „für alle Benutzer verfügbar“ abwählen. Je Kinder-PC klappt „Auslastung“ Prozessor, Grafikkarte und
Speicher auf (alle 3 Sekunden aktualisiert, solange aufgeklappt).

**Programmstart-Sperre (abgeriegelt):** Das Kind startet nur, was ein Admin installiert hat. Startet
es etwas Selbstheruntergeladenes (Spiel von itch.io, Programm vom USB-Stick), wird das
gesperrt und erscheint als Anfrage. Steam-Spiele laufen normal (auch auf zweiter Platte oder SD-Karte),
Heroic/Lutris nur mit ihren eigenen Wine-Versionen; AppImages lassen sich nicht freigeben (nur entpackt).
Jede Anfrage erscheint in der App mit **Erlauben**/**Ablehnen**, oder per Kommandozeile
(auch übers Handy per SSH auf den Eltern-PC):

```
hearthguard anfragen                 # offene Anfragen mit Kennung
hearthguard erlauben Mia abcd1234    # genau diese Datei freigeben
hearthguard ablehnen Mia abcd1234
hearthguard entziehen Mia abcd1234   # Freigabe zurücknehmen
```

Steam-Spiele laufen normal; Wine nur über Steam, Heroic oder Lutris. Ausprobieren ohne Einrichtung
(nur anzeigen, endet nach 2 Minuten): `sudo hearthguard-agent pruefe-start -user KONTO`.

**Konsole:** Je Kinder-PC öffnet „Konsole“ ein Terminal mit SSH zum Admin-Konto dieses PCs (z. B. um
dort etwas zu installieren); per Kommandozeile `hearthguard konsole GERÄT [ADMINKONTO]`.

## Kinder-PC einrichten (einmalig, mit sudo)

Das Kind braucht ein **eigenes Konto ohne Administrator-Rechte** (nicht in `wheel`/`sudo`),
sonst kann es Hearthguard abschalten. Auf dem Eltern-PC zeigt `hearthguard einrichten` den
passenden Befehl samt Schlüssel. Dann `hearthguard-agent` auf den Kinder-PC kopieren und:

```sh
sudo ./hearthguard-agent setup -user <kinderkonto> -key 'ssh-ed25519 AAAA… eltern@pc'
```

Das richtet ein:

| Was | Wo |
|---|---|
| Programm | `/usr/local/bin/hearthguard-agent` (auf Bazzite/Atomic beschreibbar) |
| Dienst | `/etc/systemd/system/hearthguard-agent.service`, gestartet |
| Konto und Geräte-ID | `/etc/hearthguard/agent.json` |
| Eltern-Schlüssel, **nur** für Hearthguard-Befehle | `/root/.ssh/authorized_keys`: `command="/usr/local/bin/hearthguard-agent ssh",restrict …` |
| root nur mit erzwungenem Befehl | `/etc/ssh/sshd_config.d/00-hearthguard.conf` |
| SSH-Dienst an, Firewall offen | `systemctl enable --now sshd`, `firewall-cmd --add-service=ssh` |

Mehrfach ausführen ist harmlos (Geräte-ID bleibt gleich).

**Wieder entfernen:** in der App „Deinstallieren“ (ein PC) oder „Alle deinstallieren“, auf der Kommandozeile
`hearthguard deinstallieren GERÄT` bzw. `hearthguard alle-deinstallieren ja`. Der Agent löscht dann Sperren, Dienst,
Einstellungen, Startmenü-Passwort und den SSH-Zugang der Eltern-App; nicht erreichbare PCs bleiben eingetragen.
Am Kinder-PC selbst geht es mit `sudo hearthguard-agent entfernen`. Der SSH-Dienst bleibt an, und entzogene
Admin-Rechte bleiben entzogen, (zurückgeben: `sudo usermod -aG wheel KONTO`), ebenso ein vor 0.6.0
gesetztes Startmenü-Passwort (`sudo rm /boot/grub2/user.cfg`). Agenten vor 0.6.0 zuerst über
„Kinder-PC einrichten“ aktualisieren.

## Kommandozeile (Eltern-PC)

```sh
hearthguard kind-neu Mia 90              # Kind mit 90 Minuten am Tag
hearthguard regeln Mia 90 08:00 20:00    # plus erlaubtes Zeitfenster
hearthguard geraet-neu kinder-pc Mia     # eingerichteten PC zuordnen (Name oder IP)
hearthguard status                       # alles abgleichen und anzeigen
hearthguard zeit Mia +30 | sperren Mia | freigeben Mia
hearthguard aus kinder-pc 15 | aus-abbrechen kinder-pc
```

Daten: `~/.config/hearthguard/household.json`. Tageswechsel und Sperrzeiten richten sich nach
der Zeitzone des Eltern-PCs (anders: `HEARTHGUARD_TZ=Europe/Berlin`); die Kinder-PCs übernehmen sie.

## Was der Agent tut

| Ereignis | Wirkung |
|---|---|
| 5 / 1 Minute vor Ende | Desktop-Hinweis |
| Zeit aufgebraucht, Sperrzeit oder „sperren“ | Konto wird gesperrt (Ablaufdatum, wirkt auch gegen Auto-Login) und abgemeldet – bei „sperren“ sofort |
| „zeit +30“ oder „freigeben“ | Konto wird sofort wieder entsperrt |
| „aus“ | Hinweise 5/1 Minute vorher, dann `systemctl poweroff` |
| Eltern-PC aus | arbeitet mit den letzten Regeln weiter (Limit, Sperrzeit, Ausschalt-Termin) |
| Zustandsdatei kaputt | sperrt vorsichtshalber, bis neue Regeln kommen |

Spiele werden über Steams Startprozess (`reaper SteamLaunch AppId=…`) erkannt.
Testen ohne Eingriffe: `hearthguard-agent run -dry-run -config … -state … -socket …` (auch ohne root).

## Mitmachen und Sicherheit

Fehler und Ideen gern als Issue. Sicherheitslücken (Wege, die Sperren zu umgehen) bitte nicht öffentlich,
sondern über die private Meldefunktion von GitHub („Report a vulnerability“). Bekannte Grenzen stehen
offen in [KONZEPT.md](KONZEPT.md) – Hearthguard schützt gegen Kinder, nicht gegen Profis mit Zeit und
physischem Zugriff.

## Unterstützen

Gefällt dir Hearthguard? Über einen Kaffee freue ich mich: ☕ https://buymeacoffee.com/woitzi

## Danke

Danke an [Kleeblatt](https://github.com/mordu646/kleeblatt) – ein kleiner Server-Manager für Debian
über SSH – für die Inspiration.

## Lizenz

GPL-3.0, siehe [LICENSE](LICENSE).
