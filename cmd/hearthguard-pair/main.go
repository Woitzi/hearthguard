// hearthguard-pair: only for the PC to be managed. It shows a code that is entered on the
// main PC (package pair), and is not needed any more after that. One file without Qt; its
// windows come from kdialog (KDE) or zenity (GNOME and others), otherwise it uses the terminal.
//
//	hearthguard-pair [-terminal] [ADMINACCOUNT]
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
)

func main() {
	terminal := flag.Bool("terminal", false, "no windows")
	wait := flag.Bool("wait", false, "keep the terminal open at the end")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	err := errNoWindow
	if !*terminal {
		if d := findDialogs(os.Getenv, exec.LookPath); d != nil {
			err = inWindows(ctx, d, flag.Arg(0), pair.Admins, pair.Offer)
		}
	}
	if errors.Is(err, errNoWindow) {
		if !*terminal && hasScreen(os.Getenv) && !isTerminal(os.Stdin) && openTerminal() {
			return
		}
		if err = pair.InTerminal(ctx, flag.Arg(0)); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	if *wait {
		stop()
		fmt.Println("\n" + i18n.T("Press Enter to close this window."))
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}

// isTerminal: /dev/null is a character device as well.
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	null, _ := os.Stat(os.DevNull)
	return err == nil && st.Mode()&os.ModeCharDevice != 0 && !os.SameFile(st, null)
}

// openTerminal starts this program again in a terminal window: after a double click there is
// none, and without kdialog and zenity nobody would see anything.
func openTerminal() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	again := append([]string{self, "-terminal", "-wait"}, flag.Args()...)
	for _, t := range [][]string{{"xdg-terminal-exec"}, {"x-terminal-emulator", "-e"}, {"konsole", "-e"}, {"gnome-terminal", "--"}, {"ptyxis", "--"}, {"xterm", "-e"}} {
		start := time.Now()
		// one that is installed but does not work ends at once
		if err := exec.Command(t[0], append(t[1:], again...)...).Run(); err == nil || time.Since(start) > 3*time.Second {
			return true
		}
	}
	return false
}

type offerFunc func(ctx context.Context, account string, root []string, show func(pair.Shown)) (string, error)

// inWindows returns errNoWindow if no window can be opened; nothing has happened then. Other
// errors have been shown already.
func inWindows(ctx context.Context, d *dialogs, account string, admins func() []string, offer offerFunc) error {
	if account == "" {
		list := admins()
		if len(list) == 0 {
			err := errors.New(i18n.T("No account with admin rights was found on this PC."))
			return errors.Join(err, d.message(ctx, true, err.Error()))
		}
		account = list[0]
		if len(list) > 1 {
			var err error
			if account, err = d.choose(ctx, i18n.T("Which account with admin rights should the main PC use?"), list); err != nil || account == "" {
				return err
			}
		}
	}
	yes, err := d.ask(ctx, i18n.T("Another PC with Hearthguard can then look after this one: updates, programs, backups, accounts, shutting down. Only go on if that PC is yours or you trust the person at it, because it gets full control over this PC.\n\nHearthguard switches on SSH here and stores the key of the other PC for this account and for root. That needs your admin password."))
	if err != nil || !yes {
		return err
	}

	offerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Whoever closes a window ends it all.
	closeWindow := d.openText(ctx, cancel, i18n.T("Preparing … Please confirm with the admin password."))
	name, err := offer(offerCtx, account, pair.AsRoot(true), func(s pair.Shown) {
		closeWindow()
		closeWindow = d.openCode(ctx, cancel, i18n.T("Enter this code on the main PC, under \"Connect PC with a code\":"), s.Code,
			i18n.T("Address of this PC: ")+strings.Join(s.Addresses, ", ")+"\n"+
				fmt.Sprintf(i18n.T("Valid until %s, for one connection. Please leave this window open: OK or closing it ends everything."), s.Until.Format("15:04")))
	})
	closeWindow()
	switch {
	case err == nil:
		d.message(ctx, false, fmt.Sprintf(i18n.T("Done: this PC is managed by \"%s\" now.\n\nThis program is not needed any more, you can delete it."), name))
	case offerCtx.Err() != nil:
		err = errors.New(i18n.T("Cancelled. Nothing was changed on this PC."))
		d.message(ctx, false, err.Error())
	default:
		d.message(ctx, true, err.Error())
	}
	return err
}
