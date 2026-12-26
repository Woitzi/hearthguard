// Package view bereitet den Haushalt für die Oberfläche auf: Texte, Zustände,
// Benachrichtigungen. Reines Go (ohne Qt) – damit testbar.
package view

import (
	"fmt"
	"html"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Kind: Art des Zustands (färbt die Anzeige).
type Kind int

const (
	OK      Kind = iota // Zeit übrig
	Low                 // höchstens 15 Minuten übrig
	Blocked             // gesperrt, Sperrzeit oder aufgebraucht
)

// Color: Farbe für die Anzeige (gut lesbar auf hellem und dunklem Grund).
func (k Kind) Color() string {
	switch k {
	case Low:
		return "#ef6c00"
	case Blocked:
		return "#c62828"
	}
	return "#2e7d32"
}

type ChildState struct {
	Headline          string // z. B. „Noch 35 Min“
	Detail            string // Limit und Zeitfenster
	Kind              Kind
	UsedMin, LimitMin int
	Games             string // „Heute: Dota 2 40 Min, …“ oder ""
}

func Child(v parent.ChildView) ChildState {
	s := ChildState{UsedMin: v.UsedToday / 60, LimitMin: v.LimitToday / 60}
	switch {
	case v.Blocked:
		s.Headline, s.Kind = "Für heute gesperrt", Blocked
	case v.OutsideWindow:
		s.Headline, s.Kind = "Sperrzeit", Blocked
	case v.Remaining == 0:
		s.Headline, s.Kind = "Zeit aufgebraucht", Blocked
	default:
		s.Headline = fmt.Sprintf("Noch %s", Duration(v.Remaining))
		if v.Remaining <= 15*60 {
			s.Kind = Low
		}
	}
	s.Detail = fmt.Sprintf("%d von %d Min genutzt · Limit %d Min", s.UsedMin, s.LimitMin, v.Rules.LimitSeconds/60)
	if extra := (v.LimitToday - v.Rules.LimitSeconds) / 60; extra != 0 {
		s.Detail += fmt.Sprintf(" (%+d heute)", extra)
	}
	if v.Rules.From != "" {
		s.Detail += fmt.Sprintf(" · erlaubt %s–%s Uhr", v.Rules.From, v.Rules.Until)
	}
	if len(v.Games) > 0 {
		names := slices.SortedFunc(maps.Keys(v.Games), func(a, b string) int { return v.Games[b] - v.Games[a] })
		var parts []string
		for _, n := range names {
			parts = append(parts, fmt.Sprintf("%s %s", n, Duration(v.Games[n])))
		}
		s.Games = "Heute gespielt: " + strings.Join(parts, ", ")
	}
	return s
}

// Duration: „1 Std 5 Min“ bzw. „35 Min“ (abgerundet auf Minuten).
func Duration(sec int) string {
	m := sec / 60
	if m >= 60 {
		return fmt.Sprintf("%d Std %d Min", m/60, m%60)
	}
	return fmt.Sprintf("%d Min", m)
}

type DeviceState struct {
	Line     string // „spielt Dota 2“, „nicht erreichbar (zuletzt …)“
	Error    string // Fehlermeldung, wenn nicht erreichbar
	Online   bool
	Warning  string // z. B. Kinderkonto ist Administrator
	Shutdown string // „Geht aus um 20:15“ oder ""
}

// Device beschreibt ein Gerät.
func Device(d parent.DeviceView, loc *time.Location) DeviceState {
	var s DeviceState
	switch {
	case d.Err != "":
		s.Line, s.Error = "nicht erreichbar", d.Err
		if !d.LastSeen.IsZero() {
			s.Line += " (zuletzt " + d.LastSeen.In(loc).Format("02.01. 15:04") + ")"
		}
	case d.Status == nil:
		s.Line = "noch nicht abgefragt"
	case d.Game != "":
		s.Line, s.Online = "spielt "+d.Game, true
	case d.Status.Active:
		s.Line, s.Online = "angemeldet", true
	default:
		s.Line, s.Online = "an, Kind nicht angemeldet", true
	}
	if d.Status != nil && d.Status.ChildIsAdmin {
		s.Warning = "Das Kinderkonto hat Administrator-Rechte – damit kann Hearthguard abgeschaltet werden."
	} else if d.Status != nil && d.Status.ExecError != "" {
		s.Warning = "Programmstart-Sperre läuft nicht: " + d.Status.ExecError
	} else if d.Status != nil && d.Status.PeerError != "" {
		s.Warning = "Abgleich mit den anderen PCs des Kindes gestört: " + d.Status.PeerError
	} else if d.PeerWarning != "" {
		s.Warning = "Abgleich gestört: " + d.PeerWarning
	}
	if d.ShutdownAt != nil {
		s.Shutdown = "Geht aus um " + d.ShutdownAt.In(loc).Format("15:04")
	}
	return s
}

// Layout: Kennung der Kinder und Geräte. Ändert sie sich, wird die Anzeige
// neu aufgebaut; sonst werden nur Texte erneuert (offene Auswahllisten
// bleiben dann offen).
func Layout(children []parent.ChildView) string {
	var b strings.Builder
	for _, c := range children {
		b.WriteString(c.ID + "(")
		for _, d := range c.Devices {
			b.WriteString(d.ID + ",")
		}
		for _, r := range c.Requests { // jede Anfrage hat eigene Knöpfe
			b.WriteString("r" + r.ID + ",")
		}
		b.WriteString(")")
	}
	return b.String()
}

// Tooltip: Kurzüberblick für das Kontrollleisten-Symbol.
func Tooltip(children []parent.ChildView) string {
	if len(children) == 0 {
		return "Hearthguard – noch keine Kinder angelegt"
	}
	lines := []string{"Hearthguard"}
	for _, c := range children {
		lines = append(lines, c.Name+": "+Child(c).Headline)
	}
	return strings.Join(lines, "\n")
}

// Notice: Benachrichtigung für die Eltern.
type Notice struct{ Title, Text string }

// Merge fasst mehrere Benachrichtigungen zu einer zusammen (die Kontrollleiste
// zeigt meist nur die letzte an).
func Merge(n []Notice) (Notice, bool) {
	switch len(n) {
	case 0:
		return Notice{}, false
	case 1:
		return n[0], true
	}
	texts := make([]string, len(n))
	for i, x := range n {
		texts[i] = x.Text
	}
	return Notice{"Hearthguard", strings.Join(texts, "\n")}, true
}

// Notices vergleicht zwei Stände und meldet, was neu passiert ist: Zeit
// aufgebraucht, Gerät nicht mehr erreichbar (war vorher erreichbar).
func Notices(prev, cur []parent.ChildView) []Notice {
	before := map[string]parent.ChildView{}
	devBefore := map[string]parent.DeviceView{}
	for _, c := range prev {
		before[c.ID] = c
		for _, d := range c.Devices {
			devBefore[d.ID] = d
		}
	}
	var out []Notice
	for _, c := range cur {
		p, ok := before[c.ID]
		if ok && p.Remaining > 0 && c.Remaining == 0 && !c.Blocked && !c.OutsideWindow {
			out = append(out, Notice{"Zeit ist um", c.Name + " hat die Bildschirmzeit für heute aufgebraucht."})
		}
		for _, r := range c.Requests {
			if ok && !slices.ContainsFunc(p.Requests, func(x parent.ExecRequest) bool { return x.ID == r.ID }) {
				// Dateiname kommt vom Kind: Benachrichtigungen deuten HTML
				name := html.EscapeString(strings.Map(func(r rune) rune {
					if !unicode.IsPrint(r) {
						return '\uFFFD'
					}
					return r
				}, r.Name))
				out = append(out, Notice{"Programm gesperrt", c.Name + " wollte „" + name + "“ starten – " +
					"in Hearthguard erlauben oder ablehnen."})
			}
		}
		for _, d := range c.Devices {
			if p, ok := devBefore[d.ID]; ok && p.Err == "" && p.Status != nil && d.Err != "" {
				out = append(out, Notice{"Gerät nicht erreichbar", d.Name + " (" + c.Name + ") antwortet nicht. " +
					"Die Regeln gelten dort weiter; ausgeschaltet oder vom Netz getrennt?"})
			}
		}
	}
	return out
}

// LoadBar: eine Zeile der Auslastungsanzeige.
type LoadBar struct {
	Label   string
	Percent int    // 0–100
	Text    string // z. B. „6,1 von 16 GB“
}

// Loads: Anzeige der Auslastung (leer, wenn unbekannt). Nicht messbare
// Werte (Grafikkarte ohne Schnittstelle) fehlen.
func Loads(l *protocol.Load) []LoadBar {
	if l == nil {
		return nil
	}
	pct := func(used, total uint64) int {
		if total == 0 {
			return 0
		}
		return int(used * 100 / total)
	}
	var out []LoadBar
	for _, b := range []struct {
		label string
		v     float64
	}{{"Prozessor", l.CPU}, {"Grafikkarte", l.GPU}} {
		if b.v >= 0 {
			p := int(math.Round(b.v))
			out = append(out, LoadBar{b.label, p, fmt.Sprintf("%d %%", p)})
		}
	}
	if l.MemTotal > 0 {
		out = append(out, LoadBar{"Arbeitsspeicher", pct(l.MemUsed, l.MemTotal), gb(l.MemUsed, l.MemTotal)})
	}
	if l.VRAMTotal > 0 {
		out = append(out, LoadBar{"Grafikspeicher", pct(l.VRAMUsed, l.VRAMTotal), gb(l.VRAMUsed, l.VRAMTotal)})
	}
	return out
}

func gb(used, total uint64) string {
	f := func(b uint64) string {
		return strings.Replace(fmt.Sprintf("%.1f", float64(b)/(1<<30)), ".", ",", 1)
	}
	return f(used) + " von " + f(total) + " GB"
}

// LoadLine: Auslastung in einer Zeile (Kommandozeile).
func LoadLine(l *protocol.Load) string {
	var parts []string
	for _, b := range Loads(l) {
		parts = append(parts, b.Label+" "+b.Text)
	}
	return strings.Join(parts, " · ")
}
