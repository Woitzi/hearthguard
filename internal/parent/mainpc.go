package parent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// A second main PC gets everything this one knows (package pair transfers it) and access to all
// PCs: this one stores the other one's public key there. Private keys never leave their PC.
// Nothing is kept in step afterwards; the next transfer needs a new code.

// takeoverFormat has to change with everything new that household.json stores and handedOver
// passes on: otherwise an older version would drop it without a word.
const takeoverFormat = 1

// MainPC is another main PC that got the data of this one.
type MainPC struct {
	Name   string    `json:"name"`
	Key    string    `json:"key"`              // public SSH key
	Device string    `json:"device,omitempty"` // its device ID
	Since  time.Time `json:"since"`
	// Leaving: its key is being taken back. When Waiting is empty, it is forgotten.
	Leaving bool `json:"leaving,omitempty"`
	// Waiting: PCs that have not got the key yet, or still have it. Errors: why.
	Waiting []string          `json:"waiting,omitempty"`
	Errors  map[string]string `json:"errors,omitempty"`
}

// MainPCView adds what the user wants to see.
type MainPCView struct {
	MainPC
	PCs  int      // that are managed
	Open []Result // for each PC in Waiting
}

type handover struct {
	Data      data                       `json:"data"`
	LeftOut   []string                   `json:"left_out,omitempty"` // device IDs
	HostKeys  map[string][]string        `json:"host_keys"`          // by device ID
	Histories map[string]json.RawMessage `json:"histories"`
}

// maxHandover leaves room for the encoding on the way, see pair.
const maxHandover = 40 << 20

var (
	errAwaitKey = errors.New(i18n.T("waits for the other main PC, which still has to store the key of this one there"))
	errSelf     = errors.New(i18n.T("This is the same PC, or a copy of it with the same SSH key."))
)

func readCode(code string) (string, error) {
	code, ok := pair.ParseCode(code)
	if !ok {
		return "", errors.New(i18n.T("A code has 8 characters, e.g. ABCD-EFGH. The letters I and O and the digits 0 and 1 do not occur."))
	}
	return code, nil
}

// codeAddress checks the address of the PC that shows a code, or looks for it with find.
func codeAddress(ctx context.Context, address string, find func(context.Context) []string) (string, error) {
	if address = strings.TrimSpace(address); address != "" {
		if strings.HasPrefix(address, "-") || strings.ContainsAny(address, " @\t\n") {
			return "", errors.New(i18n.T("address missing or invalid (host name or IP only)"))
		}
		return address, nil
	}
	switch found := find(ctx); len(found) {
	case 0:
		return "", errors.New(i18n.T("No PC in this network is showing a code. If it is, please enter the address that it shows as well."))
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf(i18n.T("Several PCs are showing a code. Please enter the address as well: %s"), strings.Join(found, ", "))
	}
}

// ownPeer is this PC; its key is created if it is missing.
func ownPeer(ctx context.Context) (pair.Peer, error) {
	key, err := CreateKey(ctx)
	if err != nil {
		return pair.Peer{}, err
	}
	name, _ := os.Hostname()
	p := pair.Peer{Name: cmp.Or(name, "PC"), Key: pair.Bare(key), Format: takeoverFormat}
	if b, _ := os.ReadFile("/etc/machine-id"); len(b) > 0 {
		p.Device = remote.DeviceID(strings.TrimSpace(string(b)))
	}
	return p, nil
}

// ── The current main PC ──

// HandOver gives everything to the main PC that shows this code and returns its name. Its key
// still has to be stored on the PCs, see MainPCWork.
func (h *Household) HandOver(ctx context.Context, code, address string) (string, error) {
	code, err := readCode(code)
	if err != nil {
		return "", err
	}
	own, err := ownPeer(ctx)
	if err != nil {
		return "", err
	}
	if address, err = codeAddress(ctx, address, pair.FindTakeover); err != nil {
		return "", err
	}
	b, err := h.pack(ctx) // before: the other PC only waits for a moment
	if err != nil {
		return "", err
	}
	to, err := pair.HandOver(ctx, address, code, own, func(to pair.Peer) ([]byte, error) {
		if to.Key == own.Key {
			return nil, errSelf // taking its key back would lock out this one
		}
		return b, nil
	})
	if err != nil {
		return "", err
	}
	return to.Name, h.change(func() error {
		m := byID(h.d.MainPCs, to.Key, mainPCKey)
		if m == nil {
			m = &MainPC{Key: to.Key}
			h.d.MainPCs = append(h.d.MainPCs, m)
		}
		m.Name, m.Device, m.Since, m.Leaving, m.Errors = to.Name, to.Device, h.Now(), false, nil
		m.Waiting = h.keyHolders(m)
		return nil
	})
}

