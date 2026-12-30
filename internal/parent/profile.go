package parent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/protocol"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Program profiles: named lists of programs that the PCs of a group should have. They only
// ever add programs, nothing is removed because of them.

type Profile struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Programs []ProfileProgram `json:"programs"`
}

// ProfileProgram can be had in several ways (catalog.App.Key), the preferred one first: not
// every PC has Flatpak. One of them is enough.
type ProfileProgram struct {
	Name string   `json:"name"`
	Keys []string `json:"keys"`
}

// flatpakID tells the ID of a Flatpak from a package such as libssl1.0.0.
var flatpakID = regexp.MustCompile(`^[A-Za-z_]\w*(\.[A-Za-z_][\w-]*){2,}$`)

// alsoAs: other packages and snaps that prove that a program is there. They are not
// installed: some come from the maker, others are only a part of the program.
var alsoAs = map[string][]string{
	"org.libreoffice.LibreOffice":           {"libreoffice-writer"}, // Ubuntu and Fedora
	"com.nextcloud.desktopclient.nextcloud": {"nextcloud-client", "snap:nextcloud-desktop-client"},
	"com.rustdesk.RustDesk":                 {"rustdesk", "snap:rustdesk"},
}

// templates are the profiles that exist from the start; they can be changed and deleted
// like all others. The IDs are those of Flathub, then snaps, Debian and Ubuntu.
func templates() []*Profile {
	p := func(name string, keys ...string) ProfileProgram { return ProfileProgram{name, keys} }
	office := p("LibreOffice", "org.libreoffice.LibreOffice", "libreoffice")
	mail := p("Thunderbird", "org.mozilla.thunderbird", "snap:thunderbird", "thunderbird")
	web := p("Firefox", "org.mozilla.firefox", "snap:firefox", "firefox-esr", "firefox")
	pdf := p("Okular (PDF)", "org.kde.okular", "okular")
	passwords := p("KeePassXC", "org.keepassxc.KeePassXC", "keepassxc")
	media := p("VLC", "org.videolan.VLC", "vlc")
	support := p("RustDesk", "com.rustdesk.RustDesk") // remote support; Debian and Ubuntu have no package
	list := []*Profile{
		{Name: i18n.T("Office standard"), Programs: []ProfileProgram{office, mail, web, pdf,
			p("PDF Arranger", "com.github.jeromerobert.pdfarranger", "pdfarranger"),
			p("Simple Scan", "org.gnome.SimpleScan", "simple-scan"), passwords, media, support}},
		{Name: i18n.T("Working from home"), Programs: []ProfileProgram{office, mail, web, pdf, passwords,
			p("Nextcloud", "com.nextcloud.desktopclient.nextcloud", "nextcloud-desktop"),
			p("Jitsi Meet", "org.jitsi.jitsi-meet"),
			p("Remmina", "org.remmina.Remmina", "remmina"), support}},
		{Name: i18n.T("Learning"), Programs: []ProfileProgram{web,
			p("GCompris", "org.kde.gcompris", "gcompris-qt"),
			p("Tux Paint", "org.tuxpaint.Tuxpaint", "tuxpaint"),
			p("KTouch", "org.kde.ktouch", "ktouch"),
			p("Scratch", "edu.mit.Scratch", "scratch"),
			p("GeoGebra", "org.geogebra.GeoGebra", "geogebra"),
			p("Stellarium", "org.stellarium.Stellarium", "stellarium"), support}},
		{Name: i18n.T("Creative"), Programs: []ProfileProgram{media,
			p("GIMP", "org.gimp.GIMP", "gimp"),
			p("Krita", "org.kde.krita", "krita"),
			p("Inkscape", "org.inkscape.Inkscape", "inkscape"),
			p("Kdenlive", "org.kde.kdenlive", "kdenlive"),
			p("Audacity", "org.audacityteam.Audacity", "audacity"), support}},
	}
	for _, x := range list {
		x.ID = protocol.NewID(6)
	}
	return list
}

func (h *Household) profile(id string) *Profile {
	if i := slices.IndexFunc(h.d.Profiles, func(p *Profile) bool { return p.ID == id }); i >= 0 {
		return h.d.Profiles[i]
	}
	return nil
}

// changeProfiles is change for profiles; the first time it adds the templates.
func (h *Household) changeProfiles(fn func() error) error {
	return h.change(func() error {
		if !h.d.ProfilesReady {
			h.d.Profiles, h.d.ProfilesReady = append(templates(), h.d.Profiles...), true
		}
		return fn()
	})
}

