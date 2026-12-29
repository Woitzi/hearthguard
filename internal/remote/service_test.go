package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"
)

func TestServiceScripts(t *testing.T) {
	for name, s := range map[string]string{"service": serviceScript(), "containers": dockerCommon + dockerAlive, "update": dockerCommon + dockerUpdate} {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", name, err, out)
		}
	}
	// the shell on the PC has to protect the same services as the list shown here
	pattern := strings.Join(protectedServices, "|")
	for name, want := range map[string]bool{"ssh": true, "sshd@1": true, "systemd-logind": true, "hearthguard-vpn-guard": true, "wg-quick@hearthguard": true, "docker": false, "nginx": false, "sshguard": false} {
		out, err := exec.Command("sh", "-c", `case $1 in `+pattern+`) echo yes ;; esac`, "sh", name).Output()
		if err != nil || (strings.TrimSpace(string(out)) == "yes") != want || matches(protectedServices, name) != want {
			t.Errorf("%s: %q %v", name, out, err)
		}
	}
}

func TestParseServices(t *testing.T) {
	unit := func(id, load, active, sub, file, kind string) string {
		return "Type=" + kind + "\nId=" + id + ".service\nDescription=About " + id + "\nLoadState=" + load + "\nActiveState=" + active + "\nSubState=" + sub + "\nUnitFileState=" + file + "\n"
	}
	list := parseServices(map[string]string{"enabled": "cups.socket\n", "disabled": "card.socket\n", "waiting": "cups.socket\n", "services": strings.Join([]string{
		unit("zed", "loaded", "active", "running", "enabled", "simple"), unit("ssh", "loaded", "active", "running", "enabled", "notify"), unit("ssh", "loaded", "active", "running", "enabled", "notify"),
		unit("gone", "not-found", "inactive", "dead", "", ""), unit("broken", "loaded", "failed", "failed", "enabled", "simple"), unit("loop", "loaded", "activating", "auto-restart", "disabled", "simple"),
		unit("off", "loaded", "inactive", "dead", "enabled", "simple"), unit("never", "loaded", "inactive", "dead", "disabled", "simple"), unit("once", "loaded", "active", "exited", "static", "oneshot"),
		unit("own", "loaded", "active", "exited", "enabled", "oneshot") + "FragmentPath=/etc/systemd/system/own.service\n", unit("cups", "loaded", "inactive", "dead", "disabled", "simple") + "TriggeredBy=cups.path cups.socket\n",
		unit("card", "loaded", "inactive", "dead", "indirect", "simple"), // its socket was switched off, it can be switched on again
	}, "\n")})
	got := ""
	for _, s := range list {
		got += s.Name
		for _, x := range []struct {
			on   bool
			mark string
		}{{s.Failed, "!"}, {s.Running, "+"}, {s.Active, "a"}, {s.OnDemand, "d"}, {s.Restarting, "r"}, {s.System, "s"}, {s.Protected, "p"}, {s.CanEnable, "e"}} {
			if x.on {
				got += x.mark
			}
		}
		got += " "
	}
	if want := "broken!e loop!re onceas ownae ssh+sp zed+e cardse cupsde neverse offe "; got != want {
		t.Errorf("%s", got)
	}
}

