#!/usr/bin/env bash
# Installs the main app for the current user (no sudo needed):
# programs to ~/.local/bin, start menu entry, icon.
#   desktop/install.sh             install
#   desktop/install.sh --autostart also start in the background at login
set -euo pipefail
cd "$(dirname "$0")/.."
BIN=~/.local/bin APPS=~/.local/share/applications ICONS=~/.local/share/icons/hicolor/scalable/apps
mkdir -p "$BIN" "$APPS" "$ICONS"
# An older app that keeps running would write household.json without the new settings.
if pgrep -u "$UID" -f '(^|/)hearthguard-app( |$)' >/dev/null; then
  echo "Hearthguard is still running – please quit it first (tray icon → Quit), then run this again." >&2
  echo "Hearthguard läuft noch – bitte zuerst beenden (Symbol in der Kontrollleiste → Beenden), dann erneut starten." >&2
  exit 1
fi
# hearthguard-agent goes next to it: the app copies it to managed PCs during setup
install -m 0755 dist/hearthguard-app dist/hearthguard dist/hearthguard-agent "$BIN/"
install -m 0644 desktop/icon.svg "$ICONS/hearthguard.svg"
entry() { sed "s|^Exec=hearthguard-app|Exec=$BIN/hearthguard-app$1|" packaging/hearthguard-app.desktop > "$2"; }
entry "" "$APPS/hearthguard.desktop"
if [[ ${1:-} == --autostart ]]; then
  mkdir -p ~/.config/autostart
  entry " --hidden" ~/.config/autostart/hearthguard.desktop
  echo "Autostart set up (~/.config/autostart/hearthguard.desktop)."
fi
command -v update-desktop-database >/dev/null && update-desktop-database "$APPS" 2>/dev/null || true
echo "Installed: $BIN/hearthguard-app – listed as \"Hearthguard\" in the start menu."
