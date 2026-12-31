package parent

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/pair"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

var sender = pair.Peer{Name: "old", Key: "ssh-ed25519 AAAA"}

// put merges a copy of in, as if it had been transferred.
func put(t *testing.T, d *data, in data, self string) (notes, gone []string) {
	t.Helper()
	out, leftOut := in.handedOver()
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var c data
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if notes, gone, err = d.merge(c, leftOut, sender, self, time.Now()); err != nil {
		t.Fatal(err)
	}
	return notes, gone
}

func group(id, name, profile string) *Child {
	return &Child{ID: id, Name: name, Profile: profile, Rules: protocol.ChildRules{Office: true}, Key: []byte("secret")}
}

func sshPC(id, group string) *Device {
	return &Device{ID: id, Name: id, Host: id + ".local", Admin: "boss", ChildID: group, SSH: true, Root: true, SnapBefore: true}
}

func TestMergeEmpty(t *testing.T) {
	in := data{Seq: 7, ProfilesReady: true, Children: []*Child{group("g", "Office", "p")},
		Devices:  []*Device{sshPC("a", "g"), sshPC("self", "g"), {ID: "svc", Name: "svc", Host: "svc", ChildID: "g"}},
		Profiles: []*Profile{{ID: "p", Name: "Std", Programs: []ProfileProgram{{Name: "x", Keys: []string{"x"}}}}},
		Backups:  []*BackupTarget{{ID: "t", Name: "Box", Password: "pw", HetznerToken: "tok", Clean: true, PCs: map[string]BackupPC{"a": {Key: "k", On: true}, "gone": {Key: "k2"}}}},
		VPN:      VPN{Server: "a", Key: "vk"}}
	in.Devices[0].VPN = VPNMember{IP: "10.0.0.1", Key: "m"}
	var d data
	notes, _ := put(t, &d, in, "self")
	if len(notes) > 0 || d.Seq != 7 || len(d.Devices) != 1 || len(d.Children) != 1 || d.Children[0].Key != nil || d.Children[0].Profile != "p" || d.VPN.Key != "vk" {
		t.Fatalf("%v %+v", notes, d)
	}
	if a := d.Devices[0]; a.ID != "a" || !a.AwaitKey || !a.Root || !a.SnapBefore || a.VPN.Key != "m" || a.ChildID != "g" {
		t.Errorf("%+v", a)
	}
	if b := d.Backups[0]; b.Clean || b.HetznerToken != "tok" || b.PCs["gone"].Key != "k2" || !b.PCs["a"].On {
		t.Errorf("%+v", b)
	}
	// its server is this PC
	in.VPN.Server = "self"
	d = data{}
	if notes, _ := put(t, &d, in, "self"); len(notes) != 1 || d.VPN.On() || d.Devices[0].VPN.Key != "" {
		t.Errorf("%v %+v", notes, d.VPN)
	}
}

