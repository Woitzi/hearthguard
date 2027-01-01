<p align="center"><img src="docs/wordmark.png" alt="Hearthguard" width="640"></p>

<h3 align="center">Linux-PCs zentral verwalten – zuhause und im Büro</h3>

<p align="center"><a href="README.md">English</a> · <b>Deutsch</b></p>

<p align="center">
  <a href="LICENSE"><img src="docs/badge-license-de.svg" alt="GPL-3.0"></a>
  <img src="docs/badge-linux.svg" alt="Linux: Bazzite, Fedora, Debian, Ubuntu">
  <a href="https://buymeacoffee.com/woitzi"><img src="docs/badge-coffee.svg" alt="Buy Me a Coffee"></a>
</p>

<p align="center"><a href="https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-x86_64.AppImage"><img src="docs/download-de.svg" alt="AppImage herunterladen"></a>
<a href="https://github.com/Woitzi/hearthguard/releases/latest/download/Hearthguard-Pair-x86_64"><img src="docs/download-pair-de.svg" alt="Das kleine Koppel-Programm herunterladen"></a></p>

<p align="center">
  <a href="#schnellstart">Schnellstart</a> ·
  <a href="#warnungen">Warnungen</a> ·
  <a href="#sicherung-backup">Sicherung</a> ·
  <a href="#system-snapshots">Snapshots</a> ·
  <a href="#bildschirm-aus-der-ferne">Bildschirm</a> ·
  <a href="#dienste-und-docker">Docker</a> ·
  <a href="#benutzerkonten">Benutzerkonten</a> ·
  <a href="#gruppen-und-programmprofile">Gruppen</a> ·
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
    <td width="33%"><img src="docs/warnings-de.png" alt="Warnungen aller PCs"><br><sub>Warnungen: worum Sie sich kümmern sollten</sub></td>
    <td width="33%"><img src="docs/backup-de.png" alt="Seite Sicherung eines PCs mit zwei Zielen"><br><sub>Sicherung mit Status und Wiederherstellen</sub></td>
    <td width="33%"><img src="docs/accounts-de.png" alt="Benutzerkonten eines PCs"><br><sub>Benutzerkonten verwalten</sub></td>
  </tr>
  <tr>
    <td width="33%"><img src="docs/cpu-de.png" alt="Seite Prozessor mit der Auslastung der letzten Minute"><br><sub>Auslastung der letzten Minute</sub></td>
    <td width="33%"><img src="docs/store-de.png" alt="Programm-Store eines PCs"><br><sub>Programme aus der Ferne installieren</sub></td>
    <td width="33%"><img src="docs/update-de.png" alt="Laufendes Update mit Fortschrittsbalken und Protokoll"><br><sub>Updates mit Fortschritt und Protokoll</sub></td>
  </tr>
  <tr>
    <td width="33%"><img src="docs/pc-de.png" alt="Seite eines PCs mit Auslastung, Programmen, Diensten und Konten"><br><sub>Alles zu einem PC auf einer Seite</sub></td>
    <td width="33%"><img src="docs/docker-de.png" alt="Docker-Container eines PCs, nach Projekten geordnet"><br><sub>Docker-Container steuern und aktualisieren</sub></td>
    <td width="33%"><img src="docs/settings-de.png" alt="Einstellungen mit Haupt-PCs, VPN und Darstellung"><br><sub>Einstellungen: Haupt-PCs, VPN, hell oder dunkel</sub></td>
  </tr>
</table>

## Was es kann

