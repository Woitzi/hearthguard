package parent

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"sync"
	"time"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/protocol"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// PCs without the agent: everything runs over SSH with the admin account (package remote).
// What needs root asks for that account's password once; it stays in memory until the
// program ends.

// ErrAgentless: the action only exists on PCs with the Hearthguard service.
var ErrAgentless = errors.New(i18n.T("this PC is managed over SSH only – the Hearthguard service is not installed there"))

// PasswordError: the action needs the password of the admin account on a device. Ask for
// it, call SetPassword and try again.
type PasswordError struct {
	DeviceID, Device, Admin string
	Wrong                   bool // the one given before was refused
	Leaving                 bool // the PC is being removed: the password is only used for that
	Local                   bool // it is the PC on which Hearthguard is running
}

func (e *PasswordError) Error() string {
	if e.Wrong {
		return e.Device + ": " + remote.ErrWrongPassword.Error()
	}
	return e.Device + ": " + remote.ErrPassword.Error()
}

// SetPassword remembers the password until the program ends. It is never saved.
func (h *Household) SetPassword(deviceID, password string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.rootTried, deviceID)
	if h.passwords == nil {
		h.passwords = map[string]string{}
	}
	h.passwords[deviceID] = password
}

func (h *Household) isSSH(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	d := h.device(id)
	return d != nil && d.SSH
}

// on runs fn for a device with the remembered password.
func (h *Household) on(id string, fn func(pc remote.PC, password string) error) error {
	h.mu.Lock()
	h.refresh()
	p := h.device(id)
	if p == nil {
		h.mu.Unlock()
		return ErrNotFound
	}
	d, password, leaving := *p, h.passwords[id], h.leaving[id]
	h.mu.Unlock()
	if d.Admin == "" {
		return ErrNoAdmin
	}
	pc, err := h.route(d)
	if err != nil {
		return fmt.Errorf("%s: %w", d.Name, awaitKey(d, err))
	}
	if !leaving {
		err = h.openRoot(&pc, d, password)
	}
	if err == nil {
		err = fn(pc, password)
	}
	if d.AwaitKey {
		if err = awaitKey(d, err); err == nil {
			err = h.arrived(id)
		}
	}
	if errors.Is(err, remote.ErrPassword) && d.Root {
		h.setRoot(id, false) // the key was removed there; the next password sets it up again
		h.rootDue(id)        // it has just been tried
	} else if errors.Is(err, remote.ErrPassword) && !leaving && d.SSH && !d.Local && h.rootDue(id) {
		if open, _ := h.noticeRoot(&pc); open { // somebody stored the key by hand
			err = fn(pc, password)
		}
	}
	wrong := errors.Is(err, remote.ErrWrongPassword)
	if wrong {
		h.mu.Lock()
		if h.passwords[id] == password {
			delete(h.passwords, id)
		}
		h.mu.Unlock()
	}
	if wrong || errors.Is(err, remote.ErrPassword) {
		return &PasswordError{DeviceID: id, Device: d.Name, Admin: d.Admin, Wrong: wrong, Leaving: leaving, Local: d.Local}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", d.Name, err)
	}
	return nil
}

