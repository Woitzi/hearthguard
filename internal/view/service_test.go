package view

import (
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestService(t *testing.T) {
	for _, c := range []struct {
		s    remote.Service
		want string
	}{
		{remote.Service{Failed: true}, "✕ x|crashed"},
		{remote.Service{Failed: true, Restarting: true}, "✕ x|crashes again and again"},
		{remote.Service{Running: true, Enabled: true, CanEnable: true}, "● x|running"},
		{remote.Service{Running: true, CanEnable: true}, "● x|running, not after a restart"},
		{remote.Service{Active: true}, "● x|switched on"},
		{remote.Service{OnDemand: true, Enabled: true}, "○ x|starts when it is needed"},
		{remote.Service{Enabled: true}, "○ x|stopped until the next restart"},
		{remote.Service{}, "○ x|stopped"},
	} {
		c.s.Name, c.s.Description = "x", "x.service"
		if name, sub, state := Service(c.s); name+"|"+state != c.want || sub != "" {
			t.Errorf("%s|%s %q, want %s", name, state, sub, c.want)
		}
	}
	if s := (remote.Service{Name: "nginx", Description: "Web Server"}); !FindService(s, " web ") || FindService(s, "mail") {
		t.Error("search")
	}
}

func TestContainer(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, c := range []struct {
		c    remote.Container
		want string
		bad  bool
	}{
		{remote.Container{State: "running", Started: ago(time.Second)}, "● x|running for 1 minute", false},
		{remote.Container{State: "running", Started: ago(26 * time.Hour)}, "● x|running for 1 day", false},
		{remote.Container{State: "running", Health: "unhealthy"}, "✕ x|running, but reports a problem", true},
		{remote.Container{State: "restarting"}, "✕ x|crashes again and again", true},
		{remote.Container{State: "exited", ExitCode: 1, Ended: ago(3 * time.Hour)}, "✕ x|stopped with error 1, 3 hours ago", true},
		{remote.Container{State: "exited", ExitCode: 137, Ended: ago(90 * 24 * time.Hour)}, "○ x|stopped, 3 months ago", false},
		{remote.Container{State: "created"}, "○ x|never started", false},
	} {
		c.c.Name = "x"
		if name, _, state, bad := Container(c.c, now); name+"|"+state != c.want || bad != c.bad {
			t.Errorf("%s|%s %v, want %s", name, state, bad, c.want)
		}
	}
	list := []remote.Container{{ID: "1", Name: "a", Project: "p", NoStorage: true, Renewable: true}, {ID: "2", Name: "b", NoStorage: true}}
	if s := NoStorage(list, []string{"1", "2"}); s != "a" {
		t.Error(s)
	}
	vpn := []remote.Container{{ID: "1", Name: "vpn", Renewable: true}, {ID: "2", Name: "web", Network: "container:1", NoStorage: true}}
	if s := NoStorage(vpn, []string{"1"}); s != "web" { // stopped, but made again as well
		t.Error(s)
	}
	if names, groups := Projects(list); len(names) != 2 || names[1] != "" || len(groups["p"]) != 1 {
		t.Error(names, groups)
	}
}
