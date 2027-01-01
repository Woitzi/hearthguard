// Package view prepares the household for display: texts, states, notifications. Pure Go
// (no Qt), so it can be tested.
package view

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Kind: type of state (colors the display).
type Kind int

const (
	OK      Kind = iota // time left
	Low                 // at most 15 minutes left
	Blocked             // locked, outside the allowed hours or used up
)

// Color: display color (readable on light and dark backgrounds).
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
	Headline          string // e.g. "35 min left"
	Detail            string // limit and time window
	Kind              Kind
	UsedMin, LimitMin int
	Games             string // "Today: Dota 2 40 min, …" or ""
}

func Child(v parent.ChildView) ChildState {
	if v.NoScreenTime {
		return ChildState{} // just a group of PCs
	}
	if v.Rules.Office {
		return ChildState{Headline: i18n.T("Office"), Detail: i18n.T("no time rules, usage times are not recorded")}
	}
	s := ChildState{UsedMin: v.UsedToday / 60, LimitMin: v.LimitToday / 60}
	switch {
	case v.Blocked:
		s.Headline, s.Kind = i18n.T("Locked for today"), Blocked
	case v.OutsideWindow:
		s.Headline, s.Kind = i18n.T("Outside allowed hours"), Blocked
	case v.Remaining == 0:
		s.Headline, s.Kind = i18n.T("Time used up"), Blocked
	default:
		s.Headline = fmt.Sprintf(i18n.T("%s left"), Duration(v.Remaining))
		if v.Remaining <= 15*60 {
			s.Kind = Low
		}
	}
	s.Detail = fmt.Sprintf(i18n.T("%d of %d min used · limit %d min"), s.UsedMin, s.LimitMin, v.Rules.LimitSeconds/60)
	if extra := (v.LimitToday - v.Rules.LimitSeconds) / 60; extra != 0 {
		s.Detail += fmt.Sprintf(i18n.T(" (%+d today)"), extra)
	}
	if v.Rules.From != "" {
		s.Detail += fmt.Sprintf(i18n.T(" · allowed %s–%s"), v.Rules.From, v.Rules.Until)
	}
	if len(v.Games) > 0 {
		names := slices.SortedFunc(maps.Keys(v.Games), func(a, b string) int { return v.Games[b] - v.Games[a] })
		var parts []string
		for _, n := range names {
			parts = append(parts, fmt.Sprintf("%s %s", n, Duration(v.Games[n])))
		}
		s.Games = i18n.T("Played today: ") + strings.Join(parts, ", ")
	}
	return s
}

// Duration: "1 h 5 min" or "35 min" (rounded down to minutes).
func Duration(sec int) string {
	m := sec / 60
	if m >= 60 {
		return fmt.Sprintf(i18n.T("%d h %d min"), m/60, m%60)
	}
	return fmt.Sprintf(i18n.T("%d min"), m)
}

type DeviceState struct {
	Line     string // "playing Dota 2", "not reachable (last seen …)"
	Error    string // error message if not reachable
	Online   bool
	Warning  string // e.g. the managed account is an administrator
	Shutdown string // "Shuts down at 20:15", "Restarts at 20:15" or ""
	Specs    string // "Core i5-1235U · GeForce RTX 2050 · 16 GB memory" or ""
	Info     string // "Bazzite 45 · 120 of 476 GB free · …" or ""
}