func TestMergeOwn(t *testing.T) {
	d := data{Seq: 9, Children: []*Child{{ID: "o", Name: "office", Key: []byte("own"), Bonus: map[string]int{"d": 1}}, {ID: "x", Name: "Mine"}},
		Devices:  []*Device{sshPC("a", "x"), sshPC("b", "x"), sshPC("mine", "x")},
		Profiles: []*Profile{{ID: "q", Name: "STD"}, {ID: "r", Name: "Same"}},
		VPN:      VPN{Server: "mine", Key: "other"}}
	d.Devices[0].Root, d.Devices[0].Name = false, "different"
	d.Devices[1].Admin = "me"
	d.Devices[2].VPN = VPNMember{Key: "z"}
	in := data{Seq: 3, Children: []*Child{group("g", "Office", "p")}, Devices: []*Device{sshPC("a", "g"), sshPC("b", "g")},
		Profiles: []*Profile{{ID: "p", Name: "Std", Programs: []ProfileProgram{{Name: "x"}}}, {ID: "s", Name: "same"}}, VPNRouter: VPNRouter{Address: "r"}}
	in.Devices[0].RouterVPN = "10.1.1.1"
	notes, _ := put(t, &d, in, "self")
	if len(notes) != 1 || d.VPN.Key != "other" || d.VPNRouter.Address != "" || d.Devices[0].RouterVPN != "" || d.Devices[2].VPN.Key != "z" {
		t.Errorf("VPN: %v %+v", notes, d.VPN)
	}
	if len(d.Children) != 2 || string(d.Children[0].Key) != "own" || d.Children[0].Bonus["d"] != 1 || d.Seq != 9 {
		t.Errorf("%+v", d.Children[0])
	}
	a, b := d.Devices[0], d.Devices[1]
	if len(d.Devices) != 3 || a.Name != "a" || !a.Root || a.AwaitKey || a.ChildID != "o" || !b.AwaitKey || b.Admin != "boss" {
		t.Errorf("%+v %+v", a, b)
	}
	if len(d.Profiles) != 3 || d.Profiles[2].Name != "Std (old)" || d.Children[0].Profile != "p" {
		t.Errorf("%+v", d.Profiles)
	}
	// what was here before the first transfer never disappears
	if _, gone := put(t, &d, data{}, "self"); len(gone) > 0 || len(d.Devices) != 3 || len(d.Children) != 2 || len(d.Profiles) != 2 {
		t.Errorf("%v %+v", gone, d)
	}
}

func TestMergeAgain(t *testing.T) {
	in := data{Children: []*Child{group("g", "Office", "p"), group("h", "Home", "")}, Devices: []*Device{sshPC("a", "g"), sshPC("b", "h")},
		Profiles:  []*Profile{{ID: "p", Name: "Std"}},
		Backups:   []*BackupTarget{{ID: "t", Name: "Box", PCs: map[string]BackupPC{"b": {Key: "k"}}}},
		VPNRouter: VPNRouter{Address: "r", Port: 1}}
	in.Devices[0].RouterVPN = "10.1.1.1"
	d := data{Children: []*Child{group("own", "Office", "")}}
	put(t, &d, in, "self")
	d.Devices[0].AwaitKey, d.Devices[0].Name = false, "changed here"
	d.Children = append(d.Children, group("mine", "Mine", ""))
	d.Devices = append(d.Devices, sshPC("mine", "mine"))
	d.Backups[0].Clean = true

	// a PC that is only left out does not disappear
	in.Devices[1].SSH = false
	if _, gone := put(t, &d, in, "self"); len(gone) > 0 || len(d.Devices) != 3 {
		t.Errorf("%v", gone)
	}
	// the time rules of a PC with the service here stay
	d.Devices[2].SSH, d.Children[2].ID, d.Children[2].Rules = false, "own2", protocol.ChildRules{LimitSeconds: 60}
	d.Devices[2].ChildID, in.Children[1].Name = "own2", "Mine"
	e := data{Children: d.Children[2:], Devices: d.Devices[2:]}
	put(t, &e, in, "self")
	if e.Children[0].Rules.LimitSeconds != 60 {
		t.Errorf("%+v", e.Children[0])
	}
	d.Devices[2].SSH, d.Children[2].ID, d.Devices[2].ChildID = true, "mine", "mine"

	in.Children[0].Name = "Renamed"
	in.Children, in.Devices, in.Profiles, in.Backups, in.VPNRouter = in.Children[:1], in.Devices[:1], nil, nil, VPNRouter{}
	in.Children[0].Profile, in.Devices[0].RouterVPN = "", ""
	_, gone := put(t, &d, in, "self")
	if !slices.Equal(gone, []string{"b"}) || len(d.Devices) != 2 || d.Devices[0].Name != "a" || d.Devices[0].AwaitKey || d.Devices[0].RouterVPN != "" {
		t.Errorf("%v %+v", gone, d.Devices[0])
	}
	if len(d.Children) != 2 || d.Children[0].ID != "own" || d.Children[0].Name != "Renamed" || d.Children[1].ID != "mine" || len(d.Profiles) != 0 {
		t.Errorf("%+v", d.Children)
	}
	if d.VPNRouter.Address != "" || len(d.Backups) != 1 || !d.Backups[0].Clean || d.Backups[0].PCs["b"].Key != "k" {
		t.Errorf("%+v %+v", d.VPNRouter, d.Backups)
	}
}

