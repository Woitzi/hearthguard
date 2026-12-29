<p align="center"><img src="docs/wordmark.png" alt="Hearthguard" width="640"></p>

<h3 align="center">Linux-PCs zentral verwalten – zuhause und im Büro</h3>

<p align="center"><a href="README.md">English</a> · <b>Deutsch</b></p>

<p align="center">
  <a href="LICENSE"><img src="docs/badge-license-de.svg" alt="GPL-3.0"></a>
  <img src="docs/badge-linux.svg" alt="Linux: Bazzite, Fedora, Ubuntu">
  <a href="https://buymeacoffee.com/woitzi"><img src="docs/badge-coffee.svg" alt="Buy Me a Coffee"></a>
</p>

<p align="center"><a href="https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage"><img src="docs/download-de.svg" alt="AppImage herunterladen"></a></p>

<p align="center">
  <a href="#schnellstart">Schnellstart</a> ·
  <a href="KONZEPT.md">Konzept und Fahrplan</a> ·
  <a href="https://github.com/Woitzi/hearthguard/releases">Alle Versionen</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/app-de-dark.png">
    <img src="docs/app-de-light.png" alt="Übersicht von Hearthguard: drei PCs in den Gruppen Familie und Büro mit Zustand und Auslastung (Beispieldaten)" width="820">
  </picture>
</p>

<table>
  <tr>
    <td width="33%"><img src="docs/cpu-de.png" alt="Seite Prozessor mit der Auslastung der letzten Minute"><br><sub>Auslastung der letzten Minute</sub></td>
    <td width="33%"><img src="docs/store-de.png" alt="Programm-Store eines PCs"><br><sub>Programme aus der Ferne installieren</sub></td>
    <td width="33%"><img src="docs/update-de.png" alt="Laufendes Update mit Fortschrittsbalken und Protokoll"><br><sub>Updates mit Fortschritt und Protokoll</sub></td>
  </tr>
</table>

## Was es kann

| Funktion | Was sie bringt |
|---|---|
| 🖥️ **Übersicht** | Alle PCs in Gruppen: Prozessor, Grafikkarte, Arbeitsspeicher, Speicherplatz, Linux-Version, wer angemeldet ist, Neustart nötig |
| 📈 **Auslastung live** | Prozessor, Arbeitsspeicher, Grafikkarte, Speicherplatz und Netzwerk als Verlauf der letzten Minute, mit Takt und Temperatur |
| 📦 **Programme** | Ein kleiner Store je PC: Flatpaks suchen, installieren und entfernen, unter Debian und Ubuntu auch alle apt-Pakete und Snaps |
| ⬆️ **Updates** | Sehen, was neu ist, und mit Fortschrittsbalken und laufendem Protokoll installieren – für rpm-ostree, dnf, apt, Flatpak und Snap |
| 🔌 **Fernsteuerung** | Ausschalten oder neu starten, sofort oder per Timer, SSH-Konsole öffnen |
| 🌍 **Deutsch und Englisch** | App und Kommandozeile |

Alles läuft über **SSH**, ohne Cloud, Konto oder Server. Auf den verwalteten PCs muss **nichts installiert** werden.

> [!NOTE]
> Hearthguard ist noch jung. Erprobt ist es auf Bazzite, Fedora und Ubuntu. Nutzung auf eigene Verantwortung.

## Schnellstart

**1. Auf Ihrem Haupt-PC:** [AppImage herunterladen](https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage), ausführbar machen und starten:

```sh
chmod +x Hearthguard-x86_64.AppImage
./Hearthguard-x86_64.AppImage
```

**2. Auf dem PC, den Sie verwalten möchten:** SSH einschalten und die Adresse notieren.

```sh
sudo systemctl enable --now sshd    # Debian/Ubuntu: ssh statt sshd
hostname -I
```

**3. In der App:** „Gruppe hinzufügen“, dann „PC verbinden (SSH)“ – Adresse, Ihr Admin-Konto dort und dessen Passwort
eintragen. Hearthguard hinterlegt dort den SSH-Schlüssel dieses PCs und meldet sich danach ohne Passwort an.

## Passwörter und Sicherheit

