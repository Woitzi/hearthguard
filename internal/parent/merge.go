package parent

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Merging what another main PC hands over (see mainpc.go) with what this one already has.

// Origin: what came from another main PC. The next transfer replaces it, and what has been
// removed there since then disappears here as well.
type Origin struct {
	Name string    `json:"name"`
	At   time.Time `json:"at"`
	// by their ID there: what they are here
	Groups   map[string]string `json:"groups,omitempty"`
	Profiles map[string]string `json:"profiles,omitempty"`
	// Added: IDs of the PCs, groups and profiles that did not exist here before
	Added map[string]bool `json:"added,omitempty"`
	VPN   string          `json:"vpn,omitempty"` // see network
}

// network identifies the VPN in use, "" = none.
func (d *data) network() string {
	switch {
	case d.VPN.On():
		return "own " + d.VPN.Key
	case d.VPNRouter.Address != "":
		return "router " + strings.ToLower(d.VPNRouter.Address) + ":" + strconv.Itoa(d.VPNRouter.Port)
	}
	return ""
}

// handedOver is what another main PC gets to know: only PCs without the service, because that
// one obeys a single main PC, and nothing about the time rules. leftOut are the others.
func (d *data) handedOver() (out data, leftOut []string) {
	out = data{Seq: d.Seq, Profiles: d.Profiles, ProfilesReady: d.ProfilesReady, Backups: d.Backups, VPN: d.VPN, VPNRouter: d.VPNRouter}
	for _, c := range d.Children {
		out.Children = append(out.Children, &Child{ID: c.ID, Name: c.Name, Rules: c.Rules, Profile: c.Profile})
	}
	for _, x := range d.Devices {
		if x.SSH && !x.Local && !x.AwaitKey { // "local" is a different PC there, and this PC cannot store a key where it does not get in itself
			out.Devices = append(out.Devices, x)
		} else {
			leftOut = append(leftOut, x.ID)
		}
	}
	return out, leftOut
}

func byID[T any](list []*T, id string, idOf func(*T) string) *T {
	if i := slices.IndexFunc(list, func(x *T) bool { return idOf(x) == id }); i >= 0 {
		return list[i]
	}
	return nil
}

func groupID(c *Child) string         { return c.ID }
func deviceID(d *Device) string       { return d.ID }
func profileID(p *Profile) string     { return p.ID }
func targetID(t *BackupTarget) string { return t.ID }

