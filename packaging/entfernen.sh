#!/usr/bin/env bash
# Entfernt Hearthguard von einem Kinder-PC (dort ausführen): sudo bash entfernen.sh
# Macht rückgängig, was „hearthguard-agent setup“ angelegt hat. SSH bleibt an.
set -uo pipefail
[[ $EUID -eq 0 ]] || { echo "Bitte mit sudo ausführen." >&2; exit 1; }
konf=/etc/hearthguard/agent.json
konto=$(sed -n 's/.*"user": *"\([^"]*\)".*/\1/p' "$konf" 2>/dev/null | head -n1)

# Zuerst den Dienst beenden: damit endet auch die Programmstart-Sperre
systemctl disable --now hearthguard-agent.service
rm -f /etc/systemd/system/hearthguard-agent.service /etc/polkit-1/rules.d/00-hearthguard.rules
systemctl daemon-reload
if [[ -n $konto ]]; then
  usermod --expiredate "" "$konto" && echo "Konto $konto entsperrt."
else
  echo "HINWEIS: Kinderkonto unbekannt – ggf. selbst entsperren: usermod --expiredate \"\" KONTO"
fi

# Nur die Hearthguard-Zeile entfernen, andere Schlüssel bleiben
keys=$(getent passwd root | cut -d: -f6)/.ssh/authorized_keys
[[ -f $keys ]] && sed -i '/hearthguard-agent ssh",restrict .* hearthguard-eltern$/d' "$keys"
rm -f /etc/ssh/sshd_config.d/00-hearthguard.conf
systemctl try-reload-or-restart sshd.service 2>/dev/null || systemctl try-reload-or-restart ssh.service
if command -v firewall-cmd >/dev/null; then
  firewall-cmd --quiet --permanent --remove-port=47474/udp
  firewall-cmd --quiet --reload
fi
rm -f /usr/local/bin/hearthguard-agent "$konf"
rm -rf /var/lib/hearthguard
rmdir /etc/hearthguard 2>/dev/null

echo "Hearthguard ist entfernt."
[[ -n $konto ]] && echo "Gruppen von $konto: $(id -nG "$konto") – entzogene Admin-Rechte bei Bedarf zurückgeben: usermod -aG wheel $konto"
if grep -qs '^GRUB2_PASSWORD=' /boot/grub2/user.cfg; then
  echo "Das Startmenü-Passwort bleibt gesetzt. Entfernen: sudo rm /boot/grub2/user.cfg"
fi
exit 0
