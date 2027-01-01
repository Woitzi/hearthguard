package parent

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Console: a terminal with SSH to the admin account of a managed PC – to install or check
// something there yourself if needed. ssh asks for the password in the terminal (the
// main app's key only works for Hearthguard).

// SetAdmin remembers the admin account of a managed PC (for the console).
func (h *Household) SetAdmin(id, admin string) error {
	admin = strings.TrimSpace(admin)
	if !userName.MatchString(admin) {
		return errors.New(i18n.T("invalid account name"))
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

// SetAdminForHost is like SetAdmin, but by address (after "Set up PC" only that is
// known).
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

// ConsoleCommand: ssh call for a device's console (program + arguments). With the VPN it may
// take a few seconds to find out how the PC can be reached.
func (h *Household) ConsoleCommand(id string) ([]string, error) {
	h.mu.Lock()
	h.refresh()
	p := h.device(id)
	if p == nil {
		h.mu.Unlock()
		return nil, ErrNotFound
	}
	d := *p
	h.mu.Unlock()
	if d.Local {
		return []string{cmp.Or(os.Getenv("SHELL"), "/bin/sh")}, nil
	}
	if d.Admin == "" {
		return nil, ErrNoAdmin
	}
	pc, err := h.route(d)
	if err != nil {
		return nil, err
	}
	args := append([]string{"ssh", "-t", "-o", "ControlPath=none", "-o", "StrictHostKeyChecking=accept-new"}, remote.Identity()...)
	args = append(args, pc.Options...)
	return append(args, "-l", d.Admin, "--", d.Host), nil
}

// ErrNoAdmin: no admin account is known for the device yet.
var ErrNoAdmin = errors.New(i18n.T("admin account of the managed PC unknown"))

// terminals: known terminal programs and how to hand them a command.
var terminals = []struct{ name, flag string }{
	{"konsole", "-e"}, {"ptyxis", "--"}, {"gnome-terminal", "--"}, {"kgx", "--"},
	{"xfce4-terminal", "-x"}, {"alacritty", "-e"}, {"kitty", ""}, {"foot", ""},
	{"wezterm", "start --"}, {"xterm", "-e"}, {"x-terminal-emulator", "-e"},
}

// TerminalCommand wraps argv so that it runs in a new terminal window. On an error (e.g.
// wrong password) the window stays open until Enter is pressed – otherwise the message
// would be gone at once.
func TerminalCommand(lookPath func(string) (string, error), argv []string) ([]string, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	hold := append([]string{"sh", "-c", i18n.T(`"$@"; s=$?; [ $s -eq 0 ] || { printf '\nConnection ended (error %s) – press Enter to close this window.\n' $s; read x; }`), "sh"}, argv...)
	for _, t := range terminals {
		path, err := lookPath(t.name)
		if err != nil {
			continue
		}
		return append(append([]string{path}, strings.Fields(t.flag)...), hold...), nil
	}
	return nil, errors.New(i18n.T("no terminal program found (install e.g. konsole or gnome-terminal)"))
}