// merge takes over in and leftOut, which were made by handedOver on the main PC from. self is the device ID
// of this PC. in counts, except that no key of a backup is ever lost. notes are for the user;
// gone are the PCs that were removed there. After an error, d must not be used any more.
func (d *data) merge(in data, leftOut []string, from pair.Peer, self string, now time.Time) (notes, gone []string, err error) {
	for _, x := range in.Devices {
		if x.ID == "" || !x.SSH || checkTarget(x.Host, x.Admin) != nil || byID(in.Children, x.ChildID, groupID) == nil {
			return nil, nil, errors.New("invalid data")
		}
	}
	key := pair.Bare(from.Key)
	was := Origin{}
	if o := d.Origins[key]; o != nil {
		was = *o
	}
	o := &Origin{Name: from.Name, At: now, Groups: map[string]string{}, Profiles: map[string]string{}, Added: map[string]bool{}, VPN: was.VPN}
	d.Seq = max(d.Seq, in.Seq)

	// ── Programs ──
	for _, p := range in.Profiles {
		own := byID(d.Profiles, was.Profiles[p.ID], profileID)
		if own == nil {
			own = byID(d.Profiles, p.ID, profileID)
		}
		if own == nil {
			if i := slices.IndexFunc(d.Profiles, func(q *Profile) bool {
				return strings.EqualFold(p.Name, q.Name) && reflect.DeepEqual(p.Programs, q.Programs)
			}); i >= 0 {
				own = d.Profiles[i]
			}
		}
		if own == nil {
			own = &Profile{ID: p.ID}
			d.Profiles = append(d.Profiles, own)
			o.Added[own.ID] = true
		}
		own.Name, own.Programs = "", p.Programs
		own.Name = freeName(p.Name, from.Name, d.Profiles, func(q *Profile) string { return q.Name })
		o.Profiles[p.ID] = own.ID
	}
	d.ProfilesReady = d.ProfilesReady || in.ProfilesReady

	// ── Groups ──
	taken := map[string]bool{}
	for _, c := range in.Children {
		own := byID(d.Children, was.Groups[c.ID], groupID)
		if own == nil {
			own = byID(d.Children, c.ID, groupID)
		}
		if own == nil {
			if i := slices.IndexFunc(d.Children, func(q *Child) bool { return !taken[q.ID] && strings.EqualFold(c.Name, q.Name) }); i >= 0 {
				own = d.Children[i]
			}
		}
		if own == nil {
			own = &Child{ID: c.ID, Bonus: map[string]int{}}
			d.Children = append(d.Children, own)
			o.Added[own.ID] = true
		}
		taken[own.ID] = true
		own.Name, own.Profile = c.Name, o.Profiles[c.Profile]
		if !slices.ContainsFunc(d.Devices, func(x *Device) bool { return x.ChildID == own.ID && !x.SSH }) {
			own.Rules = c.Rules // otherwise the time rules of this PC apply there
		}
		o.Groups[c.ID] = own.ID
	}

	// ── VPN ──
	here, there := d.network(), in.network()
	if in.VPN.On() && (in.VPN.Server == self || byID(in.Devices, in.VPN.Server, deviceID) == nil) {
		there = "" // it cannot be managed without its server
		notes = append(notes, i18n.T("The VPN was not taken over: its server is this PC itself, or a PC that was left out."))
	}
	cameFromThere := here != "" && here == was.VPN
	take := here == there || here == "" || cameFromThere
	switch {
	case take && here != there:
		for _, x := range d.Devices {
			x.VPN, x.RouterVPN = VPNMember{}, ""
		}
		d.VPN, d.VPNRouter, o.VPN = VPN{}, VPNRouter{}, there
		if there != "" {
			d.VPN, d.VPNRouter = in.VPN, in.VPNRouter
		}
	case take && there != "":
		k := d.VPNRouter.Key
		d.VPN, d.VPNRouter = in.VPN, in.VPNRouter
		d.VPNRouter.Key = cmp.Or(d.VPNRouter.Key, k)
	case !take && there != "":
		notes = append(notes, i18n.T("This PC already has a different VPN. It stays as it is; the one of the other main PC was not taken over."))
	}

	// ── PCs ──
	for _, x := range in.Devices {
		if x.ID == self {
			continue
		}
		own := byID(d.Devices, x.ID, deviceID)
		if own == nil && slices.ContainsFunc(d.Devices, func(q *Device) bool { return !q.SSH && strings.EqualFold(q.Host, x.Host) }) {
			notes = append(notes, fmt.Sprintf(i18n.T("%s already has the Hearthguard service of this PC and stays as it is."), x.Name))
			continue
		}
		n := *x
		n.Local = false
		n.ChildID = o.Groups[x.ChildID]
		n.AwaitKey = own == nil || own.AwaitKey || own.Admin != x.Admin
		if there == "" || !take {
			n.VPN, n.RouterVPN = VPNMember{}, ""
			if own != nil {
				n.VPN, n.RouterVPN = own.VPN, own.RouterVPN
			}
		}
		if n.Totals == nil {
			n.Totals = map[string]int{}
		}
		if n.Games == nil {
			n.Games = map[string]map[string]int{}
		}
		if own != nil {
			n.Root = own.Root || x.Root
			*own = n
			continue
		}
		d.Devices = append(d.Devices, &n)
		o.Added[n.ID] = true
	}

	// ── What was removed there ──
	still := map[string]bool{}
	for _, x := range in.Devices {
		still[x.ID] = true
	}
	for _, id := range leftOut {
		still[id] = true
	}
	for _, m := range []map[string]string{o.Groups, o.Profiles} {
		for _, id := range m {
			still[id] = true
		}
	}
	for id := range was.Added {
		if still[id] {
			o.Added[id] = true
		}
	}
	old := func(id string) bool { return was.Added[id] && !still[id] }
	ownVPN := d.network() != "" && d.network() != o.VPN
	d.Devices = slices.DeleteFunc(d.Devices, func(x *Device) bool {
		// a VPN of this PC's own would be left without it
		if !old(x.ID) || ownVPN && x.HasVPN() {
			return false
		}
		gone = append(gone, x.ID)
		return true
	})
	d.Children = slices.DeleteFunc(d.Children, func(c *Child) bool {
		return old(c.ID) && !slices.ContainsFunc(d.Devices, func(x *Device) bool { return x.ChildID == c.ID })
	})
	d.Profiles = slices.DeleteFunc(d.Profiles, func(p *Profile) bool { return old(p.ID) })
	for _, c := range d.Children {
		if old(c.Profile) {
			c.Profile = ""
		}
	}

	for _, t := range in.Backups {
		if d.mergeTarget(t, from.Name) {
			notes = append(notes, fmt.Sprintf(i18n.T("Both main PCs know different keys for backups at \"%s\". Both are kept, in two destinations."), t.Name))
		}
	}
	if d.Origins == nil {
		d.Origins = map[string]*Origin{}
	}
	d.Origins[key] = o
	return notes, gone, nil
}

