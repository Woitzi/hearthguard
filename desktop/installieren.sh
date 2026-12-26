#!/usr/bin/env bash
# Installiert die Eltern-App für den angemeldeten Benutzer (kein sudo nötig):
# Programme nach ~/.local/bin, Eintrag im Startmenü, Symbol.
#   desktop/installieren.sh             installieren
#   desktop/installieren.sh --autostart zusätzlich bei der Anmeldung im Hintergrund starten
set -euo pipefail
cd "$(dirname "$0")/.."
BIN=~/.local/bin APPS=~/.local/share/applications ICONS=~/.local/share/icons/hicolor/scalable/apps
mkdir -p "$BIN" "$APPS" "$ICONS"
# hearthguard-agent liegt daneben: die App überträgt ihn beim Einrichten auf Kinder-PCs
install -m 0755 dist/hearthguard-app dist/hearthguard dist/hearthguard-agent "$BIN/"
install -m 0644 desktop/icon.svg "$ICONS/hearthguard.svg"
eintrag() { sed "s|^Exec=hearthguard-app|Exec=$BIN/hearthguard-app$1|" packaging/hearthguard-app.desktop > "$2"; }
eintrag "" "$APPS/hearthguard.desktop"
if [[ ${1:-} == --autostart ]]; then
  mkdir -p ~/.config/autostart
  eintrag " --versteckt" ~/.config/autostart/hearthguard.desktop
  echo "Autostart eingerichtet (~/.config/autostart/hearthguard.desktop)."
fi
command -v update-desktop-database >/dev/null && update-desktop-database "$APPS" 2>/dev/null || true
echo "Installiert: $BIN/hearthguard-app – im Startmenü unter „Hearthguard“."