func mainPCKey(m *MainPC) string { return m.Key }

// keyHolders are the PCs that get the key of the other main PC. Call with h.mu held.
func (h *Household) keyHolders(m *MainPC) (ids []string) {
	for _, d := range h.d.Devices {
		if d.SSH && !d.Local && !d.AwaitKey && d.ID != m.Device {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

func (h *Household) pack(ctx context.Context) ([]byte, error) {
	h.mu.Lock()
	h.refresh()
	out := handover{HostKeys: map[string][]string{}, Histories: map[string]json.RawMessage{}}
	out.Data, out.LeftOut = h.d.handedOver()
	// as text: the lists in it are shared with h.d
	b, err := json.Marshal(out.Data)
	if err == nil {
		out.Data = data{}
		err = json.Unmarshal(b, &out.Data)
	}
	for _, d := range out.Data.Devices {
		if x, err := json.Marshal(h.historyOf(d.ID)); err == nil {
			out.Histories[d.ID] = x
		}
	}
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	eachDevice(out.Data.Devices, func(d *Device) {
		keys := knownKeys(ctx, d.Host)
		mu.Lock()
		defer mu.Unlock()
		out.HostKeys[d.ID] = keys
	})
	if b, err = json.Marshal(out); err == nil && len(b) > maxHandover { // they are nice to have, no more
		out.Histories = nil
		b, err = json.Marshal(out)
	}
	return b, err
}

func eachDevice(devices []*Device, fn func(*Device)) {
	slots := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, d := range devices {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			fn(d)
		})
	}
	wg.Wait()
}

// sshSettings: what ssh would use for this host.
func sshSettings(ctx context.Context, host string, args ...string) map[string]string {
	out, _ := exec.CommandContext(ctx, "ssh", append(append([]string{"-G"}, args...), "--", host)...).Output()
	m := map[string]string{}
	for l := range strings.Lines(string(out)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), " "); ok && m[k] == "" {
			m[k] = v
		}
	}
	return m
}

// knownKeys: the host keys that ssh knows for this host.
func knownKeys(ctx context.Context, host string) (keys []string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	s := sshSettings(ctx, host)
	name := cmp.Or(s["hostkeyalias"], s["hostname"], host)
	if port := s["port"]; s["hostkeyalias"] == "" && port != "" && port != "22" {
		name = "[" + name + "]:" + port
	}
	out, _ := exec.CommandContext(ctx, "ssh-keygen", "-F", name, "-f", knownHostsFile(ctx, host, home)).Output()
	for l := range strings.Lines(string(out)) {
		if f := strings.Fields(l); len(f) > 2 && f[0] != "#" && !strings.HasPrefix(f[0], "@") && pair.IsHostKey(f[1]+" "+f[2]) {
			keys = append(keys, f[1]+" "+f[2])
		}
	}
	return keys
}

// HandOverNotes: what the user should know before the transfer.
func (h *Household) HandOverNotes(ctx context.Context) (notes []string) {
	h.mu.Lock()
	h.refresh()
	var service, waiting, local []string
	for _, d := range h.d.Devices {
		if !d.SSH {
			service = append(service, d.Name)
		} else if d.Local {
			local = append(local, d.Name)
		} else if d.AwaitKey {
			waiting = append(waiting, d.Name)
		}
	}
	out, _ := h.d.handedOver()
	devices := make([]*Device, len(out.Devices))
	for i, d := range out.Devices {
		c := *d
		devices[i] = &c
	}
	h.mu.Unlock()
	plain := []string{"-F", "/etc/ssh/ssh_config"}
	if _, err := os.Stat(plain[1]); err != nil {
		plain[1] = "none"
	}
	var mu sync.Mutex
	own := map[string]bool{}
	eachDevice(devices, func(d *Device) {
		with, without := sshSettings(ctx, d.Host), sshSettings(ctx, d.Host, plain...)
		for _, k := range []string{"hostname", "port", "proxyjump", "proxycommand"} {
			if with[k] != without[k] {
				mu.Lock()
				own[d.Name] = true
				mu.Unlock()
			}
		}
	})
	if len(own) > 0 {
		notes = append(notes, fmt.Sprintf(i18n.T("These PCs use settings from ~/.ssh/config, e.g. another port. They are not transferred, please copy them yourself: %s"), strings.Join(slices.Sorted(maps.Keys(own)), ", ")))
	}
	if len(service) > 0 {
		notes = append(notes, fmt.Sprintf(i18n.T("These PCs have the Hearthguard service, which obeys only one main PC. They are left out: %s"), strings.Join(service, ", ")))
	}
	if len(waiting) > 0 {
		notes = append(notes, fmt.Sprintf(i18n.T("This PC does not get in there yet itself. They are left out: %s"), strings.Join(waiting, ", ")))
	}
	if len(local) > 0 {
		notes = append(notes, fmt.Sprintf(i18n.T("This PC itself is left out. To manage it from there as well, connect it there with a code: %s"), strings.Join(local, ", ")))
	}
	return notes
}

