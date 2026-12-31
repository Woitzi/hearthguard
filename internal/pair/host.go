package pair

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// allowScript runs as root on the PC to be managed. It gets the key on its input, or the end
// of the input: then it puts everything back.
//
//go:embed allow.sh
var allowScript string

// Shown: what the person at the managed PC needs to pass on.
type Shown struct {
	Code      string // as it is to be shown
	Addresses []string
	Until     time.Time
	Hint      string // what may be in the way, "" = nothing
}

// Admins lists the accounts of this PC with admin rights, the own one first.
func Admins() []string {
	var list []string
	groups := []string{"wheel", "sudo", "admin"}
	if u, err := user.Current(); err == nil && u.Uid != "0" {
		out, _ := exec.Command("id", "-Gn").Output()
		if slices.ContainsFunc(strings.Fields(string(out)), func(g string) bool { return slices.Contains(groups, g) }) {
			list = append(list, u.Username)
		}
	}
	// getent also knows the groups that atomic systems keep in /usr/lib/group
	out, _ := exec.Command("getent", append([]string{"group"}, groups...)...).Output()
	for l := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimSpace(l), ":")
		if len(f) != 4 {
			continue
		}
		for _, n := range strings.Split(f[3], ",") {
			if accountPattern.MatchString(n) && n != "root" && !slices.Contains(list, n) {
				list = append(list, n)
			}
		}
	}
	return list
}

// AsRoot: how to get root rights here, with a window for the password or in the terminal.
func AsRoot(window bool) []string {
	switch {
	case os.Geteuid() == 0:
		return nil
	case window:
		return []string{"pkexec"}
	}
	return []string{"sudo", "--"}
}

// Offer lets this PC be managed: it switches on SSH, shows a code and waits until the main PC
// sends its key, which then opens the given admin account and root. If that does not happen,
// everything is as before. Returns the name of the main PC. root: see AsRoot.
func Offer(ctx context.Context, account string, root []string, show func(Shown)) (string, error) {
	if !accountPattern.MatchString(account) {
		return "", errors.New(i18n.T("admin account missing or invalid"))
	}
	l, err := net.Listen("tcp4", ":"+strconv.Itoa(Port))
	if err != nil {
		return "", fmt.Errorf(i18n.T("Another program is using port %d, or a code is already being shown: %w"), Port, err)
	}
	defer l.Close()
	h, err := startHelper(ctx, account, root)
	if err != nil {
		return "", err
	}
	defer h.end()
	ctx, cancel := context.WithTimeout(ctx, Validity)
	defer cancel()
	o := offer{code: newCode(), setup: h.allow}
	until, _ := ctx.Deadline()
	show(Shown{Code: Pretty(o.code), Addresses: ownAddresses(), Until: until})
	name, err := o.serve(ctx, l)
	if errors.Is(err, context.DeadlineExceeded) {
		err = ErrExpired
	}
	return name, err
}

// helper is the running allowScript.
type helper struct {
	account  string
	cmd      *exec.Cmd
	in       io.WriteCloser
	out      *bufio.Scanner
	errOut   bytes.Buffer
	hostKeys []string
}

func startHelper(ctx context.Context, account string, root []string) (*helper, error) {
	argv := append(slices.Clone(root), "sh", "-s", "--", account, strconv.Itoa(Port))
	// Not tied to ctx: nobody may kill it halfway. It ends when its input ends.
	h := &helper{account: account, cmd: exec.Command(argv[0], argv[1:]...)}
	h.cmd.Stderr = &h.errOut
	h.cmd.WaitDelay = 2 * time.Second
	var err error
	if h.in, err = h.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := h.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	h.out = bufio.NewScanner(out)
	if err := h.cmd.Start(); err != nil {
		return nil, fmt.Errorf(i18n.T("This needs admin rights, but %s could not be started: %w"), argv[0], err)
	}
	stop := context.AfterFunc(ctx, func() { h.in.Close() })
	defer stop()
	io.WriteString(h.in, allowScript) // if this fails, the missing answer says so
	if err := h.wait("ready"); err != nil {
		h.end()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return h, nil
}

// wait reads the messages of the script up to the given one.
func (h *helper) wait(until string) error {
	for h.out.Scan() {
		what, rest, _ := strings.Cut(h.out.Text(), " ")
		switch what {
		case "@@" + until:
			return nil
		case "@@hostkey":
			h.hostKeys = append(h.hostKeys, rest)
		case "@@error":
			return scriptError(rest, h.account)
		}
	}
	h.in.Close()
	h.cmd.Wait() // now all of its error output is here
	needsAdmin := errors.New(i18n.T("This needs admin rights. Nothing was changed on this PC."))
	if c := h.cmd.ProcessState.ExitCode(); c == 126 || c == 127 { // pkexec: cancelled or refused
		return needsAdmin
	}
	if s := strings.TrimSpace(h.errOut.String()); s != "" {
		return fmt.Errorf(i18n.T("This PC could not be prepared: %s"), s)
	}
	return needsAdmin
}

func scriptError(reason, account string) error {
	switch reason {
	case "account":
		return fmt.Errorf(i18n.T("There is no account %q on this PC."), account)
	case "missing":
		return errors.New(i18n.T("The SSH server (openssh-server) is missing on this PC and could not be installed."))
	case "service":
		return errors.New(i18n.T("The SSH server of this PC does not start. \"systemctl status sshd\" says why."))
	case "port":
		return errors.New(i18n.T("The SSH server of this PC does not use port 22. Please connect it by hand: \"Connect PC (SSH)\"."))
	}
	return errors.New(i18n.T("The key could not be stored on this PC."))
}

// allow stores the key and says how to log in.
func (h *helper) allow(key string) (Answer, error) {
	if _, err := io.WriteString(h.in, key+"\n"); err != nil {
		return Answer{}, err
	}
	if err := h.wait("done"); err != nil {
		return Answer{}, err
	}
	host, _ := os.Hostname()
	return Answer{Hostname: host, Account: h.account, HostKeys: h.hostKeys}, nil
}

func (h *helper) end() {
	h.in.Close()
	for h.out.Scan() {
	}
	h.cmd.Wait()
}