// Device describes a device.
func Device(d parent.DeviceView, loc *time.Location) DeviceState {
	var s DeviceState
	switch {
	case d.Err != "":
		s.Line, s.Error = i18n.T("not reachable"), d.Err
		if !d.LastSeen.IsZero() {
			s.Line += i18n.T(" (last seen ") + d.LastSeen.In(loc).Format(i18n.T("Jan 2 15:04")) + ")"
		}
		if d.Waiting() {
			s.Line = i18n.T("waits for the other main PC")
		}
	case d.Status == nil:
		s.Line = i18n.T("not queried yet")
	case d.Game != "":
		s.Line, s.Online = i18n.T("playing ")+d.Game, true
	case d.Status.Active:
		s.Line, s.Online = i18n.T("logged in"), true
	default:
		s.Line, s.Online = i18n.T("on, nobody logged in"), true
	}
	if d.Status != nil {
		s.Info, s.Specs = info(d.Status.Info), specs(d.Status)
	}
	if d.SSH && d.Status != nil && len(d.Status.Users) > 0 && d.Err == "" {
		s.Line = strings.Join(d.Status.Users, ", ") + i18n.T(" is logged in")
	}
	if d.Local {
		s.Line = i18n.T("This PC") + " · " + s.Line
	}
	if d.Status != nil && d.Status.EmergencyOff {
		s.Warning = i18n.T("EMERGENCY OFF is active – no rules apply on this PC.")
	} else if strings.HasPrefix(d.Version, "0.5.") || strings.HasPrefix(d.Version, "0.6.") {
		// their program-start lock can deadlock and block every program start
		s.Warning = fmt.Sprintf(i18n.T("Agent %s can freeze this PC – run \"Set up PC\" again to update it."), d.Version)
	} else if d.Status != nil && d.Status.ChildIsAdmin {
		s.Warning = i18n.T("The account is an administrator. Admins are never locked, so no rules apply here.")
	} else if d.Status != nil && d.Status.PeerError != "" {
		s.Warning = i18n.T("Sync with the child's other PCs is failing: ") + d.Status.PeerError
	} else if d.NoTimeRules {
		s.Warning = i18n.T("Screen time does not apply on this PC. That needs the Hearthguard service: \"Set up PC\".")
	} else if d.PeerWarning != "" {
		s.Warning = i18n.T("Sync problem: ") + d.PeerWarning
	}
	if d.ShutdownAt != nil {
		s.Shutdown = i18n.T("Shuts down at ")
		if d.Restart {
			s.Shutdown = i18n.T("Restarts at ")
		}
		s.Shutdown += d.ShutdownAt.In(loc).Format("15:04")
	}
	return s
}

// specs: what is built in, in one line.
func specs(st *protocol.Status) string {
	if st.Info == nil || st.Info.CPU == "" {
		return ""
	}
	parts := append([]string{st.Info.CPU}, st.Info.Graphics...)
	if st.Load != nil && st.Load.MemTotal > 0 {
		parts = append(parts, fmt.Sprintf(i18n.T("%s memory"), Size(float64(st.Load.MemTotal))))
	}
	if st.Info.DiskTotal > 0 {
		parts = append(parts, fmt.Sprintf(i18n.T("%d GB storage"), st.Info.DiskTotal/1e9))
	}
	return strings.Join(parts, " · ")
}

// info: overview of the PC in one line.
func info(i *protocol.SysInfo) string {
	if i == nil {
		return ""
	}
	var parts []string
	if i.OS != "" {
		parts = append(parts, i.OS)
	}
	if i.DiskTotal > 0 {
		parts = append(parts, fmt.Sprintf(i18n.T("%d of %d GB free"), i.DiskFree/1e9, i.DiskTotal/1e9))
	}
	if up := Uptime(i); up != "" {
		parts = append(parts, up)
	}
	if i.RebootNeeded {
		parts = append(parts, i18n.T("⟳ restart needed (update installed)"))
	}
	return strings.Join(parts, " · ")
}

// Uptime: "running for 3 days", "" = not known.
func Uptime(i *protocol.SysInfo) string {
	switch h := i.UptimeSeconds / 3600; {
	case h >= 48:
		return fmt.Sprintf(i18n.T("running for %d days"), h/24)
	case i.UptimeSeconds > 0:
		return fmt.Sprintf(i18n.T("running for %d h"), h)
	}
	return ""
}

