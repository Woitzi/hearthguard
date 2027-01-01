package remote

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// The PC on which Hearthguard is running is managed with the same scripts, but without ssh:
// root gets no key, because whoever can read it in this account would be root at once.

// ErrLocal: the action makes no sense on the PC on which Hearthguard is running.
var ErrLocal = errors.New(i18n.T("This is not possible with the PC on which Hearthguard is running."))

// localCommand runs a command like a login over ssh would: with nothing of the environment of
// this program, e.g. the libraries of the AppImage.
func localCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	for _, k := range []string{"HOME", "USER", "LOGNAME", "SHELL", "PATH", "LANG", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Dir = "/"
	if u, err := user.Current(); err == nil {
		if _, err := os.Stat(u.HomeDir); err == nil {
			cmd.Dir = u.HomeDir
		}
		if !slices.ContainsFunc(cmd.Env, func(s string) bool { return strings.HasPrefix(s, "USER=") }) {
			cmd.Env = append(cmd.Env, "USER="+u.Username)
		}
	}
	return cmd
}