// Profiles returns all profiles by name (copies).
func (h *Household) Profiles() ([]Profile, error) {
	h.mu.Lock()
	h.refresh()
	ready := h.d.ProfilesReady
	h.mu.Unlock()
	if !ready {
		if err := h.changeProfiles(func() error { return nil }); err != nil {
			return nil, err
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Profile, len(h.d.Profiles))
	for i, p := range h.d.Profiles {
		out[i] = *p
		out[i].Programs = slices.Clone(p.Programs)
	}
	slices.SortStableFunc(out, func(a, b Profile) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// checkProfileName: names have to be unique, the command line finds profiles by them.
func (h *Household) checkProfileName(name, id string) error {
	if name == "" {
		return errors.New(i18n.T("name missing"))
	}
	if slices.ContainsFunc(h.d.Profiles, func(p *Profile) bool { return p.ID != id && strings.EqualFold(p.Name, name) }) {
		return fmt.Errorf(i18n.T("there already is a profile called \"%s\""), name)
	}
	return nil
}

func (h *Household) AddProfile(name string) (string, error) {
	p := &Profile{ID: protocol.NewID(6), Name: cleanName(name)}
	return p.ID, h.changeProfiles(func() error {
		if err := h.checkProfileName(p.Name, ""); err != nil {
			return err
		}
		h.d.Profiles = append(h.d.Profiles, p)
		return nil
	})
}

func (h *Household) changeProfile(id string, fn func(p *Profile) error) error {
	return h.changeProfiles(func() error {
		p := h.profile(id)
		if p == nil {
			return ErrNotFound
		}
		return fn(p)
	})
}

func (h *Household) RenameProfile(id, name string) error {
	return h.changeProfile(id, func(p *Profile) error {
		name := cleanName(name)
		if err := h.checkProfileName(name, id); err != nil {
			return err
		}
		p.Name = name
		return nil
	})
}

// RemoveProfile deletes a profile; the programs stay on the PCs.
func (h *Household) RemoveProfile(id string) error {
	return h.changeProfile(id, func(*Profile) error {
		h.d.Profiles = slices.DeleteFunc(h.d.Profiles, func(p *Profile) bool { return p.ID == id })
		for _, c := range h.d.Children {
			if c.Profile == id {
				c.Profile = ""
			}
		}
		return nil
	})
}

func kindOf(key string) string {
	switch {
	case strings.HasPrefix(key, "snap:"):
		return "snap"
	case flatpakID.MatchString(key):
		return "flatpak"
	}
	return "package"
}

// shortName: "org.gimp.GIMP", "snap:gimp" and "gimp" are the same program.
func shortName(key string) string {
	key = strings.TrimPrefix(key, "snap:")
	if flatpakID.MatchString(key) {
		if last := key[strings.LastIndex(key, ".")+1:]; !strings.EqualFold(last, "desktop") {
			key = last
		}
	}
	return strings.ToLower(key)
}

// AddToProfile adds a program unless it is in there already. If the profile has it in
// another form (Flatpak, snap, package), this becomes one more way to get it; same is the
// name of that program then.
func (h *Household) AddToProfile(id, name, key string) (same string, err error) {
	snap, isSnap := strings.CutPrefix(key, "snap:")
	if isSnap && !remote.SnapName.MatchString(snap) || !isSnap && !flatpakID.MatchString(key) && !remote.PackageName.MatchString(key) {
		return "", errors.New(i18n.T("invalid program name"))
	}
	if key == catalog.DockerID { // its packages have other names everywhere
		return "", errors.New(i18n.T("A profile cannot contain Docker. Please install it on the page of that PC."))
	}
	if name = cleanName(name); name == "" {
		name = key
	}
	err = h.changeProfile(id, func(p *Profile) error {
		if slices.ContainsFunc(p.Programs, func(x ProfileProgram) bool { return slices.Contains(x.Keys, key) }) {
			return nil
		}
		for i, x := range p.Programs {
			if slices.ContainsFunc(x.Keys, func(k string) bool { return kindOf(k) == kindOf(key) }) {
				continue
			}
			if slices.ContainsFunc(x.Keys, func(k string) bool { return shortName(k) == shortName(key) }) {
				p.Programs[i].Keys, same = append(x.Keys, key), x.Name
				return nil
			}
		}
		p.Programs = append(p.Programs, ProfileProgram{name, []string{key}})
		return nil
	})
	return same, err
}

func (h *Household) RemoveFromProfile(id, key string) error {
	return h.changeProfile(id, func(p *Profile) error {
		n := len(p.Programs)
		p.Programs = slices.DeleteFunc(p.Programs, func(x ProfileProgram) bool { return slices.Contains(x.Keys, key) })
		if len(p.Programs) == n {
			return ErrNotFound
		}
		return nil
	})
}

// SetGroupProfile chooses the profile of a group ("" = none).
func (h *Household) SetGroupProfile(groupID, profileID string) error {
	return h.changeProfiles(func() error {
		c := h.child(groupID)
		if c == nil || profileID != "" && h.profile(profileID) == nil {
			return ErrNotFound
		}
		c.Profile = profileID
		return nil
	})
}

// GroupProfile returns the profile of a group.
func (h *Household) GroupProfile(groupID string) (Profile, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	c := h.child(groupID)
	if c == nil {
		return Profile{}, false
	}
	p := h.profile(c.Profile)
	if p == nil {
		return Profile{}, false
	}
	return Profile{p.ID, p.Name, slices.Clone(p.Programs)}, true
}

// state of a PC compared to a profile
type profileState struct {
	missing []ProfileProgram // not there in any form
	unknown []ProfileProgram // perhaps there as a snap, but snapd does not answer
	in      remote.Installed
}

func (h *Household) compare(ctx context.Context, id string, p Profile) (s profileState, err error) {
	if s.in, err = h.installed(ctx, id); err != nil {
		return s, err
	}
	have := map[string]bool{}
	for _, a := range s.in.Flatpaks {
		have[a.ID] = true
	}
	for _, a := range s.in.Snaps {
		have["snap:"+a.Name] = true
	}
	for k := range s.in.Packages {
		have[k] = !s.in.SnapDebs[k]
	}
	there := func(k string) bool { return have[k] || kindOf(k) == "package" && have["snap:"+k] }
	for _, x := range p.Programs {
		switch {
		case slices.ContainsFunc(x.Keys, func(k string) bool { return there(k) || slices.ContainsFunc(alsoAs[k], there) }):
		case s.in.NoSnaps && slices.ContainsFunc(x.Keys, func(k string) bool { return kindOf(k) == "snap" }):
			s.unknown = append(s.unknown, x)
		default:
			s.missing = append(s.missing, x)
		}
	}
	return s, nil
}

func (s profileState) unknownErr() error {
	if len(s.unknown) == 0 {
		return nil
	}
	return errors.New(i18n.T("The Snap service of this PC does not answer, so it is unclear whether these are there: ") + programNames(s.unknown))
}

func programNames(list []ProfileProgram) string {
	names := make([]string, len(list))
	for i, x := range list {
		names[i] = x.Name
	}
	return strings.Join(names, ", ")
}

// CheckProfile says what is missing; made for ForEach.
func (h *Household) CheckProfile(ctx context.Context, id string, p Profile) (string, error) {
	s, err := h.compare(ctx, id, p)
	if err != nil {
		return "", err
	}
	note := i18n.T("complete")
	if len(s.missing) > 0 {
		note = i18n.T("missing: ") + programNames(s.missing)
	}
	if err := s.unknownErr(); err != nil {
		if len(s.missing) > 0 {
			err = errors.Join(errors.New(note), err)
		}
		return "", err
	}
	return note, nil
}

// ApplyProfile installs what is missing. One program that fails does not stop the others.
func (h *Household) ApplyProfile(ctx context.Context, id string, p Profile) (string, error) {
	s, err := h.compare(ctx, id, p)
	if err != nil {
		return "", err
	}
	if len(s.missing) == 0 {
		return i18n.T("complete"), s.unknownErr()
	}
	errs := []error{s.unknownErr()}
	var done []ProfileProgram
	apps, _, catalogErr := h.programsWith(ctx, id, s.in, nil)
	// the limit of ForEach is meant for one program, here each one gets that time
	all := context.WithoutCancel(ctx)
	for i, x := range s.missing {
		ctx, cancel := context.WithTimeout(all, LongAction)
		a, err := h.findAny(ctx, id, apps, s.in.Flathub, x.Keys, "flathub")
		if err != nil {
			err = errors.Join(err, catalogErr)
		} else {
			err = h.installPlain(ctx, id, a)
		}
		late := ctx.Err() != nil
		cancel()
		if need := (*PasswordError)(nil); errors.As(err, &need) {
			return "", err
		}
		if err == nil {
			done = append(done, x)
			continue
		}
		errs = append(errs, fmt.Errorf("%s: %w", x.Name, err))
		if late { // it is still being installed there, the next ones would only wait for it
			if rest := s.missing[i+1:]; len(rest) > 0 {
				errs = append(errs, errors.New(i18n.T("not tried any more: ")+programNames(rest)))
			}
			break
		}
	}
	err = errors.Join(errs...)
	if len(done) == 0 {
		return "", err
	}
	note := i18n.T("installed: ") + programNames(done)
	if err != nil {
		return "", errors.Join(err, errors.New(note))
	}
	return note, nil
}
