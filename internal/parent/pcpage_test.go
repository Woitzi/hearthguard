package parent

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestCatalogChecksum(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ctx := context.Background()
	pack := func(name string) string {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write([]byte(`<components><component type="desktop"><id>a</id><name>` + name + `</name><bundle type="flatpak">app/org.x.A/x86_64/stable</bundle></component></components>`))
		z.Close()
		return b.String()
	}
	good := pack("Good")
	raw := sha256.Sum256([]byte(good))
	sum := hex.EncodeToString(raw[:])
	served, source := pack("Evil"), "flathub"
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, script string) (string, string, error) {
			switch {
			case strings.Contains(script, "sha256sum <"):
				return "flatpak " + source + " " + sum + "\n", "", nil
			case strings.Contains(script, "flatpak list"):
				return "@@flatpak\norg.x.A\tGood\t\tflathub\norg.x.Other\tOther\t\tprivate\n@@packages\n@@end\n", "", nil
			case strings.Contains(script, "snapd.socket"): // no snapd
				return "", "", nil
			case strings.Contains(script, "appstream.xml.gz"):
				return served, "", nil
			case strings.Contains(script, "icons"):
				return "", "", context.Canceled
			}
			return "@@machine\nm\n@@host\npc\n@@end\n", "", nil
		}}
	}
	g, _ := h.AddOffice("A")
	id, err := h.AddSSHDevice(ctx, "pc", "boss", g)
	if err != nil {
		t.Fatal(err)
	}
	if apps, _, err := h.Programs(ctx, id, nil); err == nil || len(apps) != 2 || !apps[0].Installed {
		t.Fatalf("a catalog with a wrong checksum was accepted, or the installed ones are missing: %+v", apps)
	}
	served = good
	if apps, _, err := h.Programs(ctx, id, nil); err != nil || len(apps) != 2 || apps[0].Name != "Good" || !apps[0].Installed || apps[1].Name != "Other" {
		t.Fatalf("%+v %v", apps, err)
	}
	source = "other" // from the cache, but with this PC's name for the source
	if apps, _, err := h.Programs(ctx, id, nil); err != nil || apps[0].Remote != "other" {
		t.Errorf("%+v %v", apps, err)
	}
	a := catalog.App{Remote: "flathub", Icon: "a.png"}
	if IconFile("x", a) == IconFile("y", a) {
		t.Error("PCs share icons")
	}
}

// debianServer: a household with one Debian PC without a software center. nginx is
// installed on purpose, htop can be installed. installs counts the attempts.
func debianServer(t *testing.T) (h *Household, id string, installs *int) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	h, _ = Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	installs = new(int)
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, script string) (string, string, error) {
			const installed = "installed\tnginx\toptional\tweb server\n"
			switch {
			case strings.Contains(script, "updater get package htop"):
				*installs++
				return "", "", nil
			case strings.Contains(script, "flatpak list"):
				return "@@flatpak\n@@packages\n" + installed + "@@manual\nnginx\n@@end\n", "", nil
			case strings.Contains(script, "apt-cache"):
				return "@@found\nhtop - process viewer\nhtop-extra - more\naha - only in the long text\nnginx - web server\n@@installed\n" + installed + "@@end\n", "", nil
			case strings.Contains(script, "sha256sum <"), strings.Contains(script, "snapd.socket"):
				return "", "", nil
			}
			return "@@machine\nm\n@@host\npc\n@@end\n", "", nil
		}}
	}
	g, _ := h.AddOffice("A")
	id, err := h.AddSSHDevice(context.Background(), "pc", "boss", g)
	if err != nil {
		t.Fatal(err)
	}
	return h, id, installs
}

// Nothing to browse, but everything can be found.
func TestOnlySearch(t *testing.T) {
	ctx := context.Background()
	h, id, _ := debianServer(t)
	apps, note, err := h.Programs(ctx, id, nil)
	var names []string // the selection for servers, as far as the PC has it
	for _, a := range apps {
		if a.Installed != (a.Key() == "nginx") {
			t.Errorf("%+v", a)
		}
		names = append(names, a.Key())
	}
	if err != nil || note == "" || !slices.Equal(names, []string{catalog.DockerID, "htop", "nginx"}) || len(catalog.In(apps, "server")) != 3 {
		t.Errorf("%v %q %v", names, note, err)
	}
	for term, installed := range map[string]bool{"nginx": true, "htop-extra": false} {
		apps, err := h.SearchMore(ctx, id, term)
		if err != nil || len(apps) != 1 || apps[0].Key() != term || apps[0].Installed != installed {
			t.Errorf("%s: %+v %v", term, apps, err)
		}
	}
}
