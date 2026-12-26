# Hearthguard

Kinderschutz für Linux: Ein Eltern-Server verwaltet mehrere Kinder-PCs –
Tageslimit, erlaubte Uhrzeiten, „+30 Minuten“, „Jetzt sperren“, Ausschalten per Timer.
Der Schutz wirkt auch, wenn der Eltern-PC aus ist: Jeder Agent kennt die letzten Regeln.
Zuerst für Bazzite, dann für Fedora und alle systemd-Distributionen.
Konzept und Fahrplan: [KONZEPT.md](KONZEPT.md).

> Stand: Stufe 0 (Machbarkeit). Noch nicht für den Alltag gedacht.

## Bauen

```sh
go build -o dist/ ./cmd/...
go test ./...
```

## Server (Eltern)

```sh
./dist/hearthguard-server -listen :8950 -data ./data
```

Beim ersten Start steht das Eltern-Passwort in `data/startpasswort.txt` (nur für den
Besitzer lesbar; wird gelöscht, sobald Sie es in der Oberfläche ändern). Danach im Browser
`http://<server>:8950` öffnen. Passwort vergessen: Server stoppen, dann
`hearthguard-server -data ./data -reset-password`.
Tageslimit und Sperrzeiten richten sich nach der Zeitzone des Haushalts: Standard ist die
Systemzeitzone des Servers, sonst `-tz Europe/Berlin`. Die Agenten übernehmen sie vom Server.
Für HTTPS `-tls-cert`/`-tls-key` angeben oder einen Reverse-Proxy (z. B. Caddy) mit `-secure-cookies` nutzen.

## Agent (Kinder-PC, als root)

Das Kind braucht ein **eigenes Konto ohne Administrator-Rechte** (nicht in `wheel`/`sudo`),
sonst kann es Hearthguard abschalten.

```sh
sudo install -m 0755 dist/hearthguard-agent /usr/local/bin/          # auf Bazzite/Atomic beschreibbar (/var/usrlocal)
sudo install -m 0644 packaging/hearthguard-agent.service /etc/systemd/system/
sudo hearthguard-agent pair -server http://<server>:8950 -code ABCD-EFGH -user <kinderkonto>
sudo systemctl enable --now hearthguard-agent
```

Testen ohne Eingriffe: `hearthguard-agent run -dry-run -config … -state …` (läuft auch ohne root).

## Was der Agent tut

| Ereignis | Wirkung |
|---|---|
| 5 / 1 Minute vor Ende | Desktop-Hinweis |
| Zeit aufgebraucht, Sperrzeit oder „Jetzt sperren“ | Konto wird gesperrt (Ablaufdatum, wirkt auch gegen Auto-Login) und abgemeldet |
| Eltern geben Bonus oder „Wieder freigeben“ | Konto wird wieder entsperrt |
| „Ausschalten“ | Hinweise 5/1 Minute vorher, dann `systemctl poweroff` |
| Server nicht erreichbar | arbeitet mit den letzten Regeln weiter (Limit, Restzeit, Sperrzeit, Ausschalt-Timer), meldet Zeit später nach |
| Zustandsdatei kaputt | sperrt vorsichtshalber, bis der Server wieder antwortet |

Spiele werden über Steams Startprozess (`reaper SteamLaunch AppId=…`) erkannt.
