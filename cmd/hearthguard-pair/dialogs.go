package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

const title = "Hearthguard"

var errNoWindow = errors.New("no window possible")

// dialogs shows windows with kdialog or zenity.
type dialogs struct {
	program string
	kde     bool
}

func hasScreen(env func(string) string) bool {
	return env("DISPLAY") != "" || env("WAYLAND_DISPLAY") != ""
}

// findDialogs takes the program that suits the desktop, or nil.
func findDialogs(env func(string) string, look func(string) (string, error)) *dialogs {
	if !hasScreen(env) {
		return nil
	}
	names := []string{"zenity", "kdialog"}
	if strings.Contains(strings.ToUpper(env("XDG_CURRENT_DESKTOP")), "KDE") {
		names = []string{"kdialog", "zenity"}
	}
	for _, n := range names {
		if p, err := look(n); err == nil {
			return &dialogs{program: p, kde: n == "kdialog"}
		}
	}
	return nil
}

// markup: plain text the way the program wants it. Both read tags, and the name of the main
// PC comes from the network.
func (d *dialogs) markup(text string) string {
	text = html.EscapeString(text)
	if d.kde {
		return strings.ReplaceAll(text, "\n", "<br>")
	}
	return strings.ReplaceAll(text, `\`, `\\`) // zenity turns \074 into <
}

func (d *dialogs) command(ctx context.Context, kind, text string, more ...string) *exec.Cmd {
	args := []string{"--title", title}
	if d.kde {
		args = append(append(args, more...), "--"+kind, "<qt>"+text+"</qt>")
	} else {
		args = append(append(args, "--"+kind, "--width=480", "--text="+text), more...)
	}
	return exec.CommandContext(ctx, d.program, args...)
}

// answer runs a window. "No" and a closed one are false; an error means that the program
// could not open it.
func answer(ctx context.Context, cmd *exec.Cmd) (output string, yes bool, err error) {
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out)), true, nil
	}
	if e := (*exec.ExitError)(nil); ctx.Err() != nil || errors.As(err, &e) && (e.ExitCode() == 1 || e.ExitCode() == 2) &&
		!strings.Contains(string(e.Stderr), "open display") { // zenity ends with 1 then as well
		return "", false, nil
	}
	return "", false, fmt.Errorf("%w: %w", errNoWindow, err)
}

func (d *dialogs) ask(ctx context.Context, text string) (bool, error) {
	kind, labels := "question", []string{"--ok-label=" + i18n.T("Continue"), "--cancel-label=" + i18n.T("Cancel")}
	if d.kde {
		kind, labels = "yesno", []string{"--yes-label", i18n.T("Continue"), "--no-label", i18n.T("Cancel")}
	}
	_, yes, err := answer(ctx, d.command(ctx, kind, d.markup(text), labels...))
	return yes, err
}

// choose returns "" if nothing was chosen.
func (d *dialogs) choose(ctx context.Context, text string, list []string) (string, error) {
	var cmd *exec.Cmd
	if d.kde {
		cmd = d.command(ctx, "combobox", d.markup(text))
		cmd.Args = append(cmd.Args, list...)
		cmd.Args = append(cmd.Args, "--default", list[0])
	} else {
		args := []string{"--radiolist", "--hide-header", "--column=", "--column=x"}
		for i, x := range list {
			args = append(args, strings.ToUpper(strconv.FormatBool(i == 0)), x)
		}
		cmd = d.command(ctx, "list", d.markup(text), args...)
	}
	out, _, err := answer(ctx, cmd)
	return out, err
}

func (d *dialogs) message(ctx context.Context, bad bool, text string) error {
	kind := "info"
	switch {
	case bad:
		kind = "error"
	case d.kde:
		kind = "msgbox"
	}
	_, _, err := answer(ctx, d.command(ctx, kind, d.markup(text)))
	return err
}

// openText and openCode show a window until the returned function is called. If it ends in
// any other way, somebody closed it.
func (d *dialogs) openText(ctx context.Context, closed func(), text string) (closeWindow func()) {
	kind, label := "info", []string{"--ok-label=" + i18n.T("Cancel")}
	if d.kde {
		kind, label = "msgbox", []string{"--ok-label", i18n.T("Cancel")}
	}
	return open(ctx, closed, func(ctx context.Context) *exec.Cmd { return d.command(ctx, kind, d.markup(text), label...) })
}

// openCode passes the code on the input: every account on this PC can read the arguments of a
// program, and whoever has the code gets root here.
func (d *dialogs) openCode(ctx context.Context, closed func(), before, code, after string) (closeWindow func()) {
	args := []string{"--title", title, "--text-info", "--width=560", "--height=400", "--font=Sans 16", "--cancel-label=" + i18n.T("Cancel")}
	text := before + "\n\n" + code + "\n\n" + after
	if d.kde {
		args = []string{"--title", title, "--textbox", "-", "540", "280"}
		text = "<qt>" + d.markup(before+"\n\n") + `<span style="font-size:34pt; font-weight:bold">` + d.markup(code) + "</span>" + d.markup("\n\n"+after) + "</qt>"
	}
	return open(ctx, closed, func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, d.program, args...)
		cmd.Stdin = strings.NewReader(text)
		return cmd
	})
}

func open(ctx context.Context, closed func(), window func(context.Context) *exec.Cmd) (closeWindow func()) {
	ctx, cancel := context.WithCancel(ctx)
	var ours atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		window(ctx).Run()
		if !ours.Load() {
			closed()
		}
	}()
	return func() {
		ours.Store(true)
		cancel()
		<-done
	}
}