// MainPCs returns the other main PCs that got the data of this one.
func (h *Household) MainPCs() (list []MainPCView) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	for _, m := range h.d.MainPCs {
		v := MainPCView{MainPC: *m, PCs: len(h.keyHolders(m))}
		for _, id := range m.Waiting {
			if d := h.device(id); d != nil {
				r := Result{DeviceID: id, Name: d.Name}
				if e := m.Errors[id]; e != "" {
					r.Err = errors.New(e)
				}
				v.Open = append(v.Open, r)
			}
		}
		list = append(list, v)
	}
	return list
}

// FindMainPC finds another main PC by its name or key and returns its key.
func (h *Household) FindMainPC(name string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	return find(name, h.d.MainPCs, func(m *MainPC) (string, bool) { return m.Key, m.Key == name || strings.EqualFold(m.Name, name) })
}

// StillManaged says after removing a PC that this does not shut out the other main PCs ("" = there
// are none).
func (h *Household) StillManaged() string {
	var names []string
	for _, m := range h.MainPCs() {
		names = append(names, m.Name)
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf(i18n.T("This only applies to this main PC. %s can go on managing it."), strings.Join(names, ", "))
}

// Origins returns the main PCs whose data this one has taken over.
func (h *Household) Origins() (list []Origin) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	for _, o := range h.d.Origins {
		list = append(list, Origin{Name: o.Name, At: o.At})
	}
	slices.SortFunc(list, func(a, b Origin) int { return b.At.Compare(a.At) })
	return list
}

// RemoveMainPC shuts out another main PC; the PCs still have to be told, see MainPCWork.
func (h *Household) RemoveMainPC(key string) error {
	return h.change(func() error {
		m := byID(h.d.MainPCs, key, mainPCKey)
		if m == nil {
			return ErrNotFound
		}
		m.Leaving, m.Errors, m.Waiting = true, nil, h.keyHolders(m)
		h.tidyMainPCs()
		return nil
	})
}

// tidyMainPCs drops PCs that do not exist any more and main PCs that are shut out everywhere.
// Call within change.
func (h *Household) tidyMainPCs() {
	h.d.MainPCs = slices.DeleteFunc(h.d.MainPCs, func(m *MainPC) bool {
		m.Waiting = slices.DeleteFunc(m.Waiting, func(id string) bool { return h.device(id) == nil })
		return m.Leaving && len(m.Waiting) == 0
	})
}

// MainPCWork: PCs where the key of another main PC still has to be stored or taken back.
func (h *Household) MainPCWork() (ids []string) {
	for _, m := range h.MainPCs() {
		for _, r := range m.Open {
			if !slices.Contains(ids, r.DeviceID) {
				ids = append(ids, r.DeviceID)
			}
		}
	}
	return ids
}

// TellMainPC stores or takes back the keys of other main PCs on this PC; made for ForEach.
func (h *Household) TellMainPC(ctx context.Context, id string) (note string, err error) {
	l, _ := h.keyLocks.LoadOrStore(id, new(sync.Mutex)) // otherwise storing could overtake taking back
	l.(*sync.Mutex).Lock()
	defer l.(*sync.Mutex).Unlock()
	h.mu.Lock()
	h.refresh()
	var work []MainPC
	for _, m := range h.d.MainPCs {
		if slices.Contains(m.Waiting, id) {
			work = append(work, *m)
		}
	}
	h.mu.Unlock()
	var notes []string
	var errs []error
	for _, m := range work {
		root := false
		err := h.on(id, func(pc remote.PC, pw string) error {
			if m.Leaving {
				return pc.DropKey(ctx, pw, m.Key)
			}
			var err error
			if root, err = h.noticeRoot(&pc); err != nil {
				return err
			}
			return pc.AllowKey(ctx, pw, m.Key)
		})
		if err == nil && m.Leaving {
			notes = append(notes, fmt.Sprintf(i18n.T("%s is shut out"), m.Name))
		} else if err == nil && !root {
			notes = append(notes, fmt.Sprintf(i18n.T("%s can manage it, but needs the password there once"), m.Name))
		} else if err == nil {
			notes = append(notes, fmt.Sprintf(i18n.T("%s can manage it"), m.Name))
		}
		errs = append(errs, err, h.change(func() error {
			o := byID(h.d.MainPCs, m.Key, mainPCKey)
			if o == nil || o.Leaving != m.Leaving {
				return nil // decided otherwise in the meantime
			}
			if err != nil {
				if o.Errors == nil {
					o.Errors = map[string]string{}
				}
				o.Errors[id] = err.Error()
				return nil
			}
			delete(o.Errors, id)
			o.Waiting = slices.DeleteFunc(o.Waiting, func(x string) bool { return x == id })
			h.tidyMainPCs()
			return nil
		}))
	}
	errs = slices.DeleteFunc(errs, func(err error) bool { return err == nil })
	if len(errs) == 1 {
		return "", errs[0] // as it is: it may ask for a password
	}
	return strings.Join(notes, ", "), errors.Join(errs...)
}