// AddSSHDevice adds a PC that is managed over SSH only. The key must already be accepted
// there (see EnsureAccess).
func (h *Household) AddSSHDevice(ctx context.Context, host, admin, childID string) (string, error) {
	host, admin = strings.TrimSpace(host), strings.TrimSpace(admin)
	if err := checkTarget(host, admin); err != nil {
		return "", err
	}
	d := Device{Host: host, Admin: admin, ChildID: childID, SSH: true}
	pc := remote.PC{Host: host, Admin: admin}
	if h.pc != nil {
		pc = h.pc(d)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	st, machine, err := pc.Probe(ctx)
	if err != nil {
		return "", err
	}
	if machine == "" {
		return "", errors.New(i18n.T("device did not report an ID"))
	}
	d.ID = remote.DeviceID(machine)
	d.Name, d.LastSeen = cleanName(cmp.Or(st.Hostname, host)), h.Now()
	pc.ID = d.ID
	h.mu.Lock()
	o := h.device(d.ID)
	d.Root = o != nil && o.Root
	h.mu.Unlock()
	d.Root = d.Root || pc.RootWorks(ctx) // stored earlier, or by hand: then nothing will need a password
	d.Totals, d.Games = map[string]int{}, map[string]map[string]int{}
	err = h.change(func() error {
		if h.child(childID) == nil {
			return ErrNotFound
		}
		for _, o := range h.d.Devices {
			if o.Host == host && !o.SSH {
				return fmt.Errorf(i18n.T("%s is already registered with the Hearthguard service"), o.Name)
			}
		}
		if o := h.device(d.ID); o != nil && o.Local {
			return fmt.Errorf(i18n.T("%s is the PC on which Hearthguard is running. It is already managed, without SSH."), o.Name)
		} else if o != nil { // new address, account or group
			o.Host, o.Admin, o.ChildID, o.Root = host, admin, childID, d.Root
			return nil
		}
		h.d.Devices = append(h.d.Devices, &d)
		return nil
	})
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	h.live[d.ID] = live{status: &st, load: st.Load}
	h.mu.Unlock()
	return d.ID, nil
}

// AddThisPC adds the PC on which Hearthguard is running. Its scripts run directly in the
// account of the user, who has to be an administrator for everything that needs root.
func (h *Household) AddThisPC(ctx context.Context, childID string) (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	host, err := os.Hostname()
	if err != nil {
		return "", err
	}
	d := Device{Host: host, Admin: u.Username, ChildID: childID, SSH: true, Local: true, LastSeen: h.Now(),
		Totals: map[string]int{}, Games: map[string]map[string]int{}}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	st, machine, err := h.access(d, false).Probe(ctx)
	if err != nil {
		return "", err
	}
	if machine == "" {
		return "", errors.New(i18n.T("device did not report an ID"))
	}
	d.ID, d.Name = remote.DeviceID(machine), cleanName(cmp.Or(st.Hostname, host))
	if err := h.inVPN(d.ID); err != nil { // so far over ssh
		return "", err
	}
	err = h.change(func() error {
		if h.child(childID) == nil {
			return ErrNotFound
		}
		o := h.device(d.ID)
		switch {
		case o == nil:
			h.d.Devices = append(h.d.Devices, &d)
		case !o.SSH:
			return fmt.Errorf(i18n.T("%s is already registered with the Hearthguard service"), o.Name)
		default:
			o.Host, o.Admin, o.ChildID, o.Local, o.Root, o.AwaitKey = d.Host, d.Admin, childID, true, false, false
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	h.live[d.ID] = live{status: &st, load: st.Load}
	h.mu.Unlock()
	return d.ID, nil
}

func (h *Household) isLocal(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refresh()
	d := h.device(id)
	return d != nil && d.Local
}

// probeChild queries the child's PCs without the agent.
func (h *Household) probeChild(ctx context.Context, childID string) error {
	h.mu.Lock()
	var ids []string
	for _, d := range h.devicesOf(childID) {
		if d.SSH {
			ids = append(ids, d.ID)
		} else if d.Admin != "" && h.live[d.ID].err == "" && !h.chipsTried[d.ID] {
			// the service does not report them; one attempt, nobody has to wait for it
			if h.chipsTried == nil {
				h.chipsTried = map[string]bool{}
			}
			h.chipsTried[d.ID] = true
			go h.on(d.ID, func(pc remote.PC, _ string) error {
				ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
				defer cancel()
				h.chipsOf(ctx, pc, d.ID)
				return nil
			})
		}
	}
	h.mu.Unlock()
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() { errs[i] = h.probe(ctx, id, true) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// chipsOf: what is built in is read once while the program runs.
func (h *Household) chipsOf(ctx context.Context, pc remote.PC, id string) remote.Chips {
	h.mu.Lock()
	c, ok := h.chips[id]
	h.mu.Unlock()
	if ok {
		return c
	}
	c, err := pc.Chips(ctx)
	if err == nil {
		h.mu.Lock()
		if h.chips == nil {
			h.chips = map[string]remote.Chips{}
		}
		h.chips[id] = c
		h.mu.Unlock()
	}
	return c
}

// probe queries a PC; save = also record the contact in the file (not for the load, which
// is queried every few seconds).
func (h *Household) probe(ctx context.Context, id string, save bool) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var st protocol.Status
	err := h.on(id, func(pc remote.PC, _ string) (err error) {
		if st, _, err = pc.Probe(ctx); err == nil {
			h.chipsOf(ctx, pc, id) // Children shows them
		}
		return err
	})
	if err != nil {
		h.mu.Lock()
		l := h.live[id]
		l.load = nil
		if save { // a single slow answer to the load query does not make a PC unreachable
			l.err = err.Error()
		}
		h.live[id] = l
		h.mu.Unlock()
		return err
	}
	if !save {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.device(id) != nil {
			h.live[id] = live{status: &st, load: st.Load}
		}
		return nil
	}
	if st.Info != nil {
		h.refreshRestored(id, time.Duration(st.Info.UptimeSeconds)*time.Second)
	}
	defer h.catchUp(context.WithoutCancel(ctx), id)
	return h.change(func() error {
		d := h.device(id)
		if d == nil {
			return nil // removed in the meantime
		}
		d.LastSeen, d.ShutdownAt, d.Restart = h.Now(), st.ShutdownAt, st.Restart
		h.live[id] = live{status: &st, load: st.Load}
		return nil
	})
}

func (h *Household) power(ctx context.Context, id string, minutes int, restart bool) error {
	err := h.on(id, func(pc remote.PC, pw string) error { return pc.Power(ctx, pw, minutes, restart) })
	if err == nil && minutes > 0 {
		h.probe(ctx, id, true) // shows the appointment
	}
	return err
}

func (h *Household) cancelPower(ctx context.Context, id string) error {
	err := h.on(id, func(pc remote.PC, pw string) error { return pc.CancelPower(ctx, pw) })
	if err == nil {
		h.probe(ctx, id, true)
	}
	return err
}

// ── Programs and updates (every PC whose admin account accepts this PC's key) ──

func remoteApp(a catalog.App) remote.App {
	return remote.App{ID: a.ID, Remote: a.Remote, Package: a.Package, Snap: a.Snap, Classic: a.Classic}
}

func (h *Household) InstallApp(ctx context.Context, id string, a catalog.App) error {
	defer h.CheckSoon(id)
	return h.on(id, func(pc remote.PC, pw string) error {
		if a.Key() == catalog.DockerID {
			return pc.InstallDocker(ctx, pw)
		}
		return pc.InstallApp(ctx, pw, remoteApp(a))
	})
}

// SendFile copies a package file of one's own to the PC; InstallFile or DropFile follows.
func (h *Household) SendFile(ctx context.Context, id, file string) (o remote.OwnFile, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		o, err = pc.SendFile(ctx, file)
		return err
	})
	return o, err
}

func (h *Household) InstallFile(ctx context.Context, id string, o remote.OwnFile) error {
	defer h.CheckSoon(id)
	return h.on(id, func(pc remote.PC, pw string) error { return pc.InstallFile(ctx, pw, o) })
}

func (h *Household) DropFile(ctx context.Context, id string, o remote.OwnFile) {
	_ = h.on(id, func(pc remote.PC, _ string) error { pc.DropFile(ctx, o); return nil })
}

// Notice: what else the password is used for ("" = nothing).
func (e *PasswordError) Notice() string {
	switch {
	case e.Leaving:
		return ""
	case e.Local:
		return LocalNotice
	}
	return PasswordNotice
}

// PasswordNotice: what a password is used for besides the action itself; belongs to every
// question for one.
var PasswordNotice = i18n.T("With it, Hearthguard stores its SSH key for root there and does not ask again. If root cannot log in there, it allows installing updates and programs without a password instead.")

// LocalNotice is the same for the PC on which Hearthguard is running.
var LocalNotice = i18n.T("After installing updates or programs with it, this PC does that without a password. Other programs in your account can then start such installations as well.")

// EndPasswords uses the password given with SetPassword to set the PC up so that it does not
// ask for one again: for nothing, or, if root cannot log in there, for installing.
func (h *Household) EndPasswords(ctx context.Context, id string) error {
	return h.on(id, func(pc remote.PC, pw string) error {
		if pc.Root {
			return nil // on has done it
		}
		return pc.AllowUpdater(ctx, pw)
	})
}

// openRoot stores this PC's key for root, once per password that was entered.
func (h *Household) openRoot(pc *remote.PC, d Device, password string) error {
	if d.Root || !d.SSH || d.Local || password == "" || pc.Shell != nil && pc.RootShell == nil {
		return nil
	}
	h.mu.Lock()
	tried := h.rootTried[d.ID]
	if h.rootTried == nil {
		h.rootTried = map[string]bool{}
	}
	h.rootTried[d.ID] = true
	h.mu.Unlock()
	if tried {
		return nil
	}
	keys := publicKeys()
	if len(keys) == 0 {
		return nil // the action itself reports what is wrong
	}
	if err := h.storeRoot(pc, d.ID, password, keys[0]); errors.Is(err, remote.ErrWrongPassword) || errors.Is(err, remote.ErrKeyLeft) {
		return err
	}
	return nil // without root, sudo and the password remain
}

func (h *Household) RemoveApp(ctx context.Context, id string, a catalog.App) error {
	defer h.CheckSoon(id)
	return h.on(id, func(pc remote.PC, pw string) error {
		return pc.RemoveApp(ctx, pw, remoteApp(a))
	})
}

func (h *Household) Updates(ctx context.Context, id string) (u remote.Updates, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		u, err = pc.Updates(ctx)
		return err
	})
	return u, err
}

// Update installs all updates; live receives the output while it runs (may be nil).
func (h *Household) Update(ctx context.Context, id string, live func(line string)) error {
	defer h.CheckSoon(id)
	h.mu.Lock()
	h.refresh()
	d := h.device(id)
	snap := d != nil && d.SnapBefore
	h.mu.Unlock()
	return h.on(id, func(pc remote.PC, pw string) error {
		pc.Live = live
		if snap {
			if err := pc.CreateSystemSnapshot(ctx, pw, remote.SnapshotAuto, i18n.T("before an update")); err != nil {
				return fmt.Errorf(i18n.T("Nothing was updated, because the snapshot before it failed: %w"), err)
			}
		}
		return pc.Update(ctx, pw)
	})
}

// ── Access ──

func checkTarget(host, admin string) error {
	switch {
	case host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " @\t\n"):
		return errors.New(i18n.T("address missing or invalid (host name or IP only)"))
	case !userName.MatchString(admin):
		return errors.New(i18n.T("admin account missing or invalid"))
	}
	return nil
}

