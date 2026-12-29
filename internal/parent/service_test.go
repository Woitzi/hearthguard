package parent

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestContainers(t *testing.T) {
	ids := map[string]string{}
	for i, name := range []string{"app", "vpn", "off", "alone"} {
		ids[name] = strings.Repeat(string("abcd"[i]), 64)
	}
	image := "sha256:" + strings.Repeat("e", 64)
	row := func(name, state, project, network string) string {
		b, _ := json.Marshal([]any{ids[name], "/" + name, name + ":1", image, state, "", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", 0,
			project, map[bool]string{true: name}[project != ""], "/srv", "/srv/compose.yml", network, 1})
		return string(b) + "\n"
	}
	list := "@@containers\n" + row("app", "running", "p", "container:"+ids["vpn"]) + row("vpn", "running", "p", "bridge") +
		row("off", "exited", "p", "container:"+ids["vpn"]) + row("alone", "running", "", "bridge") +
		"@@some\n@@images\n[\"" + image + "\",[\"x@" + image + "\"]]\n@@projects\n/srv\t/srv/compose.yml\n@@end\n"
	var ran []string
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, s string) (string, string, error) {
			if strings.Contains(s, "@@containers") {
				return list, "", nil
			}
			if strings.Contains(s, "as_root sh -c") {
				last, _, _ := strings.Cut(s[strings.LastIndex(s, " sh ")+4:], "\n") // only the arguments
				for name, id := range ids {
					last = strings.ReplaceAll(last, id, name)
				}
				ran = append(ran, strings.ReplaceAll(last, "'", ""))
			}
			return "", "", nil
		}}
	}
	h.change(func() error {
		h.d.Devices = append(h.d.Devices, &Device{ID: "dev", Name: "pc", Host: "pc.local", SSH: true, Admin: "boss"})
		return nil
	})
	h.SetPassword("dev", "secret")

	for _, c := range []struct {
		what   string
		chosen []string
		want   []string
	}{
		{remote.ContainerRestart, []string{"app", "vpn"}, []string{"restart vpn app"}}, // the network first
		{remote.ContainerRestart, []string{"vpn"}, []string{"restart vpn app"}},        // off stays off
		{remote.ContainerStop, []string{"app", "vpn"}, []string{"stop app vpn"}},
		{remote.ContainerStart, []string{"vpn"}, []string{"start vpn", "restart app"}},
		{remote.ContainerStart, []string{"alone"}, []string{"start alone"}},
	} {
		ran = nil
		var chosen []string
		for _, n := range c.chosen {
			chosen = append(chosen, ids[n])
		}
		if err := h.ChangeContainers(t.Context(), "dev", c.what, chosen); err != nil || !slices.Equal(ran, c.want) {
			t.Errorf("%s %v: %q %v", c.what, c.chosen, ran, err)
		}
	}
	if err := h.ChangeContainers(t.Context(), "dev", remote.ContainerStop, []string{"gone"}); !errors.Is(err, errNoContainer) {
		t.Error(err)
	}

	ran = nil
	changed, err := h.UpdateContainers(t.Context(), "dev", []string{ids["vpn"], ids["alone"]}, false)
	if err != nil || len(changed) != 0 || len(ran) != 1 || !strings.HasPrefix(ran[0], "p /srv /srv/compose.yml vpn vpn app off check") {
		t.Errorf("%q %v %v", ran, changed, err)
	}
	if _, err := h.UpdateContainers(t.Context(), "dev", []string{ids["alone"]}, false); !errors.Is(err, errNoContainer) {
		t.Error("made without Compose:", err)
	}
}