| Funktion | Was sie bringt |
|---|---|
| 🖥️ **Übersicht** | Alle PCs in Gruppen: Prozessor, Grafikkarte, Arbeitsspeicher, Speicherplatz, Linux-Version, wer angemeldet ist, Neustart nötig |
| 📈 **Auslastung live** | Prozessor, Arbeitsspeicher, Grafikkarte, Speicherplatz und Netzwerk als Verlauf der letzten Minute, mit Takt und Temperatur |
| 📦 **Programme** | Ein kleiner Store je PC: Flatpaks suchen, installieren und entfernen, unter Debian, Ubuntu und Fedora auch alle Pakete der Distribution (apt, dnf), dazu Snaps, Docker, eine Auswahl für Server und eigene Dateien |
| ⬆️ **Updates** | Sehen, was neu ist, und mit Fortschrittsbalken und laufendem Protokoll installieren – für rpm-ostree, dnf, apt, Flatpak und Snap |
| ⚠️ **Warnungen** | Speicherplatz fast voll, Sicherheitsupdates offen, Neustart überfällig, Dienst abgestürzt, Sicherung fehlt, PC lange nicht gesehen |
| 💾 **Sicherung (Backup)** | Jeder PC sichert täglich seine Benutzerordner, verschlüsselt, auf Ihren eigenen Server oder Ihr NAS, eine Hetzner Storage Box (SFTP), Nextcloud oder S3; mit Status und Wiederherstellen. **Ganze PCs** lassen sich auf eine leere Festplatte zurückspielen (Debian, Ubuntu); auf einem rest-server werden alte Sicherungen auf Wunsch jede Woche gelöscht |
| 🔗 **Verbinden per Code** | Der andere PC zeigt einen Code, Sie geben ihn ein – ohne Terminal, ohne Passwort am Haupt-PC |
| 📸 **System-Snapshots** | Das System vor einem Update festhalten und zurückkehren, wenn es schiefgeht (btrfs, z. B. Fedora) |
| ⚙️ **Dienste und Docker** | Abgestürzte Dienste sehen und neu starten, Protokolle lesen, Container steuern und über Docker Compose aktualisieren |
| 👤 **Benutzerkonten** | Konten anlegen und sperren, neues Passwort setzen |
| 🏡 **Homeoffice** | PCs außerhalb Ihres Netzes über ein eigenes VPN (WireGuard) oder das Ihres Routers verwalten |
| 🖥️ **Bildschirm** | Den Bildschirm eines PCs sehen und steuern, wenn die Person dort zustimmt |
| 🏢 **Gruppen** | Alle PCs einer Gruppe aktualisieren, sichern, neu starten oder ausschalten; Programmprofile legen fest, was jeder PC haben soll |
| 🔌 **Fernsteuerung** | Ausschalten oder neu starten, sofort oder per Timer, SSH-Konsole öffnen |
| 👑 **Haupt-PCs** | Den [Haupt-PC selbst mitverwalten](#den-haupt-pc-selbst-verwalten), ohne SSH; ein [zweiter Haupt-PC](#ein-zweiter-haupt-pc) übernimmt alles mit einem Code |
| 🌗 **Hell und dunkel** | Wie der Desktop oder fest eingestellt |
| 🌍 **Deutsch und Englisch** | App und Kommandozeile |

<p align="center"><img src="docs/how-de.svg" alt="Ihr Haupt-PC verwaltet die anderen PCs über SSH; sie sichern auf Ihren Server oder Ihr NAS und können dort nichts löschen" width="820"></p>

Alles läuft über **SSH**, ohne Cloud, Konto oder Server. Auf den verwalteten PCs muss **nichts installiert** werden.
Nur die Sicherung braucht mehr: einen Server, ein NAS oder Cloud-Speicher als Ziel und das Programm restic, das Hearthguard dort von selbst installiert.

> [!NOTE]
> Hearthguard ist noch jung. Erprobt ist es auf Bazzite, Fedora, Debian und Ubuntu. Nutzung auf eigene Verantwortung.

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

**Noch einfacher:** Schritt 2 und 3 gehen auch [mit einem Code](#pc-per-code-verbinden), ohne Terminal und ohne Passwort am Haupt-PC.

**Und dann?** Ein Klick auf einen PC öffnet seine Seite. [Richten Sie die Sicherung ein](#sicherung-backup), und schauen Sie ab und zu in die [Warnungen](#warnungen).

## PC per Code verbinden

1. **Auf dem PC, den Sie verwalten möchten,** das kleine Programm `Hearthguard-Pair-x86_64` starten (etwa 7 MB, vorher ausführbar machen) und „Weiter“ wählen.
   Nach Ihrem Admin-Passwort zeigt es einen Code wie `ABCD-EFGH`. Das AppImage kann das auch: „Diesen PC verwalten lassen“, auf der Startseite oder in den Einstellungen.
2. **Auf Ihrem Haupt-PC** in der Gruppe „PC per Code verbinden“ wählen und ihn eingeben. Hearthguard sucht den anderen PC selbst in Ihrem Netz;
   findet es ihn nicht, geben Sie auch die Adresse ein, die unter dem Code steht.

<p align="center"><img src="docs/code-de.png" alt="Fenster mit dem Code, der am Haupt-PC eingegeben wird" width="480"></p>

Danach wird er wie jeder andere PC über SSH verwaltet, und nichts fragt nach einem Passwort. Das kleine Programm hat dann ausgedient: Nichts davon läuft weiter, Sie können es löschen.

**Was auf jenem PC passiert:** SSH wird eingeschaltet (und von firewalld oder ufw durchgelassen), und der SSH-Schlüssel Ihres Haupt-PCs wird für das Admin-Konto und für `root` hinterlegt, [wie unten beschrieben](#ohne-passwort-mit-dem-ssh-schlüssel).
Installiert wird nichts; nur wenn auf Fedora, Debian oder Ubuntu der SSH-Server fehlt, kommt `openssh-server` dazu. Bazzite bringt ihn mit. Schließen Sie
das Fenster, ohne zu verbinden, sind SSH und Firewall wieder wie vorher.

**Warum das sicher ist:**

- Ein Code gilt für **eine Verbindung, 10 Minuten und 5 Versuche**. Port 47148 ist nur offen, solange er angezeigt wird.
- **Beide Seiten beweisen** einander, dass sie den Code kennen, und der Beweis passt nur zu genau dieser Verbindung. Wer dazwischen sitzt und alles weiterreicht, kommt nicht weiter.
- Der Haupt-PC erfährt so auch den **SSH-Host-Schlüssel** und muss dem ersten Kontakt nicht blind vertrauen.
- Übertragen werden nur öffentliche Schlüssel und der Name des Kontos, kein Passwort.

Das kleine Programm öffnet seine Fenster mit `kdialog` oder `zenity`, die KDE und GNOME meist mitbringen; fehlen beide, zeigt es den Code in einem Terminal.

Auf der Kommandozeile: dort `hearthguard code-zeigen`, hier `hearthguard koppeln GRUPPE CODE [ADRESSE]`. Einen PC, dessen SSH-Server nicht Port 22 benutzt, verbinden Sie von Hand.

## Den Haupt-PC selbst verwalten

*Einstellungen* → *Diesen PC verwalten*. Danach steht er in der Liste wie die anderen, mit Programmen, Updates, Diensten, Docker, Benutzerkonten und Warnungen.

- **Ohne SSH:** Hearthguard arbeitet direkt auf dem PC. Der SSH-Server muss nicht laufen, und root bekommt keinen Schlüssel.
- **Passwort:** Mit Ihrem Passwort brauchen Updates und Programme danach keines mehr. Andere Programme in Ihrem Konto können solche Installationen dann auch starten. Für alles andere mit Admin-Rechten fragt Hearthguard einmal, bis es beendet wird.
- **Was fehlt:** Bildschirm und Homeoffice-VPN. Ein zweiter Haupt-PC bekommt diesen Eintrag nicht; verbinden Sie den PC dort [mit einem Code](#pc-per-code-verbinden).

**Hell oder dunkel:** *Einstellungen* → *Darstellung*. Ab Werk richtet sich Hearthguard nach dem Desktop.

## Ein zweiter Haupt-PC

Ein neuer Haupt-PC kann alles vom aktuellen übernehmen und direkt weiterarbeiten.

1. **Am neuen Haupt-PC** „Von anderem Haupt-PC übernehmen“ wählen, auf der leeren Startseite oder in den Einstellungen. Er zeigt einen Code.
2. **Am aktuellen Haupt-PC** in den Einstellungen „Zweiter Haupt-PC“ einschalten und den Code eingeben. Beide PCs müssen im selben Netz sein.

**Übertragen werden** Gruppen, PCs, Programmprofile, VPN, die Sicherungsziele mit Zugangsdaten und Schlüsseln, die SSH-Geräteschlüssel der PCs und
die Verläufe. Danach trägt der aktuelle Haupt-PC den öffentlichen Schlüssel des neuen auf allen PCs ein. Ausgeschaltete folgen, sobald sie antworten
und Hearthguard läuft; bis dahin zeigt der neue sie als wartend an.

**Nicht übertragen werden** der private SSH-Schlüssel (jeder Haupt-PC hat seinen eigenen), Admin-Passwörter (Hearthguard speichert sie nie), Einträge in
`~/.ssh/config` und PCs mit dem Hearthguard-Dienst, der nur einem Haupt-PC gehorcht. Betroffene PCs nennt Hearthguard vorher.

- **Änderungen nur an einem der beiden machen.** Sie gleichen sich nicht ab. „Erneut übertragen …“ bringt den anderen mit einem neuen Code auf den Stand; was
  dort an übertragenen PCs, Gruppen und Profilen geändert wurde, wird ersetzt. Was nur jener PC kennt, bleibt, und kein Schlüssel einer Sicherung wird je
  überschrieben. Seine Einstellungen von vorher liegen in `~/.config/hearthguard/household-before-transfer.json`.
- **Alte Sicherungen löschen** bleibt Aufgabe des aktuellen Haupt-PCs; auf dem neuen ist es aus.
- **Wieder ausschalten** nimmt den Schlüssel des zweiten Haupt-PCs auf allen PCs zurück und beendet seine offenen Verbindungen. Die Zugangsdaten der
  Sicherungsziele kennt er weiterhin: Ist er verloren oder gestohlen, bitte auch diese Passwörter ändern.

Der Code funktioniert [wie oben beschrieben](#pc-per-code-verbinden), die Zugangsdaten werden aber erst gesendet, wenn der neue PC bewiesen hat, dass er den Code
kennt. Ein Code für das eine gilt nie für das andere.

## Warnungen

Einmal pro Stunde prüft Hearthguard jeden PC und zeigt, worum Sie sich kümmern sollten:

| Warnung | Wann sie erscheint |
|---|---|
| Speicherplatz fast voll | weniger als 10 % und weniger als 50 GB frei |
| Sicherheitsupdates | sie sind offen; benachrichtigt wird nach zwei Tagen, weil viele PCs sie von selbst installieren |
| System ist alt | bei Atomic-Systemen wie Bazzite, die nicht verraten, was die Sicherheit betrifft: über zwei Wochen alt, und es gibt eine neuere Version |
| Neustart überfällig | ein installiertes Update wartet seit drei Tagen darauf |
| Dienst abgestürzt | mit dem Befehl, der den Grund zeigt |
| Keine Sicherung | seit drei Tagen keine erfolgreiche Sicherung |
| PC nicht gesehen | seit zwei Wochen keine Antwort, an mindestens fünf Tagen, an denen Hearthguard lief |

Benachrichtigt wird jede Warnung nur einmal. „Ignorieren“ blendet sie aus, bis das Problem behoben ist. **Geprüft wird nur, solange
Hearthguard** auf Ihrem Haupt-PC **läuft**; dafür gibt es in den Einstellungen „Bei der Anmeldung starten“.

## Sicherung (Backup)

Jeder PC sichert seine Benutzerordner **einmal täglich von selbst**, auch wenn Ihr Haupt-PC aus ist. War der PC selbst aus, holt er es nach.
Übertragen werden nur Änderungen, und alles wird verschlüsselt, bevor es den PC verlässt. Die Arbeit macht [restic](https://restic.net).

**Ausgelassen** werden Zwischenspeicher, der Papierkorb, installierte Steam-Spiele, Container-Abbilder (nicht deren Volumes) und andere Laufwerke.

### 1. Das Ziel wählen

| Ziel | Gut zu wissen |
|---|---|
| **Eigener Server oder NAS** mit [rest-server](https://github.com/restic/rest-server) | am sichersten: Die PCs können Sicherungen hinzufügen, aber nie welche löschen |
| **Hetzner Storage Box** oder ein anderer Server mit SSH (**SFTP**) | außer Haus, also auch bei Brand und Diebstahl sicher |
| **Nextcloud** | die eigene oder eine gemietete |
| **S3-Cloud-Speicher** | Hetzner Object Storage, Backblaze B2, Wasabi, MinIO, Amazon … |

Mehrere zugleich sind möglich, zum Beispiel das NAS und eine Storage Box.

> [!WARNING]
> Bei SFTP, Nextcloud und S3 könnte Schadsoftware, die auf einem PC volle Rechte hat, die Sicherungen dort auch **löschen**. Lesen kann sie trotzdem niemand.
> Davor schützt ein zweites Ziel oder ein [Snapshot der Storage Box](#1-das-ziel-wählen).

<details>
<summary><b>Eigener Server oder NAS: rest-server mit Docker</b></summary>

```sh
docker run -d --name rest-server --restart unless-stopped -p 8000:8000 -v /pfad/für/sicherungen:/data \
  -e OPTIONS="--append-only --private-repos" restic/rest-server
docker exec -it rest-server create_user hearthguard     # fragt nach einem neuen Passwort
```

Der neue Benutzer gilt nach etwa einer halben Minute.

- `--append-only`: Die PCs können Sicherungen hinzufügen, aber **nie welche löschen**. Ein Verschlüsselungstrojaner auf einem PC kann dessen Sicherungen nicht zerstören. Hearthguard prüft das und warnt, wenn die Option fehlt.
- `--private-repos`: Ein Benutzer kommt nur an den Ordner mit seinem eigenen Namen.

</details>

<details>
<summary><b>rest-server unter Unraid</b></summary>

1. *Docker* → *Add Container*, Name `rest-server`, Repository `restic/rest-server`.
2. Dreimal *Add another Path, Port, Variable …*:
   - Port: Container Port `8000`, Host Port `8000` (oder ein anderer freier)
   - Path: Container Path `/data`, Host Path z. B. `/mnt/user/backups/hearthguard`
   - Variable: Key `OPTIONS`, Value `--append-only --private-repos`
3. *Apply*, dann auf das Symbol des Containers klicken → *Console* und `create_user hearthguard` eingeben. Er fragt nach einem neuen Passwort.

</details>

<details>
<summary><b>Hetzner Storage Box oder ein anderer Server mit SFTP</b></summary>

1. In der Hetzner-Konsole die Storage Box öffnen und *SSH-Support* und *Externe Erreichbarkeit* einschalten. Bei einem eigenen Server genügt SSH.
2. Am besten für Hearthguard einen **Unterbenutzer** mit eigenem Ordner anlegen, dann kommen die PCs dort an nichts anderes heran.
3. In Hearthguard: Adresse `u12345.your-storagebox.de`, Benutzer und Passwort wie bei Hetzner angezeigt. Den Port einer Storage Box (23) trägt Hearthguard selbst ein; bei anderen Servern `SERVER:PORT`, falls es nicht 22 ist.

Bleibt das Passwort leer, legt Hearthguard einen SSH-Schlüssel an und zeigt die Zeile, die am Server in `.ssh/authorized_keys` gehört.
Der Ordner beginnt im Benutzerordner; mit einem `/` davor beginnt er ganz oben.

**Empfohlen: Snapshots der Storage Box.** Ein Snapshot hält die ganze Box so fest, wie sie ist. Die PCs können ihn nicht löschen, Ihre Sicherungen überstehen
es also auch, wenn Schadsoftware sie löscht. In Hearthguard: *Einstellungen* → *Sicherungsziele* → auf die Box klicken → *Snapshots der Storage Box …*. Dort legen
Sie einen von Hand an oder schalten *Täglich einen* ein; Hetzner macht das dann von selbst, auch wenn Ihr Haupt-PC aus ist, und behält die letzten (bis zu 10).

- Nötig ist ein **API-Token**: Hetzner-Konsole → Projekt mit der Storage Box → *Sicherheit* → *API-Tokens* → *Token generieren*, mit *Lesen & Schreiben*.
- Der Token liegt nur auf Ihrem Haupt-PC, nie auf den verwalteten PCs. Er gilt für alles in diesem Projekt, geben Sie der Box also ein eigenes.
- Snapshots brauchen Platz auf der Box. Zurück zu einem geht es in der Hetzner-Konsole; alles danach Gesicherte ist dann weg.

</details>

<details>
<summary><b>Nextcloud</b></summary>

1. In der Nextcloud: *Einstellungen* → *Sicherheit* → *Neues App-Passwort erstellen*. Am besten einen **eigenen Nextcloud-Benutzer** dafür nehmen, denn mit dem App-Passwort kommt man an alle seine Dateien.
2. In Hearthguard: Adresse `https://cloud.example.org`, dazu Benutzer und App-Passwort, wie dort angezeigt.

**Gleicht ein PC diese Nextcloud ab**, nehmen Sie den Ordner `hearthguard` dort aus dem Abgleich, sonst lädt dieser PC alle Sicherungen herunter. Die Verbindung
macht [rclone](https://rclone.org), das Hearthguard von selbst installiert.

</details>

<details>
<summary><b>S3-Cloud-Speicher</b></summary>

Beim Anbieter einen Bucket und einen Zugriffsschlüssel anlegen. In Hearthguard: die Adresse des Anbieters (z. B. `https://fsn1.your-objectstorage.com`), den Bucket,
auf Wunsch mit Ordner (`BUCKET/ORDNER`), und beide Teile des Schlüssels.

</details>

### 2. In Hearthguard einschalten

- **Ein PC:** Seite des PCs → *Sicherung* → *Sichern nach …* → *Neu: …*
- **Eine ganze Gruppe:** Seite der Gruppe → *Alle sichern*

Adresse (bei rest-server `http://SERVER:8000`), Benutzer und Passwort eintragen. Die erste Sicherung startet sofort und kann eine Weile dauern.

**Sicherungen mit Namen:** auf der Seite *Sicherung* das Ziel anklicken → *Jetzt sichern mit Namen …*, zum Beispiel „vor dem Umzug“. Beim Wiederherstellen finden Sie sie unter diesem Namen.

**Fortschritt:** Während gesichert wird, zeigt die Seite einen Balken mit den GB und der Restzeit. Am Anfang kann er springen, weil noch gezählt wird. Danach steht dort, wie viel davon neu übertragen wurde.

**Auswählen, was gesichert wird:** auf der Seite *Sicherung* das Ziel anklicken → *Auswählen, was gesichert wird …*. Dort wählen Sie Konten, Ordner wie *Videos*, Steam-Spiele, Ordner des Systems wie `/etc` und `/srv`,
Docker-Volumes und beliebige eigene Ordner, mit ihrer Größe. Ohne Auswahl werden alle Benutzerordner gesichert, auf einem Server ohne andere Konten der von root.

- Festplatten, die in einem gewählten Ordner eingehängt sind, kommen mit. Fehlt eine später, steht das auf der Seite *Sicherung*. Btrfs-Subvolumes darin bitte einzeln hinzufügen.
- *Container kurz anhalten* sichert erst alles im laufenden Betrieb und dann noch einmal das Geänderte, während die Container mit Daten in den gewählten Ordnern stillstehen, höchstens zehn Minuten. So bleiben Datenbanken heil. Dabei entstehen zwei Stände, der neuere ist der bessere.
- Zurück kommen Ordner außerhalb der Benutzerordner über *Dateien wiederherstellen …* → Konto *Andere Ordner*. Sie landen im Benutzerordner von root, nichts wird überschrieben.

### 3. Rettungsdaten aufbewahren

> [!IMPORTANT]
> *Einstellungen* → *Sicherungsziele* → auf das Ziel klicken → *Rettungsdaten anzeigen*. Legen Sie diese Daten in Ihren Passwortmanager.
> Geht Ihr Haupt-PC kaputt, **kann ohne diese Schlüssel niemand die Sicherungen lesen**.

### Dateien zurückholen

Seite des PCs → *Sicherung* → *Dateien wiederherstellen …*: Sicherung und Konto wählen, dazu eine Datei, einen Ordner oder alles. Die Dateien kommen in
einen **neuen Ordner** im Benutzerordner, nichts wird überschrieben. Das geht auch auf einem anderen PC, zum Beispiel einem neuen mit gleichem Kontonamen.
Probieren Sie es einmal aus, bevor Sie es brauchen.

<details>
<summary><b>Ohne Hearthguard, nur mit restic</b></summary>

Mit den Werten aus den Rettungsdaten. Sicherungen des ganzen PCs tragen das Kennzeichen `hearthguard-system`; statt `latest` am besten die Kennung aus der Liste nehmen:

```sh
export RESTIC_PASSWORD='SCHLÜSSEL'
restic -r REPOSITORY snapshots
restic -r REPOSITORY restore latest --target ./wiederhergestellt
```

- **rest-server:** Das Passwort kommt in die Adresse: `rest:http://hearthguard:PASSWORT@SERVER:8000/…`. Sonderzeichen müssen wie in Webadressen geschrieben werden (`@` als `%40`).
- **SFTP:** restic fragt nach dem Passwort. Einen SSH-Schlüssel als Datei ablegen und für diesen Server in `~/.ssh/config` eintragen.
- **S3:** vorher `export AWS_ACCESS_KEY_ID=… AWS_SECRET_ACCESS_KEY=…`.
- **Nextcloud:** vorher mit `rclone config` eine WebDAV-Verbindung namens `HG` anlegen (Adresse `https://cloud.example.org/remote.php/dav/files/BENUTZER/`).

</details>

### Alte Sicherungen löschen (rest-server)

Ohne das behält der Server jede Sicherung. Ist es eingerichtet, bleiben: **alles aus den letzten 7 Tagen**, danach die letzte Sicherung jeder Woche für **4 Wochen** und jedes Monats
für **6 Monate**, dazu **alle Sicherungen mit Namen**. Die Sicherungen des ganzen PCs zählen getrennt.

Die PCs können weiterhin nichts löschen. Dafür braucht es einen **zweiten rest-server** für denselben Ordner, dessen Passwort nur Ihr Haupt-PC kennt:

```sh
docker run -d --name rest-server-delete --restart unless-stopped -p 8001:8000 -v /pfad/für/sicherungen:/data \
  -e PASSWORD_FILE=/data/.htpasswd-delete -e OPTIONS="--private-repos" restic/rest-server
docker exec -it rest-server-delete create_user hearthguard     # derselbe Benutzer, aber ein ANDERES Passwort
```

Unter Unraid legen Sie einen zweiten Container wie den ersten an: ein freier Host Port, **derselbe** Host Path, `OPTIONS` nur mit `--private-repos` und eine weitere Variable
`PASSWORD_FILE` mit dem Wert `/data/.htpasswd-delete`. Danach `create_user hearthguard` in der Konsole dieses Containers.

Dann in Hearthguard: *Einstellungen* → *Sicherungsziele* → auf das Ziel klicken → *Alte Sicherungen löschen …*. Dort die Adresse des zweiten Servers und sein Passwort eintragen.
Hearthguard **zeigt zuerst, was gelöscht würde**, und fragt nach. Danach passiert es jede Woche, solange Hearthguard auf Ihrem Haupt-PC läuft.

<p align="center"><img src="docs/clean-de.png" alt="Liste der alten Sicherungen, die gelöscht würden, je PC" width="540"></p>

- Einen Zugang, den auch die PCs benutzen könnten, lehnt Hearthguard ab.
- Sicherungen, die Schadsoftware mit einem alten Datum anlegt, verdrängen die echten nicht: Es zählt, wann Ihr Haupt-PC eine Sicherung zum ersten Mal gesehen hat.
- Wer einen PC monatelang beherrscht, füllt dessen Sicherungen trotzdem mit eigenen Daten. Machen Sie ab und zu eine Sicherung mit Namen, die wird nie gelöscht.
- Bei SFTP, Nextcloud und S3 löscht Hearthguard noch keine alten Sicherungen.

### Ganzen PC sichern und zurückspielen

Seite des PCs → *Sicherung* → auf das Ziel klicken → *Auch den ganzen PC sichern …*. Zusätzlich zu den Benutzerordnern kommen dann täglich System, Programme
und Einstellungen mit. Jede Sicherung ist ein Stand außerhalb des PCs, zu dem er zurückkehren kann, auch auf einer neuen Festplatte.

**Zurückspielen**

1. Den PC von einem USB-Stick mit Ubuntu starten („Ubuntu ausprobieren“; bei einer VM vom ISO) und mit dem Netzwerk verbinden.
2. Dort im Terminal `sudo apt update; sudo apt install -y openssh-server; sudo passwd $USER; hostname -I` eingeben. Das erlaubt den Zugriff über SSH und zeigt die Adresse.
3. Am Haupt-PC: *Einstellungen* → *Sicherungsziele* → *Ganzen PC zurückspielen …*, Stand und Festplatte wählen und den Namen des PCs eintippen.

> [!WARNING]
> Die gewählte Festplatte wird dabei **vollständig gelöscht**.

- **Geht bisher mit** Debian, Ubuntu und Verwandten, die mit UEFI starten und das Dateisystem ext4 nutzen. Bei verschlüsselten Platten, LVM, RAID, mehreren Systemen auf einer Platte oder Bazzite lehnt Hearthguard mit einem Hinweis ab.
- Eine kleinere Festplatte genügt, wenn die Daten darauf passen; eine größere wird ganz genutzt.
- Gesichert wird bei laufendem PC. Datenbanken, die gerade schreiben, sollten zusätzlich einen eigenen Export haben.
- Daten auf weiteren Festplatten sind nicht dabei; Hearthguard zeigt an, welche Ordner das betrifft.
- Nicht dabei sind Zwischenspeicher, Papierkörbe und installierte Steam-Spiele.

**Bisherige Grenzen:** Mit `http://` geht das
Passwort des Servers unverschlüsselt durchs Netz; außerhalb des eigenen Netzes `https://` verwenden.

## System-Snapshots

Seite eines PCs → *System-Snapshots*. Ein Snapshot hält das System so fest, wie es ist: Programme, deren Einstellungen und Daten außerhalb der Benutzerordner.
Geht ein Update schief, startet *Dorthin zurückkehren …* den PC mit dem alten Stand neu. Die Benutzerordner bleiben, wie sie sind, und auch der jetzige Stand
bleibt als Snapshot erhalten, Sie können also wieder vor.

- **Von Hand**, auf Wunsch mit Namen, oder automatisch **vor jedem Update**, das Hearthguard installiert (die letzten 5 bleiben).
- **Nur mit dem Dateisystem btrfs**, dem Standard bei Fedora. Debian und Ubuntu nutzen normalerweise ext4, dort geht es nicht; Hearthguard sagt das dann.
- **Bazzite und andere Atomic-Systeme** heben die vorige Version von selbst auf: in der Konsole `rpm-ostree rollback`, dann neu starten.
- Hearthguard lehnt das Zurückkehren ab, wenn der PC danach nicht richtig starten würde (kein passender Kernel mehr da) oder Daten verloren gingen (Docker mit btrfs, virtuelle Maschinen).
- Auch Daten außerhalb der Benutzerordner, z. B. von Datenbanken, gehen zurück, ebenso eine Sicherung, die erst nach dem Snapshot in Hearthguard eingerichtet wurde: dann neu einschalten.
- Benutzerkonten, Passwörter und Sperren bleiben, wie sie jetzt sind. Wer gesperrt wurde, kommt also nicht wieder hinein.
- Ein Snapshot liegt auf derselben Festplatte. **Er ersetzt keine Sicherung.**

## Bildschirm aus der Ferne

Einen PC öffnen und *Bildschirm sehen und steuern* wählen. Wer dort sitzt, wird gefragt; erst nach *Erlauben* sehen Sie das Bild und können Tastatur und Maus benutzen. Auf dem PC muss dafür nichts vorbereitet werden.

- **Nie heimlich:** Oben auf dem Bildschirm steht dort eine rote Leiste, solange Sie verbunden sind. *Beenden* darauf trennt sofort, ebenso jedes andere Schließen der Leiste.
- **Niemand angemeldet:** Dann kann niemand zustimmen, also kommen Sie nicht hinein. In den Einstellungen eines PCs können Sie es für diesen Fall erlauben, zum Beispiel um sich dort anzumelden. Melden Sie sich über den geöffneten Bildschirm selbst dort an, kommt das Bild einfach wieder, mit der roten Leiste. Meldet sich jemand anderes an, stoppt es, bis diese Person zustimmt.
- **Wenig Verzögerung:** Das Bild kommt direkt von der Grafikkarte und läuft als H.264-Video durch die vorhandene SSH-Verbindung, auch übers VPN.
- **Was nicht geht:** BIOS, Bootmenü und das Passwort einer verschlüsselten Platte kommen vor Linux und brauchen ein Hardware-KVM. Es läuft mit AMD, Intel und NVIDIA (mit Kernel Mode Setting des Treibers, heute üblich) auf 64-Bit-PCs und braucht eine Oberfläche mit X11 oder Xwayland (KDE, GNOME und die meisten anderen). Ton wird nicht übertragen.
- **Was dort bleibt:** zwei kleine Programme in `/var/lib/hearthguard-screen`, die nur laufen, solange Sie verbunden sind. Das Systemprotokoll hält fest, wer verbunden war (`journalctl -t hearthguard-screen`).

## VPN fürs Homeoffice

Damit verwaltet Hearthguard auch PCs, die nicht in Ihrem Netz stehen. Sie verbinden sich von sich aus mit einem Ihrer PCs, der immer läuft (dem *Server*), und Hearthguard erreicht sie darüber. Es nutzt WireGuard; fehlt es, wird es installiert.

1. Den PC verbinden, der der Server werden soll. Dann *Einstellungen* → *VPN einrichten …*: Server und die Adresse Ihres Netzes im Internet eintragen (feste IP oder DynDNS).
2. In Ihrem Router den angezeigten UDP-Port (51830) an den Server weiterleiten. Das kann Hearthguard nicht für Sie erledigen.
3. *Homeoffice* bei jedem PC einschalten, der hinausgeht, solange er noch in Ihrem Netz ist.

Gut zu wissen:

- **Nur zum Verwalten:** Diese PCs bekommen keinen Zugriff auf Ihr Netz, auf den Server oder aufeinander. Ihr übriger Internetverkehr läuft nicht durchs VPN. Sicherungen auf ein NAS in Ihrem Netz laufen deshalb erst wieder, wenn der PC zurück ist.
- Jeder PC erzeugt seinen privaten Schlüssel selbst, und der Schlüssel verlässt ihn nie. Im Homeoffice muss am Router nichts geändert werden.
- **PC verloren?** *Homeoffice* ausschalten: Der Server lässt ihn nicht mehr hinein, auch wenn der PC selbst nicht erreichbar ist.
- Der Server braucht eine öffentliche Adresse. Bei Anschlüssen ohne eigene IPv4-Adresse (DS-Lite) geht es nur über IPv6.
- **Ihr Router hat schon ein WireGuard-VPN** (UniFi, FRITZ!Box …)? Dann brauchen Sie weder Server noch Portfreigabe. Wählen Sie unter *Einstellungen* → *VPN einrichten …* den Punkt *Auf meinem Router* und tragen Sie einmal seine Adresse ein. Für jeden PC legen Sie im Router einen eigenen Client an, laden dessen Datei (`.conf`) herunter, schalten in Hearthguard *Homeoffice* für den PC ein und wählen diese Datei aus. Das VPN bleibt dann an, aber nur zum Verwalten: Was der PC sonst im Internet macht, läuft nicht darüber, und auch im eigenen Netz stört es nicht. Was der PC erreichen darf, bestimmen die Regeln Ihres Routers. Die Datei enthält den privaten Schlüssel des PCs; Hearthguard bewahrt sie nicht auf und bietet an, sie danach zu löschen.
- Kommandozeile: `hearthguard vpn-server GERÄT ADRESSE [PORT]`, `vpn-router ADRESSE[:PORT]`, `vpn-an GERÄT [DATEI]`, `vpn-aus GERÄT`, `vpn`, `vpn-beenden ja`.

## Dienste und Docker

*Dienste* auf der Seite eines PCs zeigt, was im Hintergrund läuft, abgestürzte Dienste zuerst. Sie können sie neu starten, beenden und starten, dauerhaft ausschalten und ihr Protokoll lesen. Systemdienste sind ausgeblendet, bis Sie das Häkchen entfernen. SSH, Netzwerk, Anmeldung und die Dienste von Hearthguard selbst lassen sich hier nicht ändern: Ohne sie käme vielleicht niemand mehr auf den PC.

*Docker* erscheint nur, wo es installiert ist. Die Container sind nach ihrem Compose-Projekt geordnet und lassen sich neu starten, beenden, starten und aktualisieren: einzeln, je Projekt oder alle auf einmal.

- **Nach Updates suchen** fragt die Registrys von diesem PC aus und lädt nichts herunter. Abbilder aus Registrys mit Anmeldung oder im eigenen Netzwerk lassen sich nicht prüfen; zum Aktualisieren muss root auf dem PC dort angemeldet sein.
- **Aktualisieren** lädt das neueste Abbild und legt den Container aus seiner Compose-Datei neu an. Was er in Volumes oder Ordnern des PCs gespeichert hat, bleibt, alles andere darin geht verloren; Container ganz ohne Speicherort nennt Hearthguard vorher. Manche Programme stellen dabei ihre Daten um und können nicht mehr zurück, machen Sie deshalb vorher eine Sicherung. Die alten Abbilder bleiben auf dem PC.
- Vorher vergleicht Hearthguard die Compose-Datei mit dem laufenden Container. Passen sie nicht mehr zusammen, fragt es, bevor es die Datei anwendet.
- Nicht von hier aus aktualisieren lassen sich Container, die ohne Compose gestartet oder auf dem PC selbst gebaut wurden, die beendet sind oder mehrfach laufen.
- Container, die das Netzwerk eines anderen nutzen, werden mit ihm zusammen neu gestartet.
- Kommandozeile: `hearthguard dienste GERÄT [alle]`, `dienst GERÄT neustart|beenden|starten|an|aus|protokoll NAME`, `docker GERÄT [updates]`, `docker GERÄT neustart|beenden|starten|aktualisieren|protokoll NAME|PROJEKT|alle`.

## Benutzerkonten

Seite eines PCs → *Benutzerkonten*. Hearthguard zeigt, wer dort ein Konto hat und wer Administrator, angemeldet oder gesperrt ist.

- **Neues Konto:** Ein sicheres Passwort ist schon eingetragen. Es wird zum Weitergeben noch einmal angezeigt, Hearthguard speichert es nicht.
- **Sperren:** Die Person wird sofort abgemeldet, nicht Gespeichertes geht verloren. Es gilt auch für SSH-Schlüssel. Die Dateien bleiben.
- **Neues Passwort**, auf Wunsch mit der Pflicht, es bei der nächsten Anmeldung zu ändern.

Nicht sperren lassen sich das Konto, mit dem Hearthguard sich anmeldet, und der letzte Administrator, der sich noch anmelden kann. Zentral
verwaltete Konten (LDAP, Domäne) gehören nicht dazu, und löschen lassen sich Konten noch nicht.

## Gruppen und Programmprofile

<p align="center"><img src="docs/group-de.png" alt="Seite einer Gruppe mit Aktionen für alle ihre PCs" width="640"></p>

**Alle PCs auf einmal:** Auf der Seite einer Gruppe stehen „Alle aktualisieren“, „Alle sichern“, „Alle neu starten“ und „Alle ausschalten“, auf der Seite
eines Programms „Auf allen PCs“. Ein Fenster zeigt das Ergebnis je PC; einer, der nicht antwortet, hält die anderen nicht auf.

**Programmprofile:** eine Liste von Programmen, die alle PCs einer Gruppe haben sollen. „Büro-Standard“, „Homeoffice“, „Lernen“ und „Kreativ“
sind von Anfang an da und lassen sich ändern. Hearthguard zeigt, was auf jedem PC fehlt, und installiert es; neue PCs der Gruppe können
es gleich beim Verbinden bekommen. Wegen eines Profils wird nie etwas entfernt.

## Passwörter und Sicherheit

- **Ansehen braucht kein Passwort:** Übersicht, Auslastung, Programmliste und die Suche nach Updates.
- **Alles andere auch nicht**, sobald ein PC per Code oder mit seinem Passwort verbunden wurde: Der SSH-Schlüssel genügt ([so funktioniert das](#ohne-passwort-mit-dem-ssh-schlüssel)).
- **Ihr Haupt-PC ist der Schlüssel:** Wer dort Ihr Konto benutzen kann, kommt auch auf die verwalteten PCs.

## Ohne Passwort, mit dem SSH-Schlüssel

**Erster Kontakt:** Verbinden Sie einen PC mit seinem Passwort statt per Code, zeigt Hearthguard zuerst den Fingerabdruck seines SSH-Schlüssels.
Vergleichen Sie ihn mit dem auf jenem PC (der Befehl dafür steht dabei). Erst dann wird das Passwort gesendet, kein anderes Gerät kann es also abfangen.

Das Passwort des Admin-Kontos ist je PC einmal nötig, normalerweise beim Verbinden ([per Code](#pc-per-code-verbinden) geben Sie es an jenem PC ein). Damit hinterlegt Hearthguard den
SSH-Schlüssel Ihres Haupt-PCs auch für `root`; die Rechte hängen also am Schlüssel, nicht am Admin-Konto. Gespeichert wird
das Passwort nie. **Das heißt auch:** Wer Ihren Schlüssel hat, hat volle Rechte auf allen verwalteten PCs.

Lässt der SSH-Server eines PCs `root` nicht mit Schlüssel anmelden, erlaubt Hearthguard dort stattdessen per sudo-Regel genau
ein Hilfsprogramm (`/etc/hearthguard-update`), das nur Updates und Programme aus den eingerichteten Quellen installiert,
dazu Neustarten und Ausschalten. Alles andere fragt dort weiter nach dem Passwort. Entfernen Sie einen PC ohne Hearthguard-Dienst, wird beides rückgängig gemacht. Von Hand geht es auf jenem PC so:
`sudo sh -c 'rm -f /etc/hearthguard-update /etc/sudoers.d/zz-hearthguard-update-*; sed -i /hearthguard-root/d /root/.ssh/authorized_keys'`.

### Der Schlüssel

Hearthguard hat einen eigenen SSH-Schlüssel: `~/.ssh/hearthguard_ed25519`. Beim ersten Start fragt die App einmal, ob sie ihn erstellen soll; sonst entsteht er beim ersten Verbinden.
Ihre anderen Schlüssel bleiben unverändert und werden nicht verteilt. Er hat keine Passphrase, weil Hearthguard auch im Hintergrund arbeitet. Unter *Einstellungen* → *SSH-Schlüssel*:

- **Öffentlichen Schlüssel kopieren:** um ihn von Hand einzutragen, z. B. in der Weboberfläche eines Servers. Danach bei „PC verbinden (SSH)“ das Passwort leer lassen.
- **Schlüssel an PCs verteilen …:** für PCs, die vor dieser Neuerung verbunden wurden. Sie kennen noch Ihren üblichen Schlüssel (z. B. `id_ed25519`); über ihn kommt der neue dorthin.
  Der alte bleibt dort gültig, bis Sie seine Zeile in `~/.ssh/authorized_keys` und `/root/.ssh/authorized_keys` jenes PCs löschen.

Liegen in Ihrem SSH-Agent sechs oder mehr Schlüssel, bietet Hearthguard nur den eigenen, die üblichen und die in `~/.ssh/config` genannten an; sonst könnte der PC die Anmeldung beenden, bevor der richtige an der Reihe ist.
Nimmt ein PC nur einen Schlüssel aus dem Agent an, tragen Sie ihn dort mit `IdentityFile` ein.

### Mit eigener sudo-Regel

Wenn Sie in Hearthguard gar kein Passwort eingeben möchten, tragen Sie die Regel selbst ein (Debian, Ubuntu). Es ist dieselbe wie
bei [Kleeblatt](https://github.com/mordu646/kleeblatt); haben Sie sie dort schon, genügt das. Auf dem PC
`sudo visudo -f /etc/sudoers.d/hearthguard` ausführen und eintragen, `BENUTZER` ersetzen:

```
BENUTZER ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot
```

Den SSH-Schlüssel dort hinterlegen (`ssh-copy-id -i ~/.ssh/hearthguard_ed25519.pub BENUTZER@PC`) und bei „PC verbinden (SSH)“ das Passwort leer lassen. Hearthguard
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
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o dist/Hearthguard-Pair-x86_64 ./cmd/hearthguard-pair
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
ein kleiner Store mit allem, was dieser PC installieren kann: Flatpaks, unter Debian, Ubuntu, Fedora und Verwandten (Rocky, AlmaLinux) auch die Pakete der
Distribution, dazu Snaps. *Updates* sucht und installiert Updates, *Einstellungen* ändert Name, Adresse, Admin-Konto und Gruppe.
Der Programmkatalog kommt vom verwalteten PC selbst; nur Vorschaubilder und die Symbole der Snaps lädt der
Haupt-PC aus dem Internet (Flathub, Ubuntu, Debian, Snap Store), wenn man sie ansieht. Dort findet
die Suche auch Pakete ohne Katalogeintrag, etwa `htop` oder `nginx` – selbst auf einem Server ohne Softwarecenter.
Ein Paket, das andere brauchen, wird nicht entfernt, ebenso wenig, was der PC zum Starten und
für die Verbindung braucht (Kernel, Bootloader, Netzwerk, `openssh-server`, `sudo`).

**Server:** Hat ein PC keinen Katalog, zeigt *Programme* eine kleine Auswahl *Für Server* mit Erklärungen, etwa Webserver, Datenbanken und
Sicherung. *Docker* lässt sich dort mit einem Klick installieren, samt Docker Compose (Fedora, Debian, Ubuntu). Achtung: Ports, die ein
Container öffnet, sind oft aus dem Internet erreichbar, selbst wenn eine Firewall auf dem PC sie sperrt.

**Eigene Dateien:** *Eigene Datei …* überträgt ein `.rpm`, `.deb` oder `.flatpak` von diesem PC und installiert es dort. Vorher zeigt Hearthguard, was
die Datei über sich selbst sagt und ob eine Quelle sie signiert hat, der jener PC vertraut. Ein Paket bekommt volle Rechte: bitte nur installieren, wenn Sie der Quelle vertrauen.

**Auslastung im Verlauf:** Auf der Seite eines PCs zeigen kleine Kurven Prozessor, Arbeitsspeicher, Netzwerk, Grafikkarte und
Speicherplatz über 10 Minuten, 24 Stunden, 7 oder 30 Tage. Die Werte speichert der Haupt-PC
(`~/.config/hearthguard/history`), solange Hearthguard dort läuft; Lücken heißen, dass nicht gemessen wurde.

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
hearthguard schluessel                   # öffentlichen SSH-Schlüssel zeigen, beim ersten Mal anlegen
hearthguard schluessel-verteilen alle    # ihn auf den PCs hinterlegen, auch für root: dann braucht nichts mehr ein Passwort
hearthguard root-befehl                  # oder den Befehl dafür zeigen, zum Eingeben am PC selbst
hearthguard haupt-pc-code                # am neuen Haupt-PC: Code anzeigen, um alles zu übernehmen
hearthguard haupt-pc-uebertragen ABCD-EFGH  # am aktuellen: übertragen; auch haupt-pcs, haupt-pc-entfernen NAME
hearthguard code-zeigen                  # auf dem PC, der verwaltet werden soll: Code anzeigen
hearthguard koppeln Buchhaltung ABCD-EFGH  # am Haupt-PC: den PC verbinden, der ihn zeigt
hearthguard status                       # alles abgleichen und anzeigen
hearthguard aus buero-pc 15 | neustart buero-pc 15 | aus-abbrechen buero-pc
hearthguard konsole buero-pc             # SSH-Konsole

hearthguard gruppe-aktualisieren Buchhaltung   # auch gruppe-neustart GRUPPE [MINUTEN], gruppe-installieren GRUPPE PROGRAMM-ID
hearthguard profile                      # auch gruppe-profil GRUPPE PROFIL, gruppe-pruefen GRUPPE, gruppe-ergaenzen GRUPPE
hearthguard warnungen                    # alle PCs jetzt prüfen
hearthguard konten buero-pc              # auch konto-neu, konto-sperren, konto-freigeben, konto-passwort
hearthguard sicherungsziel NAS http://192.168.1.10:8000 hearthguard   # Ziel anlegen
hearthguard sicherung-an buero-pc NAS    # täglich sichern; „sicherung buero-pc“ zeigt den Stand
hearthguard sicherungsziel Box u12345.your-storagebox.de u12345 sftp hearthguard   # auch nextcloud, s3
hearthguard system-snapshots-zeigen buero-pc   # auch system-snapshot-neu GERÄT [NAME], system-zurueck GERÄT ID
hearthguard box-snapshots-zeigen Box     # auch box-schluessel Box, box-snapshot-neu Box NAME
hearthguard sicherung-jetzt buero-pc NAS vor dem Umzug   # mit Namen
hearthguard wiederherstellen buero-pc NAS latest anna Dokumente/Brief.odt   # eine Datei zurückholen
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
screen/build.sh           # der Bildteil des Bildschirms aus der Ferne (im Container, braucht podman)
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

Danke an [FamilyTux](https://github.com/mordu646/familytux) von mordu646 (GPL-3.0) für die Ideen zu Updates und Programmen über SSH und zum Verbinden per Code.

Danke an [Kleeblatt](https://github.com/mordu646/kleeblatt) – ein kleiner Server-Manager für Debian
über SSH – für die Inspiration.

## Lizenz

GPL-3.0, siehe [LICENSE](LICENSE).