// StoreKeyCommand is what to enter on this PC so that the admin account there accepts its key.
func StoreKeyCommand(ctx context.Context, host, admin string) (string, error) {
	host, admin = strings.TrimSpace(host), strings.TrimSpace(admin)
	if err := checkTarget(host, admin); err != nil {
		return "", err
	}
	if _, err := CreateKey(ctx); err != nil {
		return "", err
	}
	return "ssh-copy-id -i " + remote.Quote(remote.KeyFile()+".pub") + " " + remote.Quote(admin+"@"+host), nil
}

// EnsureAccess makes sure that the admin account accepts the key of Hearthguard. Another key
// of this PC that opens it is enough to store it there; a password is never asked for. At the
// first contact it returns a HostKeyError.
func EnsureAccess(ctx context.Context, host, admin string) error {
	err := ensureAccess(ctx, host, admin, "", "", pinHost)
	if refused := remote.ConnectError(""); errors.As(err, &refused) {
		command, err := StoreKeyCommand(ctx, host, admin)
		if err != nil {
			return err
		}
		return remote.ConnectError(fmt.Sprintf(i18n.T("The account %s on %s does not accept this PC's key. Is that the right account there? If so, store the key with this command in a terminal on this PC:\n\n%s"), admin, host, command))
	}
	return err
}

