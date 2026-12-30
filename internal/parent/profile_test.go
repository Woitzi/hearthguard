package parent

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestProfiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "h.json")
	h, _ := Open(file, time.Local, noAgent{t})
	all, err := h.Profiles()
	if err != nil || len(all) != 4 {
		t.Fatalf("%d %v", len(all), err)
	}
	for _, p := range all {
		for _, x := range p.Programs {
			for _, k := range x.Keys {
				if !remote.SafeName.MatchString(k) && !remote.PackageName.MatchString(k) && !remote.SnapName.MatchString(k[min(5, len(k)):]) {
					t.Errorf("%s: %q", x.Name, k)
				}
			}
		}
		if err := h.RemoveProfile(p.ID); err != nil {
			t.Error(err)
		}
	}
	h, _ = Open(file, time.Local, noAgent{t})
	if all, _ := h.Profiles(); len(all) != 0 {
		t.Error("deleted templates came back")
	}
	id, err := h.AddProfile("Office")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddProfile("office"); err == nil {
		t.Error("two profiles with the same name")
	}
	if h.RenameProfile(id, " ") == nil || h.RenameProfile(id, "Büro") != nil {
		t.Error("rename")
	}
	for range 2 {
		if _, err := h.AddToProfile(id, "", "nginx"); err != nil {
			t.Error(err)
		}
	}
	g, _ := h.AddOffice("A")
	if h.SetGroupProfile(g, "x") == nil || h.SetGroupProfile(g, id) != nil {
		t.Error("choose")
	}
	if p, ok := h.GroupProfile(g); !ok || p.Name != "Büro" || len(p.Programs) != 1 {
		t.Errorf("%+v", p)
	}
	h.RemoveProfile(id)
	if _, ok := h.GroupProfile(g); ok {
		t.Error("the group still has the deleted profile")
	}
}

func TestApplyProfile(t *testing.T) {
	ctx := context.Background()
	h, id, installs := debianServer(t)
	p := Profile{Programs: []ProfileProgram{{"Web", []string{"org.x.Web", "nginx"}}, {"Viewer", []string{"org.x.Viewer", "htop"}}}}
	s, err := h.compare(ctx, id, p)
	if err != nil || len(s.missing) != 1 || s.missing[0].Name != "Viewer" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := h.ApplyProfile(ctx, id, p); err != nil || *installs != 1 {
		t.Errorf("%d %v", *installs, err)
	}
	p.Programs = slices.Insert(p.Programs, 0, ProfileProgram{"None", []string{"org.x.None"}})
	if _, err := h.ApplyProfile(ctx, id, p); err == nil || *installs != 2 {
		t.Errorf("one failure stopped the others, or was not reported: %d %v", *installs, err)
	}
}

func TestAddToProfile(t *testing.T) {
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	id, _ := h.AddProfile("A")
	for _, bad := range []string{"", "Libre Office", "snap:", "-x", "snap:a b"} {
		if _, err := h.AddToProfile(id, "x", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for name, key := range map[string]string{"GNU Image Manipulation Program": "org.gimp.GIMP", "gimp": "gimp", "GIMP": "snap:gimp", "libssl1.0.0": "libssl1.0.0", "Other": "org.other.GIMP"} {
		if _, err := h.AddToProfile(id, name, key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
	ps, _ := h.Profiles()
	for _, p := range ps {
		if p.ID == id && len(p.Programs) != 3 {
			t.Errorf("%+v", p.Programs)
		}
	}
}

// What a PC has in another form is not missing, and a new PC needs no catalog.
func TestOtherForms(t *testing.T) {
	ctx := context.Background()
	out, installed := "", ""
	h, id, _ := debianServer(t)
	h.pc = func(Device) remote.PC {
		return remote.PC{Shell: func(_ context.Context, script string) (string, string, error) {
			switch {
			case strings.Contains(script, "updater get "):
				installed += script
			case strings.Contains(script, "flatpak list"):
				return out, "", nil
			}
			return "", "", nil
		}}
	}
	all, _ := h.Profiles()
	office := all[slices.IndexFunc(all, func(p Profile) bool { return strings.Contains(p.Name, "ffice") })]
	out = "@@flatpak\n@@sources\nflathub\n@@packages\n@@rpm\nfirefox\nlibreoffice-writer\n@@snaps\n@@snapsfailed\n@@end\n"
	s, err := h.compare(ctx, id, office)
	if err != nil || !s.in.Flathub || len(s.missing) != len(office.Programs)-3 || len(s.unknown) != 1 || s.unknown[0].Name != "Thunderbird" {
		t.Errorf("%+v %v", s, err)
	}
	if _, err := h.CheckProfile(ctx, id, office); err == nil {
		t.Error("unknown programs not mentioned")
	}
	if _, err := h.ApplyProfile(ctx, id, office); err == nil || !strings.Contains(installed, "flatpak com.rustdesk.RustDesk flathub") {
		t.Errorf("%q %v", installed, err)
	}

	// Ubuntu: the deb of Firefox is only a shell, VLC is there as a snap
	out = "@@flatpak\n@@packages\ninstalled\tfirefox\toptional\tTransitional package - firefox -> firefox snap\n@@snaps\n" +
		`[{"name":"vlc","type":"app","apps":[{"name":"vlc"}]}]` + "\n@@end\n"
	s, err = h.compare(ctx, id, office)
	if err != nil || len(s.missing) != len(office.Programs)-1 || len(s.unknown) != 0 {
		t.Errorf("%+v %v", s, err)
	}
}

func TestFindAny(t *testing.T) {
	h, id, _ := debianServer(t)
	keys := []string{"org.x.Viewer", "htop"}
	for _, c := range []struct {
		apps []catalog.App
		want string
	}{
		{nil, "org.x.Viewer"}, // no catalog yet
		{[]catalog.App{{ID: "org.x.Old", Remote: "flathub", Installed: true}}, "org.x.Viewer"},
		{[]catalog.App{{ID: "org.x.Other", Remote: "flathub"}}, "htop"}, // Flathub does not have it
	} {
		if a, err := h.findAny(context.Background(), id, c.apps, true, keys, "flathub"); err != nil || a.Key() != c.want {
			t.Errorf("%+v %v, want %s", a, err, c.want)
		}
	}
}

func TestProfileWithoutDocker(t *testing.T) {
	if _, err := (&Household{}).AddToProfile("x", "Docker", "docker-engine"); err == nil || errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}
