// hearthguard: parent program for the command line (the Qt app uses the same core). Talks
// to the child PCs over SSH.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/view"
)

const usage = `Hearthguard – parent program

  hearthguard status                      sync and show all devices
  hearthguard add-child NAME MINUTES      add a child with a daily limit
  hearthguard rules CHILD MINUTES [FROM UNTIL]   limit and time window (HH:MM)
  hearthguard add-device ADDRESS CHILD    add a child PC that is already set up
  hearthguard time CHILD +30|-15          give/take time for today
  hearthguard lock CHILD                  lock for today (logs out immediately)
  hearthguard unlock CHILD
  hearthguard shutdown DEVICE [MINUTES]   shut down (now or in X min)
  hearthguard cancel-shutdown DEVICE
  hearthguard remove-device DEVICE [force]  release and remove a device
  hearthguard uninstall DEVICE            remove Hearthguard from the child PC completely
  hearthguard uninstall-all yes           … from all child PCs
  hearthguard remove-child CHILD
  hearthguard console DEVICE [ADMIN]      SSH console to the child PC's admin account
                                          (give ADMIN once, it is remembered)
  hearthguard setup-command               show the command for a new child PC

CHILD/DEVICE: name, ID or (for devices) address.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// args reads the arguments of a command; missing ones are reported as an error.
type args []string

func (a args) at(i int) (string, error) {
	if i >= len(a) {
		return "", errors.New("too few arguments – run \"hearthguard\" without arguments for help")
	}
	return a[i], nil
}

func (a args) minutes(i int) (int, error) {
	s, err := a.at(i)
	if err != nil {
		return 0, err
	}
	m, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%q: give the minutes as a number", s)
	}
	return m, nil
}

func run(cmdline []string) error {
	if len(cmdline) == 0 || slices.Contains([]string{"help", "-h", "--help"}, cmdline[0]) {
		fmt.Print(usage)
		return nil
	}
	cmd, a := cmdline[0], args(cmdline)
	if cmd == "setup-command" { // does not need the household
		key, err := parent.PublicKey()
		if err != nil {
			return err
		}
		fmt.Printf("On the child PC (copy the hearthguard-agent program there, then run):\n\n"+
			"  sudo ./hearthguard-agent setup -lock -remove-admin -user CHILDACCOUNT -key '%s'\n\n"+
			"Then here: hearthguard add-device ADDRESS CHILD\n", key)
		return nil
	}
	h, err := parent.OpenDefault(os.Getenv("HEARTHGUARD_TZ"), parent.SSH{})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	child := func(i int) (string, error) {
		s, err := a.at(i)
		if err != nil {
			return "", err
		}
		return h.FindChild(s)
	}
	device := func(i int) (string, error) {
		s, err := a.at(i)
		if err != nil {
			return "", err
		}
		return h.FindDevice(s)
	}
	// withChild/withDevice: command whose first argument is a child or a device.
	withChild := func(fn func(id string) error) error {
		id, err := child(1)
		if err != nil {
			return err
		}
		return fn(id)
	}
	withDevice := func(fn func(id string) error) error {
		id, err := device(1)
		if err != nil {
			return err
		}
		return fn(id)
	}

	switch cmd {
	case "status":
		syncErr := h.SyncAll(ctx)
		h.LookupGameNames()
		printStatus(h)
		if syncErr != nil {
			fmt.Println("\nNot reachable (the rules still apply there):\n ", strings.ReplaceAll(syncErr.Error(), "\n", "\n  "))
		}
		return nil
	case "add-child":
		name, err := a.at(1)
		if err != nil {
			return err
		}
		m, err := a.minutes(2)
		if err != nil {
			return err
		}
		_, err = h.AddChild(name, m)
		return err
	case "rules":
		return withChild(func(id string) error {
			m, err := a.minutes(2)
			if err != nil {
				return err
			}
			from, _ := a.at(3)
			until, _ := a.at(4)
			return h.SetRules(ctx, id, m, from, until)
		})
	case "add-device":
		host, err := a.at(1)
		if err != nil {
			return err
		}
		id, err := child(2)
		if err != nil {
			return err
		}
		return h.AddDevice(ctx, host, id)
	case "time":
		return withChild(func(id string) error {
			m, err := a.minutes(2)
			if err != nil {
				return err
			}
			return h.AddTime(ctx, id, m)
		})
	case "lock":
		return withChild(func(id string) error { return h.Block(ctx, id) })
	case "unlock":
		return withChild(func(id string) error { return h.Unblock(ctx, id) })
	case "remove-child":
		return withChild(h.RemoveChild)
	case "shutdown":
		return withDevice(func(id string) error {
			m := 0
			if len(a) > 2 {
				var err error
				if m, err = a.minutes(2); err != nil || m < 0 {
					return cmpErr(err, "minutes must be 0 or more")
				}
			}
			return h.Shutdown(ctx, id, m)
		})
	case "cancel-shutdown":
		return withDevice(func(id string) error { return h.CancelShutdown(ctx, id) })
	case "console":
		return withDevice(func(id string) error {
			if admin, err := a.at(2); err == nil {
				if err := h.SetAdmin(id, admin); err != nil {
					return err
				}
			}
			argv, err := h.ConsoleCommand(id)
			if errors.Is(err, parent.ErrNoAdmin) {
				return errors.New("admin account unknown – give it once: hearthguard console DEVICE ADMINACCOUNT")
			} else if err != nil {
				return err
			}
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		})
	case "uninstall":
		return withDevice(func(id string) error { return h.UninstallDevice(ctx, id) })
	case "uninstall-all":
		if ok, _ := a.at(1); ok != "yes" {
			return errors.New("this removes Hearthguard from ALL child PCs – confirm with: hearthguard uninstall-all yes")
		}
		return h.UninstallAll(ctx)
	case "remove-device":
		return withDevice(func(id string) error {
			force, _ := a.at(2)
			return h.RemoveDevice(ctx, id, force == "force")
		})
	}
	return fmt.Errorf("unknown command %q – run \"hearthguard\" for a list (since 0.7.0 all commands are in English)", cmd)
}

func cmpErr(err error, msg string) error {
	if err != nil {
		return err
	}
	return errors.New(msg)
}

func printStatus(h *parent.Household) {
	for _, c := range h.Children() {
		s := view.Child(c)
		fmt.Printf("%s: %s – %s\n", c.Name, s.Headline, s.Detail)
		if s.Games != "" {
			fmt.Println("  " + s.Games)
		}
		for _, d := range c.Devices {
			ds := view.Device(d, h.Loc)
			line := fmt.Sprintf("  %s (%s): %s", d.Name, d.Host, ds.Line)
			if ds.Error != "" {
				line += " – " + ds.Error
			}
			if ds.Shutdown != "" {
				line += " · " + ds.Shutdown
			}
			fmt.Println(line)
			if ds.Warning != "" {
				fmt.Println("    ⚠ " + ds.Warning)
			}
			if d.Status != nil && d.Err == "" {
				if l := view.LoadLine(d.Status.Load); l != "" {
					fmt.Println("    " + l)
				}
			}
		}
	}
}
