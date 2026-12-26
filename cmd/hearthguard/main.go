// hearthguard: Eltern-Programm für die Kommandozeile (die Qt-App nutzt
// denselben Kern). Spricht per SSH mit den Kinder-PCs.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/Woitzi/hearthguard/internal/parent"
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
  hearthguard kind-weg KIND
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
			"  sudo ./hearthguard-agent setup -user KINDERKONTO -key '%s'\n\n"+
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
		state := fmt.Sprintf("noch %d Min", c.Remaining/60)
		switch {
		case c.Blocked:
			state = "für heute gesperrt"
		case c.OutsideWindow:
			state = "Sperrzeit"
		case c.Remaining == 0:
			state = "Zeit aufgebraucht"
		}
		win := "ganzer Tag"
		if c.Rules.From != "" {
			win = c.Rules.From + "–" + c.Rules.Until
		}
		fmt.Printf("%s: %d von %d Min genutzt, %s (Limit %d Min, %s)\n", c.Name,
			c.UsedToday/60, c.LimitToday/60, state, c.Rules.LimitSeconds/60, win)
		for name, sec := range c.Games {
			fmt.Printf("    spielte %s: %d Min\n", name, sec/60)
		}
		for _, d := range c.Devices {
			line := "  " + d.Name + " (" + d.Host + "): "
			switch {
			case d.Err != "":
				line += "nicht erreichbar – " + d.Err
			case d.Status != nil && d.Status.Active:
				line += "angemeldet"
			default:
				line += "nicht angemeldet"
			}
			if d.Status != nil && d.Status.ChildIsAdmin {
				line += " ⚠ Kinderkonto ist Administrator!"
			}
			if d.ShutdownAt != nil {
				line += ", geht aus um " + d.ShutdownAt.In(h.Loc).Format("15:04")
			}
			fmt.Println(line)
		}
	}
}