// ensureAccess does that, if need be with the password (askPass: see AskPassMain). save
// stores the key of an unknown host once it is confirmed, options are more arguments for ssh.
func ensureAccess(ctx context.Context, host, admin, password, askPass string, save func(ctx context.Context, host, name, key string) error, options ...string) error {
	host, admin = strings.TrimSpace(host), strings.TrimSpace(admin)
	if err := checkTarget(host, admin); err != nil {
		return err
	}
	key, err := CreateKey(ctx)
	if err != nil {
		return err
	}
	base := append([]string{"-T", "-o", "ConnectTimeout=10", "-o", "ControlPath=none", "-l", admin}, strictHost...)
	base = append(base, remote.Identity()...)
	base = append(base, options...)
	try := func(command string) ([]byte, error) {
		args := append(append([]string{}, base...), "-o", "BatchMode=yes", "--", host, command)
		return exec.CommandContext(ctx, "ssh", args...).CombinedOutput()
	}
	// Perhaps another key opens the account: from now on, Hearthguard's is enough. If only storing
	// it fails, there is still the other one.
	store := remote.StoreKeyScript(key)
	out, err := try(remoteCommand("(" + store + "\n); true"))
	if err == nil {
		return nil
	}
	if isUnknownHost(string(out)) {
		return unknownHost(ctx, host, admin, save)
	}
	if !strings.Contains(strings.ToLower(string(out)), "permission denied") {
		return errors.New(cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	if password == "" {
		return remote.ConnectError(fmt.Sprintf(i18n.T("The account %s on %s does not accept this PC's key. Is that the right account there? If so, please enter its password once, or store the key with:\n\nssh-copy-id -i %s %s@%s"), admin, host, remote.KeyFile()+".pub", admin, host))
	}
	env, cleanup, err := askPassEnviron(password, askPass)
	if err != nil {
		return err
	}
	defer cleanup()
	args := append(append([]string{}, base...), "-o", "NumberOfPasswordPrompts=1", "-o", "PubkeyAuthentication=no", "--", host, remoteCommand(store))
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		text := strings.TrimSpace(buf.String())
		if strings.Contains(strings.ToLower(text), "permission denied") {
			text += i18n.T("\n\nWrong admin account or password.")
		}
		return errors.New(cmp.Or(text, err.Error()))
	}
	if out, err := try("true"); err != nil {
		return fmt.Errorf(i18n.T("the key was stored, but the login still fails: %s"), strings.TrimSpace(string(out)))
	}
	return nil
}

// LongAction: time limit for installing programs and updates.
const LongAction = 45 * time.Minute

// RestoreTime: a whole home folder may be huge.
const RestoreTime = 24 * time.Hour