// What is not allowed must not even reach the PC.
func TestServiceInput(t *testing.T) {
	ctx := context.Background()
	pc := PC{Shell: func(context.Context, string) (string, string, error) {
		t.Error("asked the PC")
		return "", "", nil
	}}
	for _, name := range []string{"", "-x", "a b", "a;id", "$(id)", "*"} {
		if pc.ChangeService(ctx, "", name, ServiceStop) == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if pc.ChangeService(ctx, "", "nginx", "mask") == nil || pc.ChangeContainers(ctx, "", "rm", []Container{{ID: strings.Repeat("a", 64)}}) == nil {
		t.Error("accepted an unknown action")
	}
	if pc.ChangeContainers(ctx, "", ContainerStop, []Container{{ID: "a;id"}}) == nil {
		t.Error("accepted a wrong ID")
	}
	if _, err := pc.ContainerLog(ctx, "", "--help"); err == nil {
		t.Error("accepted a wrong ID")
	}
	if pc.UpdateContainers(ctx, "", []Container{{Service: "a;id"}}, nil, false) == nil || pc.UpdateContainers(ctx, "", []Container{{Service: "a"}, {Service: "b", Project: "other"}}, nil, false) == nil {
		t.Error("accepted a wrong project")
	}
}

func TestContainers(t *testing.T) {
	id := func(c string) string { return strings.Repeat(c, 64) }
	line := func(c, name, state, project, service, network string) string {
		b, _ := json.Marshal([]any{id(c), "/" + name, "img:1", "sha256:" + c, state, "", "2026-12-01T10:00:00.5Z", "0001-01-01T00:00:00Z", 0, project, service, "/srv/" + project, "docker-compose.yml", network, len(network) - 1})
		return string(b) + "\n"
	}
	list := parseContainers(map[string]string{
		"containers": line("a", "alone", "running", "", "", "bridge") + line("b", "web", "running", "stack", "web", "container:vpn") + line("c", "vpn", "running", "stack", "vpn", "x") +
			line("d", "off", "exited", "stack", "off", "x") + line("e", "built", "running", "stack", "built", "x") + line("f", "two-1", "running", "stack", "two", "x") + line("9", "two-2", "running", "stack", "two", "x") +
			line("8", "lost", "running", "lost", "lost", "x") + "broken\n",
		"images":   `["sha256:b",["img@sha256:1"]]` + "\n" + `["sha256:c",["img@sha256:1"]]` + "\n" + `["sha256:d",["img@sha256:1"]]` + "\n" + `["sha256:e",[]]` + "\n" + `["sha256:f",["i@sha256:1"]]` + "\n" + `["sha256:9",["i@sha256:1"]]` + "\n" + `["sha256:8",["i@sha256:1"]]` + "\n",
		"projects": "/srv/stack\tdocker-compose.yml\n",
	})
	got := ""
	for _, c := range list {
		got += c.Name
		if c.Renewable {
			got += "+"
		}
		got += " "
	}
	if got != "lost built off two-1 two-2 vpn+ web+ alone " {
		t.Error(got)
	}
	vpn, web := list[5], list[6]
	if s := Sharing(list, []Container{vpn}); len(s) != 1 || s[0].Name != "web" || len(Sharing(list, s)) != 0 {
		t.Errorf("%+v", s)
	}
	if o := InOrder([]Container{web, vpn}); o[0].Name != "vpn" || o[1].Name != "web" {
		t.Errorf("%+v", o)
	}
	if !vpn.NoStorage || web.NoStorage {
		t.Error("storage")
	}
}

func TestImageRef(t *testing.T) {
	for image, want := range map[string]string{
		"nginx": "registry-1.docker.io library/nginx latest", "nginx:alpine": "registry-1.docker.io library/nginx alpine", "prom/prometheus:v3": "registry-1.docker.io prom/prometheus v3",
		"lscr.io/linuxserver/duplicati:latest": "lscr.io linuxserver/duplicati latest", "localhost:5000/a/b": "localhost:5000 a/b latest", "docker.io/x/y": "registry-1.docker.io x/y latest",
	} {
		if r, n, tag, ok := imageRef(image); !ok || r+" "+n+" "+tag != want {
			t.Errorf("%s: %s %s %s", image, r, n, tag)
		}
	}
	for _, image := range []string{"nginx@sha256:abc", "sha256:abc"} {
		if _, _, _, ok := imageRef(image); ok {
			t.Error(image)
		}
	}
}

func TestFindNewer(t *testing.T) {
	var host string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			if r.URL.Query().Get("scope") == "repository:my/app:pull" {
				w.Write([]byte(`{"access_token":"T"}`))
			}
		case r.URL.Path == "/v2/my/app/manifests/1" && r.Header.Get("Authorization") == "Bearer T" && r.Method == http.MethodHead:
			w.Header().Set("Docker-Content-Digest", "sha256:new")
		default:
			w.Header().Set("WWW-Authenticate", `Bearer realm="https://`+host+`/token",service="s"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host = u.Host
	if _, err := imageDigest(t.Context(), host+"/my/app:1"); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Error("asked an address of this network:", err)
	}
	for address, ok := range map[string]bool{"1.1.1.1:443": true, "[2606:4700::1111]:443": true, "10.0.0.1:443": false, "[::ffff:192.168.0.1]:443": false, "169.254.1.1:443": false, "[fd00::1]:443": false, "[::1]:443": false, "100.64.0.1:443": false} {
		if (publicAddress(address) == nil) != ok {
			t.Error(address)
		}
	}
	old := imageClient
	imageClient = srv.Client()
	defer func() { imageClient = old }()
	list := []Container{{Image: host + "/my/app:1", Digests: []string{"x@sha256:old"}}, {Image: host + "/my/app:1", Digests: []string{"x@sha256:new"}},
		{Image: host + "/secret/app", Digests: []string{"x@sha256:old"}}, {Image: "built-here"}}
	unknown := FindNewer(t.Context(), list)
	if !list[0].Newer || list[1].Newer || list[2].Newer || len(unknown) != 1 || !strings.Contains(unknown[0], "secret") {
		t.Errorf("%+v %v", list, unknown)
	}
	if !errors.Is(dockerError(errors.New("x\n@dock-off")), ErrNoDocker) {
		t.Error("not recognized")
	}
}
