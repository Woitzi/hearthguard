# Runs as root on the PC to be managed, started by "Let this PC be managed" (host.go).
# Arguments: admin account, port for the pairing. It switches on SSH, says "@@ready" and
# then waits for a public key on its input. If the input ends without one, it puts
# everything back the way it was. Everything is in functions, so that the shell has read
# the whole script before the first command runs.
set -u
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
account=$1 pairing=$2
units="sshd.service ssh.service sshd.socket ssh.socket"

fail() { echo "@@error $1"; }

state() {
  for u in $units; do
    systemctl -q is-enabled $u 2>/dev/null && echo "enabled:$u"
    systemctl -q is-active $u 2>/dev/null && echo "active:$u"
  done
}

had() { printf '%s\n' "$before" | grep -qxF "$1"; }

put_back() {
  close_pairing
  for u in $units; do
    systemctl cat $u >/dev/null 2>&1 || continue
    had "enabled:$u" || systemctl disable $u
    had "active:$u" || systemctl stop $u
  done
} >/dev/null 2>&1

firewalld() { command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; }
ufw_on() { command -v ufw >/dev/null && LC_ALL=C ufw status | grep -q '^Status: active'; }

# The port for the pairing is only open while the code is shown. firewalld closes it by
# itself, even if the power fails.
opened=
open_pairing() {
  if firewalld; then
    firewall-cmd --query-port="$pairing/tcp" || { firewall-cmd --add-port="$pairing/tcp" --timeout=15m && opened=firewalld; }
  elif ufw_on; then
    LC_ALL=C ufw status | grep -q "^$pairing/tcp " || { ufw allow "$pairing/tcp" && opened=ufw; }
  fi
} >/dev/null 2>&1

close_pairing() {
  case $opened in
    firewalld) firewall-cmd --remove-port="$pairing/tcp" ;;
    ufw) ufw delete allow "$pairing/tcp" ;;
  esac
  opened=
} >/dev/null 2>&1

prepare() {
  id -u "$account" >/dev/null 2>&1 || { fail account; return 1; }
  before=$(state)
  if ! command -v sshd >/dev/null; then
    # atomic systems such as Bazzite bring it along, nothing is layered there
    if [ -e /run/ostree-booted ]; then :
    elif command -v dnf >/dev/null; then dnf install -y openssh-server
    elif command -v apt-get >/dev/null; then apt-get update; DEBIAN_FRONTEND=noninteractive apt-get install -y openssh-server
    fi >/dev/null 2>&1
    command -v sshd >/dev/null || { fail missing; return 1; }
  fi
  service=sshd # Debian and Ubuntu call it ssh
  systemctl cat ssh.service >/dev/null 2>&1 && service=ssh
  systemctl enable --now $service >/dev/null 2>&1 || { put_back; fail service; return 1; }
  conf=$(sshd -T 2>/dev/null | tr "[:upper:]" "[:lower:]") # newer versions write "Port", older ones "port"
  [ -z "$conf" ] || printf '%s\n' "$conf" | grep -qx 'port 22' || { put_back; fail port; return 1; }
  for i in 1 2 3 4 5; do # the first start creates them
    ls /etc/ssh/ssh_host_*_key.pub >/dev/null 2>&1 && break
    sleep 1
  done
  keys=$(for k in /etc/ssh/ssh_host_*_key.pub; do [ -r "$k" ] && awk '{ print "@@hostkey", $1, $2; exit }' "$k"; done)
  [ -n "$keys" ] || { put_back; fail service; return 1; }
  printf '%s\n' "$keys"
  open_pairing
  echo "@@ready"
}

# store adds a line to authorized_keys in the home folder of whoever runs it.
store='umask 077; mkdir -p ~/.ssh && cd ~/.ssh && touch authorized_keys || exit 1
grep -qF -e "$2" authorized_keys && exit 0 # already there: stays as it is
[ -z "$(tail -c1 authorized_keys)" ] || echo >> authorized_keys
printf "%s\n" "$1" >> authorized_keys || exit 1
! command -v restorecon >/dev/null || restorecon -R ~/.ssh; true'

allow() {
  # as the account itself: root does not follow links in a folder that belongs to others
  home=$(getent passwd "$account" | cut -d: -f6)
  runuser -u "$account" -- env HOME="$home" sh -c "$store" sh "$1 hearthguard" "${1#* }" >&2 || { put_back; fail key; return 1; }
  # For root commands only, as Hearthguard does it with the password. Where root may not log
  # in with a key, it stays out; Hearthguard asks for the password there when it needs it.
  case $(printf '%s\n' "$conf" | sed -n 's/^permitrootlogin //p') in
    yes|prohibit-password|without-password)
      HOME=$(getent passwd root | cut -d: -f6) sh -c "$store" sh "restrict $1 hearthguard-root" "${1#* }" >&2 ;;
  esac
  if firewalld; then
    firewall-cmd --add-service=ssh; firewall-cmd --permanent --add-service=ssh
  elif ufw_on; then
    ufw allow 22/tcp
  fi >/dev/null 2>&1
  close_pairing
  echo "@@done"
}

main() {
  trap '' HUP INT TERM PIPE # Ctrl+C and a closed window end the input, that is enough
  prepare </dev/null || return
  IFS= read -r key || key=
  if [ -z "$key" ]; then put_back; else allow "$key" </dev/null; fi
}

main; exit