// mergeTarget takes over a destination of backups. Those with another ID are never the same
// one: the PCs know their backup by this ID. If both know a different key or folder for a PC,
// the one so far is kept in a destination of its own (true).
func (d *data) mergeTarget(in *BackupTarget, from string) (kept bool) {
	t := *in
	t.Clean, t.CleanError = false, "" // only one main PC deletes old backups
	t.PCs = maps.Clone(in.PCs)
	if t.PCs == nil {
		t.PCs = map[string]BackupPC{}
	}
	names := func(q *BackupTarget) string { return q.Name }
	own := byID(d.Backups, in.ID, targetID)
	if own == nil {
		t.Name = freeName(in.Name, from, d.Backups, names)
		d.Backups = append(d.Backups, &t)
		return false
	}
	before := map[string]BackupPC{}
	for id, pc := range own.PCs {
		x, both := t.PCs[id]
		switch {
		case !both || x.Key == "":
			t.PCs[id] = pc
		case pc.Key != "" && (pc.Key != x.Key || pc.Folder != x.Folder):
			pc.On = false
			before[id] = pc
		case pc.Looked.After(x.Looked): // this PC deletes the old ones there
			x.Looked, x.Cleaned, x.Arrived = pc.Looked, pc.Cleaned, pc.Arrived
			t.PCs[id] = x
		}
	}
	if len(before) > 0 {
		c := *own
		c.ID, c.PCs, c.Clean, c.CleanError = protocol.NewID(6), before, false, ""
		c.Name = freeName(fmt.Sprintf(i18n.T("%s (before the transfer)"), own.Name), from, d.Backups, names)
		d.Backups = append(d.Backups, &c)
	}
	t.Clean, t.CleanError = own.Clean, own.CleanError
	t.HetznerToken = cmp.Or(t.HetznerToken, own.HetznerToken)
	if t.CleanPassword == "" {
		t.CleanAddress, t.CleanPassword = own.CleanAddress, own.CleanPassword
	}
	own.Name = ""
	t.Name = freeName(in.Name, from, d.Backups, names)
	*own = t
	return len(before) > 0
}

// freeName: names have to be unique, the command line finds things by them.
func freeName[T any](name, from string, list []*T, nameOf func(*T) string) string {
	try := name
	for i := 1; slices.ContainsFunc(list, func(x *T) bool { return strings.EqualFold(nameOf(x), try) }); i++ {
		if try = fmt.Sprintf("%s (%s)", name, from); i > 1 {
			try = fmt.Sprintf("%s (%s %d)", name, from, i)
		}
	}
	return try
}