func TestMergeInvalid(t *testing.T) {
	for _, x := range []*Device{{ID: "a", SSH: true, Host: "-oProxyCommand=x", Admin: "boss", ChildID: "g"}, sshPC("a", "missing"), {ID: "a", Host: "x", Admin: "boss", ChildID: "g"}} {
		var d data
		if _, _, err := d.merge(data{Children: []*Child{group("g", "G", "")}, Devices: []*Device{x}}, nil, sender, "", time.Now()); err == nil {
			t.Errorf("%+v", x)
		}
	}
}

// Whatever both know: no key of a backup is lost, together with its folder and its server.
func TestMergeKeepsKeys(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	random := func() (list []*BackupTarget) {
		for i := range r.IntN(4) {
			x := &BackupTarget{ID: fmt.Sprint("t", i), Name: fmt.Sprint("Box", i), Address: fmt.Sprint("srv", i), PCs: map[string]BackupPC{}}
			for j := range r.IntN(4) {
				if n := r.IntN(4); n > 0 {
					x.PCs[fmt.Sprint("pc", j)] = BackupPC{Key: fmt.Sprint("key", n), Folder: fmt.Sprint("f", r.IntN(2)), On: true}
				} else {
					x.PCs[fmt.Sprint("pc", j)] = BackupPC{}
				}
			}
			list = append(list, x)
		}
		return list
	}
	all := func(list []*BackupTarget) map[string]bool {
		m := map[string]bool{}
		for _, x := range list {
			for id, pc := range x.PCs {
				if pc.Key != "" {
					m[strings.Join([]string{x.Address, id, pc.Folder, pc.Key}, "|")] = true
				}
			}
		}
		return m
	}
	for range 2000 {
		var d data
		want := map[string]bool{}
		for range 3 {
			own, in := random(), random()
			if len(d.Backups) == 0 {
				d.Backups = own
			}
			for _, l := range [][]*BackupTarget{d.Backups, in} {
				for k := range all(l) {
					want[k] = true
				}
			}
			put(t, &d, data{Backups: in}, "")
			names := map[string]bool{}
			for _, x := range d.Backups {
				if names[x.Name] {
					t.Fatalf("two destinations called %q", x.Name)
				}
				names[x.Name] = true
			}
		}
		got := all(d.Backups)
		for k := range want {
			if !got[k] {
				t.Fatalf("lost %s", k)
			}
		}
	}
}

// A PC that was in the VPN of the other main PC disappears like every other one; a PC that the
// own VPN of this one needs stays.
func TestMergeRemovedFromVPN(t *testing.T) {
	in := data{Children: []*Child{group("g", "Office", "")}, Devices: []*Device{sshPC("srv", "g"), sshPC("a", "g")}, VPN: VPN{Server: "srv", Key: "k"}}
	in.Devices[0].VPN, in.Devices[1].VPN = VPNMember{Key: "1"}, VPNMember{Key: "2"}
	var d data
	put(t, &d, in, "self")
	in.Devices = in.Devices[:1]
	if _, gone := put(t, &d, in, "self"); !slices.Equal(gone, []string{"a"}) || !d.VPN.On() {
		t.Errorf("%v %+v", gone, d.VPN)
	}
	d = data{}
	in.VPN, in.Devices[0].VPN = VPN{}, VPNMember{}
	put(t, &d, in, "self")
	d.VPN, d.Devices[0].VPN = VPN{Server: "srv", Key: "own"}, VPNMember{Key: "3"}
	if _, gone := put(t, &d, data{}, "self"); len(gone) > 0 || d.VPN.Key != "own" {
		t.Errorf("%v", gone)
	}
}
