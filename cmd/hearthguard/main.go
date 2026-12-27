// hearthguard: Eltern-Programm für die Kommandozeile (die Qt-App nutzt
// denselben Kern). Spricht per SSH mit den Kinder-PCs.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/view"
)

const usage = `Hearthguard – Eltern-Programm

  hearthguard status                      alle Geräte abgleichen und anzeigen
  hearthguard kind-neu NAME MINUTEN       Kind mit Tageslimit anlegen
  hearthguard regeln KIND MINUTEN [VON BIS]   Limit und Zeitfenster (HH:MM)
  hearthguard geraet-neu ADRESSE KIND     eingerichteten Kinder-PC hinzufügen
  hearthguard zeit KIND +30|-15           Zeit für heute geben/nehmen
  hearthguard sperren KIND                für heute sperren (meldet sofort ab)
  hearthguard freigeben KIND
  hearthguard aus GERÄT [MINUTEN]         ausschalten (sofort oder in X Min)
  hearthguard aus-abbrechen GERÄT
  hearthguard geraet-weg GERÄT [erzwingen]  Gerät freigeben und entfernen
  hearthguard deinstallieren GERÄT        Hearthguard ganz vom Kinder-PC entfernen
  hearthguard alle-deinstallieren ja      … von allen Kinder-PCs
  hearthguard kind-weg KIND
  hearthguard anfragen                    gesperrte Programmstarts und Freigaben zeigen
  hearthguard erlauben KIND KENNUNG       Programm freigeben (Kennung aus „anfragen“)
  hearthguard ablehnen KIND KENNUNG       Anfrage verwerfen (bleibt gesperrt)
  hearthguard entziehen KIND KENNUNG      Freigabe zurücknehmen
  hearthguard konsole GERÄT [ADMIN]       SSH-Konsole zum Admin-Konto des Kinder-PCs
                                          (ADMIN einmal angeben, wird gemerkt)
  hearthguard einrichten                  Befehl für einen neuen Kinder-PC zeigen

KIND/GERÄT: Name, ID oder (bei Geräten) Adresse.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

// args liest die Angaben eines Befehls; fehlende melden sich als Fehler.
type args []string

func (a args) at(i int) (string, error) {
	if i >= len(a) {
		return "", errors.New("zu wenige Angaben – siehe „hearthguard“ ohne Angaben")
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
		return 0, fmt.Errorf("%q: Minuten als Zahl angeben", s)
	}
	return m, nil
}

func run(cmdline []string) error {
	if len(cmdline) == 0 {
		fmt.Print(usage)
		return nil
	}
	cmd, a := cmdline[0], args(cmdline)
	if cmd == "einrichten" { // braucht den Haushalt nicht
		key, err := parent.PublicKey()
		if err != nil {
			return err
		}
		fmt.Printf("Auf dem Kinder-PC (Programm hearthguard-agent dorthin kopieren, dann):\n\n"+
			"  sudo ./hearthguard-agent setup -sperren -admin-entfernen -user KINDERKONTO -key '%s'\n\n"+
			"Danach hier: hearthguard geraet-neu ADRESSE KIND\n", key)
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
	// withChild/withDevice: Befehl mit Kind bzw. Gerät als erster Angabe.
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
			fmt.Println("\nNicht erreichbar (Regeln gelten dort trotzdem weiter):\n ", strings.ReplaceAll(syncErr.Error(), "\n", "\n  "))
		}
		return nil
	case "kind-neu":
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
	case "regeln":
		return withChild(func(id string) error {
			m, err := a.minutes(2)
			if err != nil {
				return err
			}
			from, _ := a.at(3)
			until, _ := a.at(4)
			return h.SetRules(ctx, id, m, from, until)
		})
	case "geraet-neu":
		host, err := a.at(1)
		if err != nil {
			return err
		}
		id, err := child(2)
		if err != nil {
			return err
		}
		return h.AddDevice(ctx, host, id)
	case "zeit":
		return withChild(func(id string) error {
			m, err := a.minutes(2)
			if err != nil {
				return err
			}
			return h.AddTime(ctx, id, m)
		})
	case "sperren":
		return withChild(func(id string) error { return h.Block(ctx, id) })
	case "freigeben":
		return withChild(func(id string) error { return h.Unblock(ctx, id) })
	case "kind-weg":
		return withChild(h.RemoveChild)
	case "aus":
		return withDevice(func(id string) error {
			m := 0
			if len(a) > 2 {
				var err error
				if m, err = a.minutes(2); err != nil || m < 0 {
					return cmpErr(err, "Minuten ab 0 angeben")
				}
			}
			return h.Shutdown(ctx, id, m)
		})
	case "aus-abbrechen":
		return withDevice(func(id string) error { return h.CancelShutdown(ctx, id) })
	case "anfragen":
		syncErr := h.SyncAll(ctx)
		printRequests(h)
		if syncErr != nil {
			fmt.Println("\nNicht erreichbar (dortige Anfragen fehlen):\n ", strings.ReplaceAll(syncErr.Error(), "\n", "\n  "))
		}
		return nil
	case "erlauben", "ablehnen", "entziehen":
		return withChild(func(id string) error {
			key, err := a.at(2)
			if err != nil {
				return err
			}
			switch cmd {
			case "erlauben":
				err = h.AllowExec(ctx, id, key)
			case "ablehnen":
				err = h.DismissExec(ctx, id, key)
			default:
				err = h.RevokeExec(ctx, id, key)
			}
			if err == nil {
				fmt.Println("Erledigt.")
			}
			return err
		})
	case "konsole":
		return withDevice(func(id string) error {
			if admin, err := a.at(2); err == nil {
				if err := h.SetAdmin(id, admin); err != nil {
					return err
				}
			}
			argv, err := h.ConsoleCommand(id)
			if errors.Is(err, parent.ErrNoAdmin) {
				return errors.New("Admin-Konto unbekannt – einmal angeben: hearthguard konsole GERÄT ADMINKONTO")
			} else if err != nil {
				return err
			}
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		})
	case "deinstallieren":
		return withDevice(func(id string) error { return h.UninstallDevice(ctx, id) })
	case "alle-deinstallieren":
		if ok, _ := a.at(1); ok != "ja" {
			return errors.New("entfernt Hearthguard von ALLEN Kinder-PCs – bestätigen mit: hearthguard alle-deinstallieren ja")
		}
		return h.UninstallAll(ctx)
	case "geraet-weg":
		return withDevice(func(id string) error {
			force, _ := a.at(2)
			return h.RemoveDevice(ctx, id, force == "erzwingen")
		})
	}
	fmt.Print(usage)
	return nil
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
		if n := len(c.Requests); n > 0 {
			fmt.Printf("  %d gesperrte Programmstarts warten auf Entscheidung – „hearthguard anfragen“\n", n)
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

// printRequests zeigt je Kind die gesperrten Programmstarts und Freigaben.
func printRequests(h *parent.Household) {
	now := h.Now()
	for _, c := range h.Children() {
		fmt.Printf("%s:\n", c.Name)
		if len(c.Requests) == 0 {
			fmt.Println("  keine offenen Anfragen")
		}
		for _, r := range c.Requests {
			hint := "erlauben/ablehnen"
			if !r.CanAllow() {
				hint = "nur ablehnen"
			}
			fmt.Printf("  [%s] %s – %s, %d×, %s auf %s (%s)\n      %s\n", r.ID, r.Name, r.Reason, r.Count,
				parent.RequestAge(r.At.In(h.Loc), now.In(h.Loc)), strings.Join(r.Devices, ", "), hint, r.Path)
		}
		for _, ap := range c.Approvals {
			fmt.Printf("  freigegeben [%s] %s\n", ap.ID, cmp.Or(ap.Name, ap.SHA256))
		}
	}
}