// Warning: what is wrong, and what helps.
func Warning(w parent.Warning, loc *time.Location) (text, help string) {
	day := w.Since.In(loc).Format(i18n.T("Jan 2"))
	switch w.Kind {
	case parent.WarnDisk:
		return fmt.Sprintf(i18n.T("Storage almost full: %s (%d %%)"), w.Name, w.N), i18n.T("Delete files or remove programs that nobody needs any more.")
	case parent.WarnSecurity:
		text = fmt.Sprintf(i18n.T("%d security updates waiting"), w.N)
		if w.N == 1 {
			text = i18n.T("1 security update waiting")
		}
		return text, fmt.Sprintf(i18n.T("Since %s. Install them under Updates."), day)
	case parent.WarnLists:
		return i18n.T("No search for updates for over a week"), i18n.T("This PC's lists are old, so security updates may be missing. Installing updates refreshes them.")
	case parent.WarnSystem:
		return i18n.T("System is over two weeks old"), i18n.T("A newer version is available. Install it under Updates, then restart.")
	case parent.WarnRestart:
		return i18n.T("Restart overdue"), fmt.Sprintf(i18n.T("An installed update has been waiting for it since %s."), day)
	case parent.WarnService:
		return fmt.Sprintf(i18n.T("Service crashed: %s"), w.Name), fmt.Sprintf(i18n.T("Noticed on %s. The reason, in the console of the PC: systemctl status %s"), day, w.Name)
	case parent.WarnBackup:
		return fmt.Sprintf(i18n.T("No backup for %d days (%s)"), w.N, w.Name), i18n.T("The reason is on the page of the PC under Backup.")
	case parent.WarnWholeBackup:
		return fmt.Sprintf(i18n.T("No backup of the whole PC for %d days (%s)"), w.N, w.Name), i18n.T("The reason is on the page of the PC under Backup.")
	case parent.WarnUnchecked:
		return i18n.T("Could not be checked completely"), fmt.Sprintf(i18n.T("Since %s, so warnings may be missing. The reason: hearthguard warnings"), day)
	case parent.WarnUnseen:
		return fmt.Sprintf(i18n.T("Not seen since %s"), day), i18n.T("Is it switched off for good? Then remove it in its settings.")
	}
	return w.Kind, "" // from a newer version
}

// Warnings returns the texts of what should be taken care of on a PC.
func Warnings(d parent.DeviceView, loc *time.Location, now time.Time) (out []string) {
	active, _ := d.DueWarnings(now)
	for _, w := range active {
		text, _ := Warning(w, loc)
		out = append(out, text)
	}
	return out
}

// WarningNotice: notification about new warnings.
func WarningNotice(news []parent.NewWarning, loc *time.Location) (Notice, bool) {
	const most = 5 // a notification does not show more
	var texts []string
	for i, n := range news {
		if i == most {
			texts = append(texts, fmt.Sprintf(i18n.T("and %d more"), len(news)-most))
			break
		}
		text, _ := Warning(n.Warning, loc)
		texts = append(texts, n.Device+": "+text)
	}
	return Notice{i18n.T("Warnings"), strings.Join(texts, "\n")}, len(news) > 0
}

// Layout: identifies the children and devices. If it changes, the display is rebuilt;
// otherwise only texts are refreshed (open drop-down lists then stay open).
func Layout(children []parent.ChildView) string {
	var b strings.Builder
	for _, c := range children {
		b.WriteString(c.ID + c.Name + "(")
		for _, d := range c.Devices {
			b.WriteString(d.ID + d.Name + d.Admin + ",")
		}
		b.WriteString(")")
	}
	return b.String()
}

// Tooltip: short overview for the system tray icon.
func Tooltip(children []parent.ChildView) string {
	if len(children) == 0 {
		return i18n.T("Hearthguard – no children added yet")
	}
	lines := []string{"Hearthguard"}
	for _, c := range children {
		lines = append(lines, strings.TrimSuffix(c.Name+": "+Child(c).Headline, ": "))
	}
	return strings.Join(lines, "\n")
}