// catchUp does the work of TellMainPC for a PC that has just answered, but not all the time if
// it fails.
func (h *Household) catchUp(ctx context.Context, id string) {
	h.mu.Lock()
	waits := slices.ContainsFunc(h.d.MainPCs, func(m *MainPC) bool { return slices.Contains(m.Waiting, id) })
	now := h.Now()
	if waits = waits && !now.Before(h.keyPause[id]); waits {
		if h.keyPause == nil {
			h.keyPause = map[string]time.Time{}
		}
		h.keyPause[id] = now.Add(10 * time.Minute)
	}
	h.mu.Unlock()
	if waits {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		h.TellMainPC(ctx, id) // the error is stored
	}
}

// ── The new main PC ──

// Taken is the result of TakeOver.
type Taken struct {
	From  string
	PCs   int
	Notes []string
}

// TakeOver shows a code and takes over everything from the main PC where it is entered.
func (h *Household) TakeOver(ctx context.Context, show func(pair.Shown)) (t Taken, err error) {
	own, err := ownPeer(ctx)
	if err != nil {
		return t, err
	}
	err = pair.Receive(ctx, own, show, func(from pair.Peer, b []byte) (err error) {
		if from.Key == own.Key {
			return errSelf
		}
		t, err = h.unpack(context.WithoutCancel(ctx), b, from, own.Device)
		return err
	})
	return t, err
}

// unpack changes everything or nothing.
func (h *Household) unpack(ctx context.Context, b []byte, from pair.Peer, self string) (Taken, error) {
	var in handover
	if err := json.Unmarshal(b, &in); err != nil {
		return Taken{}, err
	}
	t := Taken{From: from.Name}
	var gone []string
	try := func() error { // on a copy: merge may fail half way
		b, err := json.Marshal(&h.d)
		if err != nil {
			return err
		}
		var d data
		if err := json.Unmarshal(b, &d); err != nil {
			return err
		}
		if t.Notes, gone, err = d.merge(in.Data, in.LeftOut, from, self, h.Now()); err != nil {
			return err
		}
		if len(h.d.Children)+len(h.d.Devices)+len(h.d.Backups) > 0 {
			if err := fsutil.WriteFile(filepath.Join(filepath.Dir(h.Path), "household-before-transfer.json"), b, 0o600); err != nil {
				return err
			}
		}
		// the code vouches for these keys; without them ssh would trust the first contact
		for _, x := range in.Data.Devices {
			keys := in.HostKeys[x.ID]
			if len(keys) == 0 || x.ID == self {
				continue
			}
			if err := pinNamed(ctx, x.Host, x.Host, keys); err != nil {
				return err
			}
		}
		h.d = d
		return nil
	}
	if err := h.change(try); err != nil {
		return Taken{}, err
	}
	for _, x := range in.Data.Devices {
		if h.isSSH(x.ID) {
			t.PCs++
			h.takeHistory(x.ID, in.Histories[x.ID])
		}
	}
	for _, id := range gone {
		h.forget(id)
	}
	return t, nil
}

// takeHistory stores a history if there is none here.
func (h *Household) takeHistory(id string, b []byte) {
	h.histFiles.Lock()
	defer h.histFiles.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	var x history
	if _, err := os.Stat(h.historyFile(id)); err == nil || json.Unmarshal(b, &x) != nil || len(x.Spans) != len(Spans) {
		return
	}
	if fsutil.WriteFile(h.historyFile(id), b, 0o600) == nil {
		delete(h.histories, id) // is read again
	}
}

// awaitKey: an error of a PC that the other main PC has not told about this one yet.
func awaitKey(d Device, err error) error {
	var c remote.ConnectError
	if d.AwaitKey && errors.As(err, &c) && strings.Contains(string(c), "Permission denied") {
		return errAwaitKey
	}
	return err
}

// arrived: this PC gets in now, the other main PC has stored the key.
func (h *Household) arrived(id string) error {
	return h.change(func() error {
		if d := h.device(id); d != nil {
			d.AwaitKey = false
		}
		return nil
	})
}
