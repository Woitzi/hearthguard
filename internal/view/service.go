package view

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Service returns the name of a service with a mark for its state, what it is, and the state.
func Service(s remote.Service) (name, sub, state string) {
	sub = s.Description
	if sub == s.Name || sub == s.Name+".service" {
		sub = ""
	}
	switch {
	case s.Restarting:
		return "✕ " + s.Name, sub, i18n.T("crashes again and again")
	case s.Failed:
		return "✕ " + s.Name, sub, i18n.T("crashed")
	case s.Running:
		state = i18n.T("running")
		if s.CanEnable && !s.Enabled {
			state = i18n.T("running, not after a restart")
		}
		return "● " + s.Name, sub, state
	case s.Active:
		return "● " + s.Name, sub, i18n.T("switched on")
	case s.OnDemand:
		return "○ " + s.Name, sub, i18n.T("starts when it is needed")
	case s.Enabled:
		return "○ " + s.Name, sub, i18n.T("stopped until the next restart")
	}
	return "○ " + s.Name, sub, i18n.T("stopped")
}

// Container is the same for a Docker container. bad: it needs somebody to look after it.
func Container(c remote.Container, now time.Time) (name, sub, state string, bad bool) {
	sub = c.Image
	switch {
	case c.State == "restarting":
		return "✕ " + c.Name, sub, i18n.T("crashes again and again"), true
	case c.State == "paused":
		return "○ " + c.Name, sub, i18n.T("paused"), false
	case c.State == "running" && c.Health == "unhealthy":
		return "✕ " + c.Name, sub, i18n.T("running, but reports a problem"), true
	case c.State == "running":
		return "● " + c.Name, sub, fmt.Sprintf(i18n.T("running for %s"), age(now.Sub(c.Started))), false
	case c.State == "created":
		return "○ " + c.Name, sub, i18n.T("never started"), false
	case c.ExitCode != 0 && c.ExitCode != 137 && c.ExitCode != 143: // those two: stopped from outside
		return "✕ " + c.Name, sub, fmt.Sprintf(i18n.T("stopped with error %d, %s ago"), c.ExitCode, age(now.Sub(c.Ended))), true
	}
	return "○ " + c.Name, sub, fmt.Sprintf(i18n.T("stopped, %s ago"), age(now.Sub(c.Ended))), false
}

func age(d time.Duration) string {
	count := func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return fmt.Sprintf(many, n)
	}
	switch days := int(d.Hours() / 24); {
	case d < time.Hour:
		return count(max(int(d.Minutes()), 1), i18n.T("1 minute"), i18n.T("%d minutes"))
	case days < 1:
		return count(int(d.Hours()), i18n.T("1 hour"), i18n.T("%d hours"))
	case days < 60:
		return count(days, i18n.T("1 day"), i18n.T("%d days"))
	default:
		return fmt.Sprintf(i18n.T("%d months"), days/30)
	}
}

// Projects groups containers by their project; those without one come last, under "".
func Projects(list []remote.Container) (names []string, groups map[string][]remote.Container) {
	groups = map[string][]remote.Container{}
	for _, c := range list {
		if groups[c.Project] == nil {
			names = append(names, c.Project)
		}
		groups[c.Project] = append(groups[c.Project], c)
	}
	return names, groups
}

// NoStorage names the containers that would lose everything they have saved if those with these
// IDs are updated. Whoever uses their network is made again as well.
func NoStorage(all []remote.Container, ids []string) string {
	var chosen []remote.Container
	for _, c := range all {
		if c.Renewable && slices.Contains(ids, c.ID) {
			chosen = append(chosen, c)
		}
	}
	var names []string
	for _, c := range append(chosen, remote.Sharing(all, chosen)...) {
		if c.NoStorage {
			names = append(names, c.Name)
		}
	}
	return strings.Join(names, ", ")
}

// FindService: does what the user is looking for occur in it?
func FindService(s remote.Service, term string) bool {
	return strings.Contains(strings.ToLower(s.Name+" "+s.Description), strings.ToLower(strings.TrimSpace(term)))
}