- **Ansehen braucht kein Passwort:** Übersicht, Auslastung, Programmliste und die Suche nach Updates.
- **Alles andere auch nicht**, sobald ein PC mit seinem Passwort verbunden wurde: Der SSH-Schlüssel genügt ([so funktioniert das](#ohne-passwort-mit-dem-ssh-schlüssel)).
- **Ihr Haupt-PC ist der Schlüssel:** Wer dort Ihr Konto benutzen kann, kommt auch auf die verwalteten PCs.

## Ohne Passwort, mit dem SSH-Schlüssel

Das Passwort des Admin-Kontos ist je PC einmal nötig, normalerweise beim Verbinden. Damit hinterlegt Hearthguard den
SSH-Schlüssel Ihres Haupt-PCs auch für `root`; die Rechte hängen also am Schlüssel, nicht am Admin-Konto. Gespeichert wird
das Passwort nie. **Das heißt auch:** Wer Ihren Schlüssel hat, hat volle Rechte auf allen verwalteten PCs.

Lässt der SSH-Server eines PCs `root` nicht mit Schlüssel anmelden, erlaubt Hearthguard dort stattdessen per sudo-Regel genau
ein Hilfsprogramm (`/etc/hearthguard-update`), das nur Updates und Programme aus den eingerichteten Quellen installiert,
dazu Neustarten und Ausschalten. Alles andere fragt dort weiter nach dem Passwort. Beides rückgängig machen, auf jenem PC:
`sudo sh -c 'rm -f /etc/hearthguard-update /etc/sudoers.d/zz-hearthguard-update-*; sed -i /hearthguard-root/d /root/.ssh/authorized_keys'`.

### Mit eigener sudo-Regel

Wenn Sie in Hearthguard gar kein Passwort eingeben möchten, tragen Sie die Regel selbst ein (Debian, Ubuntu). Es ist dieselbe wie
bei [Kleeblatt](https://github.com/mordu646/kleeblatt); haben Sie sie dort schon, genügt das. Auf dem PC
`sudo visudo -f /etc/sudoers.d/hearthguard` ausführen und eintragen, `BENUTZER` ersetzen:

```
BENUTZER ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot
```

Den SSH-Schlüssel dort hinterlegen (`ssh-copy-id BENUTZER@PC`) und bei „PC verbinden (SSH)“ das Passwort leer lassen. Hearthguard
erkennt die Regel von selbst. Sie gilt für Updates, das Installieren und Entfernen von Paketen und den sofortigen Neustart.
Für Ausschalten und Termine („in 15 Minuten“) `, /usr/bin/systemctl poweroff, /usr/sbin/shutdown` anhängen; ist dort noch jemand
angemeldet, fragen Termine trotzdem nach dem Passwort, damit diese Person gewarnt werden kann. Flatpaks und Snaps
fragen weiter nach dem Passwort.

**Gut zu wissen:** `apt-get` kann jeden Befehl als `root` starten. Wer in dieses Konto kommt, hat also volle Rechte auf dem PC.
Rückgängig machen: `sudo rm /etc/sudoers.d/hearthguard`.

> [!WARNING]
> **Agent-Versionen 0.5.0 und 0.6.0 nicht verwenden:** Ihre Programmstart-Sperre konnte den Ziel-PC
> komplett blockieren – kein Programm startete mehr, auch nicht für den Admin. Ab 0.7.0 ist sie entfernt.
> Betroffene PCs: neu einrichten (ersetzt den Agenten) oder dort `sudo systemctl disable --now hearthguard-agent`.

## Mehr Einzelheiten

<details>
<summary><b>Die App im Einzelnen: AppImage, Autostart, PC-Seite, Konsole</b></summary>

**Als AppImage** (eine Datei, nichts zu installieren; 64-Bit-Intel/AMD, Debian 12, Ubuntu 23.04, Fedora 37 oder neuer,
`ssh` muss vorhanden sein; meldet Ubuntu/Debian `libOpenGL.so.0`: `sudo apt install libopengl0`).

**[⬇ AppImage herunterladen](https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage)** ([alle Versionen](https://github.com/Woitzi/hearthguard/releases)), dann:

```sh
chmod +x Hearthguard-x86_64.AppImage             # ausführbar machen (einmalig)
./Hearthguard-x86_64.AppImage                    # App starten
./Hearthguard-x86_64.AppImage cli status         # Kommandozeile
```

Nötig ist sie nur auf dem Haupt-PC.

Selbst bauen (braucht nur podman):

```sh
packaging/appimage.sh    # → dist/Hearthguard-x86_64.AppImage
```

Autostart: Rechtsklick auf das Symbol in der Kontrollleiste → „Bei der Anmeldung starten“. Wird die
AppImage-Datei danach verschoben, den Haken einmal aus- und wieder einschalten.

**Oder fest installieren:**

```sh
desktop/install.sh               # nach ~/.local/bin, Eintrag im Startmenü
desktop/install.sh --autostart   # zusätzlich bei der Anmeldung im Hintergrund starten
```

Die App gleicht alle 30 Sekunden ab und läuft nach dem Schließen des Fensters in der Kontrollleiste weiter.

**Aufbau:** Links stehen alle PCs, die Warnungen, die Gruppen, die Programmprofile und die Einstellungen, rechts ist immer genau eine Seite.
Eine Zeile mit „›“ öffnet eine weitere Seite, oben links geht es zurück.

**Seite eines PCs:** auf den PC klicken. *Geräteinformationen* zeigt, was eingebaut ist; *Prozessor*, *Arbeitsspeicher*,
*Grafikkarte*, *Speicherplatz* und *Netzwerk* zeigen den Verlauf der letzten Minute und genaue Werte. *Programme* ist
ein kleiner Store mit allem, was dieser PC installieren kann: Flatpaks, unter Debian und Ubuntu auch die Pakete der
Distribution und Snaps. *Updates* sucht und installiert Updates, *Einstellungen* ändert Name, Adresse, Admin-Konto und Gruppe.
Der Programmkatalog kommt vom verwalteten PC selbst; nur Vorschaubilder und die Symbole der Snaps lädt der
Haupt-PC aus dem Internet (Flathub, Ubuntu, Debian, Snap Store), wenn man sie ansieht. Unter Debian und Ubuntu findet
die Suche auch Pakete ohne Katalogeintrag, etwa `htop` oder `nginx` – selbst auf einem Server ohne Softwarecenter.
Ein Paket, das andere brauchen, wird nicht entfernt, ebenso wenig, was der PC zum Starten und
für die Verbindung braucht (Kernel, Bootloader, Netzwerk, `openssh-server`, `sudo`).

**Benutzerkonten:** auf der Seite eines PCs. Hearthguard zeigt die Konten der Personen dort, legt neue an, sperrt sie und setzt
neue Passwörter; ein sicheres Passwort ist schon eingetragen. Sperren meldet die Person sofort ab und gilt auch für
SSH-Schlüssel, die Dateien bleiben. Nicht sperren lassen sich das Konto, mit dem Hearthguard sich anmeldet, und der letzte
Administrator, der sich noch anmelden kann. Zentral verwaltete Konten (LDAP, Domäne) gehören nicht dazu.

**Sicherung (Backup):** auf der Seite eines PCs, oder „Alle sichern“ auf der Seite einer Gruppe. Jeder PC sichert seine Benutzerordner
einmal täglich von selbst, auch wenn der Haupt-PC aus ist, und holt es nach, wenn er selbst aus war. Übertragen werden nur Änderungen,
und alles wird verschlüsselt, bevor es den PC verlässt ([restic](https://restic.net), wird automatisch installiert). Ausgelassen
werden Zwischenspeicher, der Papierkorb, installierte Steam-Spiele, Container-Abbilder (nicht deren Volumes) und andere Laufwerke. Die Seite zeigt die letzte Sicherung, ihre
Größe und Fehler; nach drei Tagen ohne Sicherung kommt eine Warnung. „Dateien wiederherstellen …“ legt alles oder eine einzelne Datei
in einen neuen Ordner im Benutzerordner, auch auf einem anderen PC, z. B. einem neuen mit gleichem Kontonamen.

Das Ziel ist ein Server oder NAS mit [rest-server](https://github.com/restic/rest-server). Mit `--append-only` können die PCs nur
Sicherungen hinzufügen und nie welche löschen, Schadsoftware auf einem PC kann sie also nicht zerstören:

```
docker run -d --name rest-server --restart unless-stopped -p 8000:8000 -v /pfad/für/sicherungen:/data \
  -e OPTIONS="--append-only --private-repos" restic/rest-server
docker exec -it rest-server create_user hearthguard     # fragt nach einem neuen Passwort
```

In Hearthguard: „Neues Ziel …“, Adresse `http://SERVER:8000`, dazu dieser Benutzer und das Passwort. Mehrere Ziele zugleich sind möglich.
Gut zu wissen:
- **Bewahren Sie die Rettungsdaten** (Einstellungen → Sicherungsziele) auch im Passwortmanager auf. Geht der Haupt-PC kaputt, kann ohne die
  Schlüssel niemand die Sicherungen lesen.
- Alte Sicherungen werden noch nicht gelöscht, der Platzbedarf wächst also mit den Änderungen.
- Mit `http://` geht das Passwort des Servers unverschlüsselt durchs Netz; außerhalb des eigenen Netzes `https://` verwenden.

**Alle PCs einer Gruppe:** Auf der Seite der Gruppe stehen „Alle aktualisieren“, „Alle neu starten“ und „Alle ausschalten“, auf der Seite eines
Programms „Auf allen PCs“. Ein Fenster zeigt das Ergebnis je PC. Kommandozeile: `hearthguard gruppe-aktualisieren GRUPPE`,
`gruppe-installieren GRUPPE PROGRAMM-ID`, `gruppe-neustart GRUPPE [MINUTEN]`.

**Auslastung im Verlauf:** Auf der Seite eines PCs zeigen kleine Kurven Prozessor, Arbeitsspeicher, Netzwerk, Grafikkarte und
Speicherplatz über 10 Minuten, 24 Stunden, 7 oder 30 Tage. Die Werte speichert der Haupt-PC
(`~/.config/hearthguard/history`), solange Hearthguard dort läuft; Lücken heißen, dass nicht gemessen wurde.

**Warnungen:** Einmal pro Stunde prüft Hearthguard jeden PC und meldet: Speicherplatz fast voll (weniger als 10 % und 50 GB frei),
offene Sicherheitsupdates, einen Neustart, der seit drei Tagen aussteht, abgestürzte Dienste und PCs, die seit zwei Wochen nicht
geantwortet haben (und an fünf Tagen, an denen Hearthguard lief). Atomare Systeme wie Bazzite sagen nicht, welche Updates die Sicherheit betreffen; dort kommt eine Warnung, wenn das
System über zwei Wochen alt ist und es ein neueres gibt. Jede Warnung wird nur einmal gemeldet, Sicherheitsupdates erst nach zwei Tagen,
weil viele PCs sie selbst installieren. „Ignorieren“ blendet eine Warnung aus, bis das Problem behoben ist. Geprüft wird nur, solange
Hearthguard läuft. Kommandozeile: `hearthguard warnungen`.

**Programmprofile:** Ein Profil ist eine Liste von Programmen, die die PCs einer Gruppe haben sollen. „Büro-Standard“,
„Homeoffice“, „Lernen“ und „Kreativ“ sind schon da und lassen sich ändern. Unter „Programmprofile“ werden sie
zusammengestellt und per Schalter den Gruppen zugeordnet. Auf der Seite der Gruppe zeigt Hearthguard je PC, was fehlt, und installiert es; neue PCs der Gruppe bekommen
es auf Wunsch gleich beim Verbinden. Entfernt wird durch ein Profil nie etwas. Kommandozeile: `hearthguard profile`,
`gruppe-profil GRUPPE PROFIL`, `gruppe-pruefen GRUPPE`, `gruppe-ergaenzen GRUPPE`.

**Während eines Updates** zeigt die Seite, was aktualisiert wird, einen Fortschrittsbalken, den aktuellen Schritt und das
laufende Protokoll. Sie können die Seite verlassen; das Update läuft weiter, und das Protokoll ist bei der Rückkehr da.

**Konsole:** Je Ziel-PC öffnet „Konsole“ ein Terminal mit SSH zum Admin-Konto dieses PCs (z. B. um
dort etwas zu installieren); per Kommandozeile `hearthguard konsole GERÄT [ADMINKONTO]`.

</details>

<details>
<summary><b>Der Hearthguard-Dienst: Bildschirmzeit und Abriegeln (pausiert)</b></summary>

Hearthguard hat als Kinderschutz angefangen. Dieser Teil braucht einen Dienst auf dem Ziel-PC und ist **zurzeit
ausgeschaltet**: In der App ist er nicht zu sehen. Der Code ist noch da (`ScreenTimeEnabled` in
`internal/parent/defaults.go`), und PCs, die den Dienst schon haben, arbeiten damit weiter.

Er bringt Tageslimit, erlaubte Uhrzeiten, „+30 Min“, „Jetzt sperren“, Spielzeit je Spiel und das Abriegeln
(Installieren und Systemeinstellungen nur mit Admin-Passwort). Die Regeln gelten auch, wenn der Haupt-PC aus ist.

| | Zuhause | Im Büro |
|---|---|---|
| Eintrag | ein Kind mit einem oder mehreren PCs | eine Gruppe von PCs |
| Tageslimit, erlaubte Uhrzeiten, „Jetzt sperren“ | ja | nein |
| Nutzungs- und Spielzeiten | werden gezählt | **werden nicht erfasst** (vorhandene gelöscht) |
| Abriegeln, Ausschalten, Konsole, Auslastung, Übersicht | ja | ja |

**Admin-Zugang und Not-Aus**

- **Ein Administrator wird nie gesperrt** oder abgemeldet (Mitglied der Gruppe `wheel`, `sudo` oder `admin`), auch
  wenn das Zielkonto es erst später wird. Andere Konten als das Zielkonto werden grundsätzlich nicht angefasst. Das
  heißt auch: Für ein Konto mit Admin-Rechten gelten keine Regeln.
- **Die Einrichtung verweigert sich**, wenn sich danach kein anderes Admin-Konto an diesem PC anmelden könnte.
- **Ein Admin kann immer direkt am PC arbeiten:** dort anmelden oder im Zielkonto das Admin-Passwort eingeben,
  wenn etwas abgeriegelt ist.
- **Not-Aus** hebt alle Sperren auf, bis Sie wieder einschalten; er übersteht Neustarts und Abgleiche,
  und die Zeit währenddessen zählt nicht:
  - in der App: „Not-Aus“ je PC oder „NOT-AUS (alle)“; `hearthguard not-aus GERÄT|alle`
  - am PC: Startmenü → „Hearthguard Not-Aus“ (Admin-Passwort) oder `sudo hearthguard-agent not-aus` –
    geht ohne Netzwerk und auch, wenn der Agent hängt
  - wieder ein: derselbe Knopf oder `sudo hearthguard-agent not-aus-ende`
- `sudo hearthguard-agent status` zeigt, was am PC gerade gilt.

</details>

<details>
<summary><b>Dienst: von Hand einrichten, was installiert wird, wieder entfernen</b></summary>

Das Kind braucht ein **eigenes Konto ohne Administrator-Rechte** (nicht in `wheel`/`sudo`),
sonst gelten dafür keine Regeln. Auf dem Haupt-PC zeigt `hearthguard einrichten` den
passenden Befehl samt Schlüssel. Dann `hearthguard-agent` auf den Ziel-PC kopieren und:

```sh
sudo ./hearthguard-agent setup -user <konto> -key 'ssh-ed25519 AAAA… eltern@pc'
```

Das richtet ein:

| Was | Wo |
|---|---|
| Programm | `/usr/local/bin/hearthguard-agent` (auf Bazzite/Atomic beschreibbar) |
| Dienst | `/etc/systemd/system/hearthguard-agent.service`, gestartet |
| Konto und Geräte-ID | `/etc/hearthguard/agent.json` |
| Haupt-Schlüssel, **nur** für Hearthguard-Befehle | `/root/.ssh/authorized_keys`: `command="/usr/local/bin/hearthguard-agent ssh",restrict …` |
| root nur mit erzwungenem Befehl | `/etc/ssh/sshd_config.d/00-hearthguard.conf` |
| SSH-Dienst an, Firewall offen | `systemctl enable --now sshd`, `firewall-cmd --add-service=ssh` |

Mehrfach ausführen ist harmlos (Geräte-ID bleibt gleich). Mit `-lock` wird der PC abgeriegelt, `-unlock` hebt das
wieder auf, `-remove-admin` nimmt dem Zielkonto die Admin-Rechte.

**Wieder entfernen:** in der App „Deinstallieren“ (ein PC) oder „Alle deinstallieren“, auf der Kommandozeile
`hearthguard deinstallieren GERÄT` bzw. `hearthguard alle-deinstallieren ja`. Der Agent löscht dann Sperren, Dienst,
Einstellungen, Startmenü-Passwort und den SSH-Zugang der Haupt-App; nicht erreichbare PCs bleiben eingetragen.
Am Ziel-PC selbst geht es mit `sudo hearthguard-agent entfernen`. Der SSH-Dienst bleibt an, und entzogene
Admin-Rechte bleiben entzogen (zurückgeben: `sudo usermod -aG wheel KONTO`), ebenso ein vor 0.6.0
gesetztes Startmenü-Passwort (`sudo rm /boot/grub2/user.cfg`). Agenten vor 0.6.0 zuerst über
„PC einrichten“ aktualisieren.

</details>

<details>
<summary><b>Kommandozeile (Haupt-PC)</b></summary>

```sh
hearthguard buero-neu Buchhaltung        # Gruppe anlegen
hearthguard verbinden buero-pc Buchhaltung admin   # PC per SSH verbinden (er muss den Schlüssel schon kennen)
hearthguard status                       # alles abgleichen und anzeigen
hearthguard aus buero-pc 15 | neustart buero-pc 15 | aus-abbrechen buero-pc
hearthguard konsole buero-pc             # SSH-Konsole
```

Mit dem Dienst: `kind-neu Mia 90`, `regeln Mia 90 08:00 20:00`, `geraet-neu kinder-pc Mia`, `zeit Mia +30`,
`sperren Mia`, `freigeben Mia`.

Daten: `~/.config/hearthguard/household.json`. Tageswechsel und Sperrzeiten richten sich nach
der Zeitzone des Haupt-PCs (anders: `HEARTHGUARD_TZ=Europe/Berlin`); die Ziel-PCs übernehmen sie.

</details>

<details>
<summary><b>Dienst: was der Agent tut</b></summary>

| Ereignis | Wirkung |
|---|---|
| 5 / 1 Minute vor Ende | Desktop-Hinweis |
| Zeit aufgebraucht, Sperrzeit oder „sperren“ | Konto wird gesperrt (Ablaufdatum, wirkt auch gegen Auto-Login) und abgemeldet – bei „sperren“ sofort |
| „zeit +30“ oder „freigeben“ | Konto wird sofort wieder entsperrt |
| „aus“, „neustart“ | Hinweise 5/1 Minute vorher, dann `systemctl poweroff` bzw. `systemctl reboot` |
| Haupt-PC aus | arbeitet mit den letzten Regeln weiter (Limit, Sperrzeit, Ausschalt-Termin) |
| Zustandsdatei kaputt | sperrt vorsichtshalber, bis neue Regeln kommen |

Spiele werden über Steams Startprozess (`reaper SteamLaunch AppId=…`) erkannt.
Testen ohne Eingriffe: `hearthguard-agent run -dry-run -config … -state … -socket …` (auch ohne root).

</details>

<details>
<summary><b>Sprachen</b></summary>

Deutsch und Englisch. App, Kommandozeile und die Hinweise auf dem Ziel-PC richten sich nach der
Systemsprache. Selbst wählen: Symbol in der Kontrollleiste → „Language / Sprache“ oder `hearthguard sprache de|en|auto`.
Jeder Befehl hat auch einen englischen Namen (`hearthguard lock Mia`); beide funktionieren immer.

</details>

<details>
<summary><b>Bauen</b></summary>

```sh
desktop/build.sh          # App + Kommandozeile + Agent nach dist/ (Qt-Teil in der Distrobox, siehe Skript)
go test ./...
```

</details>

## Mitmachen und Sicherheit

Fehler und Ideen gern als Issue. Sicherheitslücken bitte nicht öffentlich,
sondern über die private Meldefunktion von GitHub („Report a vulnerability“). Bekannte Grenzen stehen
offen in [KONZEPT.md](KONZEPT.md).

## Unterstützen

Gefällt dir Hearthguard? Über einen Kaffee freue ich mich: ☕ https://buymeacoffee.com/woitzi

## Danke

Danke an [FamilyTux](https://github.com/mordu646/familytux) von mordu646 (GPL-3.0) für die Ideen zu Updates und Programmen über SSH.

Danke an [Kleeblatt](https://github.com/mordu646/kleeblatt) – ein kleiner Server-Manager für Debian
über SSH – für die Inspiration.

## Lizenz

GPL-3.0, siehe [LICENSE](LICENSE).