// Notice: notification for the parents.
type Notice struct{ Title, Text string }

// Merge combines several notifications into one (the system tray usually shows only the
// last one).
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

// Notices compares two states and reports what is new: time used up, device no longer
// reachable (it was reachable before).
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
			out = append(out, Notice{i18n.T("Time is up"), c.Name + i18n.T(" has used up today's screen time.")})
		}
		lost := i18n.T("The rules still apply there; is it switched off or disconnected?")
		if c.NoScreenTime {
			lost = i18n.T("Is it switched off or disconnected?")
		}
		for _, d := range c.Devices {
			if p, ok := devBefore[d.ID]; ok && p.Err == "" && p.Status != nil && d.Err != "" {
				out = append(out, Notice{i18n.T("Device not reachable"), d.Name + " (" + c.Name + i18n.T(") is not responding. ") +
					lost})
			}
		}
	}
	return out
}

// LoadBar: one line of the load display.
type LoadBar struct {
	Label   string
	Percent int    // 0–100
	Text    string // e.g. "6.1 of 16 GB"
}

// Loads: load display (empty if unknown). Values that cannot be measured (graphics card
// without an interface) are left out.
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
	}{{i18n.T("CPU"), l.CPU}, {i18n.T("Graphics card"), l.GPU}} {
		if b.v >= 0 {
			p := int(math.Round(b.v))
			out = append(out, LoadBar{b.label, p, fmt.Sprintf("%d %%", p)})
		}
	}
	if l.MemTotal > 0 {
		out = append(out, LoadBar{i18n.T("Memory"), pct(l.MemUsed, l.MemTotal), gb(l.MemUsed, l.MemTotal)})
	}
	if l.VRAMTotal > 0 {
		out = append(out, LoadBar{i18n.T("Video memory"), pct(l.VRAMUsed, l.VRAMTotal), gb(l.VRAMUsed, l.VRAMTotal)})
	}
	return out
}

// Storage: bar for the system drive (nil if unknown). Its values come with every status, not
// with the load.
func Storage(i *protocol.SysInfo) []LoadBar {
	if i == nil || i.DiskTotal == 0 {
		return nil
	}
	used := i.DiskTotal - min(i.DiskFree, i.DiskTotal)
	return []LoadBar{DiskBar(i18n.T("Storage"), used, i.DiskTotal)}
}

// Summary: the bars for a list of PCs: CPU, memory and storage.
func Summary(st *protocol.Status) []LoadBar {
	var bars []LoadBar
	if st.Load != nil {
		l := *st.Load
		l.GPU, l.VRAMTotal = -1, 0
		bars = Loads(&l)
	}
	return append(bars, Storage(st.Info)...)
}

// DiskBar: how full a drive is.
func DiskBar(label string, used, total uint64) LoadBar {
	return LoadBar{label, int(used * 100 / max(total, 1)), fmt.Sprintf(i18n.T("%d of %d GB used"), used/1e9, total/1e9)}
}

func gb(used, total uint64) string {
	return Decimal(float64(used)/(1<<30), 1) + i18n.T(" of ") + Decimal(float64(total)/(1<<30), 1) + " GB"
}

// Decimal writes a number with the decimal separator of the language.
func Decimal(v float64, places int) string {
	s := strconv.FormatFloat(v, 'f', places, 64)
	if i18n.Lang() == "de" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Size writes a number of bytes with a suitable unit.
func Size(b float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for b >= 1000 && i < len(units)-1 {
		b /= 1024
		i++
	}
	places := 1
	if i == 0 || b >= 100 {
		places = 0
	}
	return Decimal(b, places) + " " + units[i]
}

// LoadLine: load in a single line (command line).
func LoadLine(l *protocol.Load) string {
	var parts []string
	for _, b := range Loads(l) {
		parts = append(parts, b.Label+" "+b.Text)
	}
	return strings.Join(parts, " · ")
}
