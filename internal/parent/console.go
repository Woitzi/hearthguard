package parent

import (
	"errors"
	"os/exec"
	"strings"
)

// Konsole: ein Terminal mit SSH zum Admin-Konto eines Kinder-PCs – um dort
// zur Not selbst etwas zu installieren oder nachzusehen. Das Passwort fragt
// ssh im Terminal ab (der Schlüssel der Eltern-App gilt nur für Hearthguard).

// SetAdmin merkt sich das Admin-Konto eines Kinder-PCs (für die Konsole).
func (h *Household) SetAdmin(id, admin string) error {
	admin = strings.TrimSpace(admin)
	if !userName.MatchString(admin) {
		return errors.New("ungültiger Kontoname")
	}
	return h.change(func() error {
		d := h.device(id)
		if d == nil {
			return ErrNotFound
		}
		d.Admin = admin
		return nil
	})
}

// SetAdminForHost wie SetAdmin, aber über die Adresse (nach „Kinder-PC
// einrichten“ ist nur die bekannt).
func (h *Household) SetAdminForHost(host, admin string) error {
	h.mu.Lock()
	h.refresh()
	id := ""
	for _, d := range h.d.Devices {
		if d.Host == strings.TrimSpace(host) {
			id = d.ID
		}
	}
	h.mu.Unlock()
	return h.SetAdmin(id, admin)
}

// ConsoleCommand: ssh-Aufruf für die Konsole eines Geräts (Programm + Angaben).
func (h *Household) ConsoleCommand(id string) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	d := h.device(id)
	switch {
	case d == nil:
		return nil, ErrNotFound
	case d.Admin == "":
		return nil, ErrNoAdmin
	}
	return []string{"ssh", "-t", "-o", "ControlPath=none", "-o", "StrictHostKeyChecking=accept-new",
		"-l", d.Admin, "--", d.Host}, nil
}

// ErrNoAdmin: Für das Gerät ist noch kein Admin-Konto bekannt.
var ErrNoAdmin = errors.New("Admin-Konto des Kinder-PCs unbekannt")

// terminals: bekannte Terminal-Programme und wie man ihnen einen Befehl gibt.
var terminals = []struct{ name, flag string }{
	{"konsole", "-e"}, {"ptyxis", "--"}, {"gnome-terminal", "--"}, {"kgx", "--"},
	{"xfce4-terminal", "-x"}, {"alacritty", "-e"}, {"kitty", ""}, {"foot", ""},
	{"wezterm", "start --"}, {"xterm", "-e"}, {"x-terminal-emulator", "-e"},
}

// TerminalCommand verpackt argv so, dass es in einem neuen Terminalfenster
// läuft. Bei einem Fehler (z. B. falsches Passwort) bleibt das Fenster offen,
// bis man Enter drückt – sonst wäre die Meldung sofort weg.
func TerminalCommand(lookPath func(string) (string, error), argv []string) ([]string, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	hold := append([]string{"sh", "-c", `"$@"; s=$?; [ $s -eq 0 ] || { printf '\nVerbindung beendet (Fehler %s) – Enter schließt das Fenster.\n' $s; read x; }`, "sh"}, argv...)
	for _, t := range terminals {
		path, err := lookPath(t.name)
		if err != nil {
			continue
		}
		return append(append([]string{path}, strings.Fields(t.flag)...), hold...), nil
	}
	return nil, errors.New("kein Terminal-Programm gefunden (z. B. konsole oder gnome-terminal installieren)")
}
