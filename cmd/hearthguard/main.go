// hearthguard: main program for the command line (the Qt app uses the same core). Talks
// to the managed PCs over SSH.
package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/Woitzi/hearthguard/internal/catalog"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/pair"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

var usage = i18n.T(`Hearthguard – main program

  hearthguard status                      sync and show all devices
  hearthguard warnings                    check all PCs: storage, security updates, restarts, services
  hearthguard add-child NAME MINUTES      add a child with a daily limit
  hearthguard add-office NAME             add an office group (no time rules, no usage times)
  hearthguard rules CHILD MINUTES [FROM UNTIL]   limit and time window (HH:MM)
  hearthguard add-device ADDRESS CHILD    add a managed PC that is already set up
  hearthguard time CHILD +30|-15          give/take time for today
  hearthguard lock CHILD                  lock for today (logs out immediately)
  hearthguard unlock CHILD
  hearthguard shutdown DEVICE [MINUTES]   shut down (now or in X min)
  hearthguard restart DEVICE [MINUTES]    restart (now or in X min), e.g. for an installed update
  hearthguard cancel-shutdown DEVICE      cancel a planned shutdown or restart
  hearthguard connect ADDRESS CHILD [ADMINACCOUNT]  manage a PC over SSH only, nothing is installed there
  hearthguard pair GROUP CODE [ADDRESS]   manage the PC that is showing this code
  hearthguard show-code [ADMINACCOUNT]    let this PC be managed: shows a code for "pair"
  hearthguard key                         show the public SSH key of Hearthguard, created the first time
  hearthguard share-key DEVICE|all        store it there for the admin account and for root, then nothing needs a password
  hearthguard root-command                show the command that stores it for root, to enter on the PC itself
  hearthguard takeover-code               make this a main PC: take over everything from the current one, shows a code for "handover"
  hearthguard handover CODE [ADDRESS]     transfer all PCs and settings to the new main PC that is showing this code
  hearthguard main-pcs [continue]         show the other main PCs; continue: try the PCs again that were off
  hearthguard main-pc-remove NAME         shut out another main PC on all PCs
  hearthguard programs DEVICE [SEARCH]    list or search programs (Flatpak, apt, Snap)
  hearthguard install DEVICE PROGRAM-ID | remove-program DEVICE PROGRAM-ID
  hearthguard updates DEVICE | update DEVICE  show or install updates
  hearthguard accounts DEVICE             show the user accounts
  hearthguard account-new DEVICE ACCOUNT [FULL-NAME] [admin]  create an account, the password is shown
  hearthguard account-lock DEVICE ACCOUNT | account-unlock DEVICE ACCOUNT  lock (logs out) or unlock
  hearthguard account-password DEVICE ACCOUNT  set a new password and show it
  hearthguard vpn                         show the VPN for the home office and who is connected
  hearthguard vpn-server DEVICE ADDRESS [PORT]  make a PC its server; ADDRESS: of your network on the internet
  hearthguard vpn-router ADDRESS[:PORT]   use your router as the server (WireGuard, e.g. UniFi or FRITZ!Box)
  hearthguard vpn-on DEVICE [FILE] | vpn-off DEVICE  give a PC access to the VPN or take it away;
      FILE: only with the router, the configuration of its WireGuard client
  hearthguard vpn-end yes                 switch the VPN off on all PCs
  hearthguard services DEVICE [all]       show its services, with "all" also those of the system
  hearthguard service DEVICE restart|stop|start|enable|disable|log NAME
  hearthguard docker DEVICE [updates]     show its Docker containers, or which have a newer version
  hearthguard docker DEVICE restart|stop|start|update|log NAME|PROJECT|all
      update … yes: even if containers without storage lose what they saved
      update … anyway: also if the Compose file no longer matches the container
  hearthguard backups                     show the backup destinations with the keys
  hearthguard backup-target NAME ADDRESS USER   add a destination, asks for the password
      [sftp|nextcloud|s3 FOLDER]          S3: BUCKET/FOLDER; SFTP without a password: with an SSH key
  hearthguard backup-target-remove NAME   forget a destination and its keys
  hearthguard system-snapshots DEVICE     show the snapshots of the system (btrfs only)
  hearthguard system-snapshot DEVICE [NAME] | system-snapshot-delete DEVICE ID  make or delete one
  hearthguard system-back DEVICE ID       go back to a snapshot and restart
  hearthguard clean-login TARGET ADDRESS  rest-server: enter the login that may delete old backups
  hearthguard clean-on TARGET [yes] | clean-off TARGET  delete old backups every week; without "yes" it only shows which
  hearthguard box-token TARGET            enter the API token of Hetzner, for snapshots of a Storage Box
  hearthguard box-snapshots TARGET | box-snapshot TARGET [NAME]  show the snapshots or make one
  hearthguard backup DEVICE               show how the backups are going
  hearthguard backup-on DEVICE TARGET | backup-off DEVICE TARGET  back up the home folders daily
  hearthguard system-backup-on DEVICE TARGET | system-backup-off DEVICE TARGET  save the whole PC there as well
  hearthguard bring-back TARGET PC ADDRESS ACCOUNT [BACKUP DISK]  bring a whole PC back; it has to run a live system
      without BACKUP and DISK: shows what there is; with them, the disk is ERASED
  hearthguard backup-now DEVICE TARGET [NAME]  back up right away, NAME helps to find it again
  hearthguard snapshots DEVICE TARGET     show the backups on the server
  hearthguard restore DEVICE TARGET BACKUP|latest ACCOUNT [FILE]  into a new folder in the home folder
  hearthguard update-group GROUP          install updates on all PCs of a group
  hearthguard install-group GROUP PROGRAM-ID  install a program where it is missing
  hearthguard restart-group GROUP [MINUTES]   restart all PCs of a group (in 5 min)
  hearthguard profiles                    show the program profiles
  hearthguard profile-new NAME | profile-delete PROFILE
  hearthguard profile-add PROFILE PROGRAM-ID | profile-remove PROFILE PROGRAM-ID
  hearthguard group-profile GROUP PROFILE|none  choose the profile of a group
  hearthguard check-group GROUP           show what is missing on each PC
  hearthguard complete-group GROUP        install what is missing on each PC
  hearthguard emergency-off DEVICE|all    lift all restrictions until further notice
  hearthguard emergency-on DEVICE|all     switch the rules on again
  hearthguard remove-device DEVICE [force|keep-access]  remove a device; without the service also this PC's full rights there
  hearthguard uninstall DEVICE            remove Hearthguard from the managed PC completely
  hearthguard uninstall-all yes           … from all managed PCs
  hearthguard remove-child CHILD
  hearthguard console DEVICE [ADMIN]      SSH console to the managed PC's admin account
                                          (give ADMIN once, it is remembered)
  hearthguard setup-command               show the command for a new managed PC
  hearthguard language auto|de|en         language of the app and the command line

CHILD/GROUP/DEVICE: name, ID or (for devices) address.
`)

func main() {
	if parent.AskPassMain() { // ssh asks this program for the password
		return
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("Error:"), err)
		os.Exit(1)
	}
}

// German names of the commands (both work, whatever the language).
var german = map[string]string{
	"warnungen": "warnings", "kind-neu": "add-child", "kind-weg": "remove-child", "regeln": "rules", "zeit": "time",
	"geraet-neu": "add-device", "geraet-weg": "remove-device", "sperren": "lock", "freigeben": "unlock",
	"aus": "shutdown", "neustart": "restart", "aus-abbrechen": "cancel-shutdown", "konsole": "console", "einrichten": "setup-command",
	"gruppe-aktualisieren": "update-group", "gruppe-installieren": "install-group", "gruppe-neustart": "restart-group",
	"profile": "profiles", "profil-neu": "profile-new", "profil-loeschen": "profile-delete", "profil-dazu": "profile-add", "profil-weg": "profile-remove",
	"gruppe-profil": "group-profile", "gruppe-pruefen": "check-group", "gruppe-ergaenzen": "complete-group",
	"konten": "accounts", "konto-neu": "account-new", "konto-sperren": "account-lock", "konto-freigeben": "account-unlock", "konto-passwort": "account-password",
	"dienste": "services", "dienst": "service",
	"vpn-an": "vpn-on", "vpn-aus": "vpn-off", "vpn-beenden": "vpn-end",
	"sicherungen": "backups", "sicherungsziel": "backup-target", "sicherungsziel-weg": "backup-target-remove", "sicherung": "backup", "sicherung-an": "backup-on", "sicherung-aus": "backup-off", "vollsicherung-an": "system-backup-on", "vollsicherung-aus": "system-backup-off", "pc-zurueckspielen": "bring-back",
	"sicherung-jetzt": "backup-now", "sicherungsstaende": "snapshots", "wiederherstellen": "restore",
	"system-snapshots-zeigen": "system-snapshots", "system-snapshot-neu": "system-snapshot", "system-snapshot-weg": "system-snapshot-delete", "system-zurueck": "system-back",
	"aufraeumen-zugang": "clean-login", "aufraeumen-an": "clean-on", "aufraeumen-aus": "clean-off",
	"box-schluessel": "box-token", "box-snapshots-zeigen": "box-snapshots", "box-snapshot-neu": "box-snapshot",
	"schluessel": "key", "schluessel-verteilen": "share-key", "root-befehl": "root-command", "verbinden": "connect", "koppeln": "pair", "code-zeigen": "show-code", "haupt-pc-code": "takeover-code", "haupt-pc-uebertragen": "handover", "haupt-pcs": "main-pcs", "haupt-pc-entfernen": "main-pc-remove", "programme": "programs", "installieren": "install", "programm-weg": "remove-program", "aktualisieren": "update",
	"deinstallieren": "uninstall", "alle-deinstallieren": "uninstall-all", "sprache": "language", "buero-neu": "add-office", "not-aus": "emergency-off", "not-aus-ende": "emergency-on",
}

// screenTimeCommands only exist while the screen time is switched on.
var screenTimeCommands = []string{"add-child", "rules", "time", "lock", "unlock"}

// serviceCommands also exist while a PC has the service: it still needs updates and new
// addresses.
var serviceCommands = []string{"add-device", "setup-command"}

// available: is the command switched on?
func available(cmd string) bool {
	switch {
	case parent.ScreenTimeEnabled:
		return true
	case slices.Contains(serviceCommands, cmd):
		h, err := parent.OpenDefault(os.Getenv("HEARTHGUARD_TZ"), parent.SSH{})
		return err == nil && parent.HasService(h.Children())
	}
	return !slices.Contains(screenTimeCommands, cmd)
}

// helpText leaves out the commands that are switched off.
func helpText() string {
	var b strings.Builder
	for line := range strings.Lines(usage) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "hearthguard" {
			cmd := f[1]
			if en, ok := german[cmd]; ok {
				cmd = en
			}
			if !available(cmd) {
				continue
			}
		}
		b.WriteString(line)
	}
	return b.String()
}

// args reads the arguments of a command; missing ones are reported as an error.
type args []string

func (a args) at(i int) (string, error) {
	if i >= len(a) {
		return "", errors.New(i18n.T("too few arguments – run \"hearthguard\" without arguments for help"))
	}
	return a[i], nil
}

func (a args) minutes(i int) (int, error) {
	s, err := a.at(i)
	if err != nil {
		return 0, err
	}
	m, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf(i18n.T("%q: give the minutes as a number"), s)
	}
	return m, nil
}

func run(cmdline []string) error {
	if len(cmdline) == 0 || slices.Contains([]string{"help", "-h", "--help"}, cmdline[0]) {
		fmt.Print(helpText())
		return nil
	}
	cmd, a := cmdline[0], args(cmdline)
	if en, ok := german[cmd]; ok {
		cmd = en
	}
	if !available(cmd) {
		return parent.ErrScreenTimeOff
	}
	if cmd == "language" {
		l, err := a.at(1)
		if err != nil {
			fmt.Println(i18n.Setting())
			return nil
		}
		if !slices.Contains(i18n.Languages, l) {
			return errors.New(i18n.T("choose auto, de or en"))
		}
		return i18n.SaveSetting(l)
	}
	if cmd == "setup-command" { // does not need the household
		key, err := parent.CreateKey(context.Background())
		if err != nil {
			return err
		}
		fmt.Printf(i18n.T("On the managed PC (copy the hearthguard-agent program there, then run):\n\n")+
			i18n.T("  sudo ./hearthguard-agent setup -lock -remove-admin -user ACCOUNT -key '%s'\n\n")+
			i18n.T("Then here: hearthguard add-device ADDRESS CHILD\n"), key)
		return nil
	}
	if cmd == "key" {
		key, err := parent.CreateKey(context.Background())
		if err != nil {
			return err
		}
		fmt.Println(key)
		return nil
	}
	if cmd == "root-command" {
		command, err := parent.RootCommand(context.Background())
		if err != nil {
			return err
		}
		fmt.Println(command)
		return nil
	}
	if cmd == "show-code" { // on the managed PC
		account, _ := a.at(1)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		return pair.InTerminal(ctx, account)
	}
	h, err := parent.OpenDefault(os.Getenv("HEARTHGUARD_TZ"), parent.SSH{})
	if err != nil {
		return err
	}
	limit := time.Minute
	if slices.Contains([]string{"connect", "install", "remove-program", "updates", "update", "programs", "warnings", "pair", "handover", "backup-on", "system-backup-on", "snapshots",
		"system-snapshots", "system-snapshot", "system-snapshot-delete", "system-back", "box-token", "box-snapshots", "box-snapshot", "clean-login", "vpn-server", "vpn-on", "vpn-off", "vpn-router", "vpn-end", "docker", "service"}, cmd) {
		limit = parent.LongAction
	}
	if cmd == "restore" || cmd == "bring-back" {
		limit = parent.RestoreTime
	}
	if cmd == "clean-on" {
		limit = parent.CleanTime
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer func() { cancel() }()
	child := func(i int) (string, error) {
		s, err := a.at(i)
		if err != nil {
			return "", err
		}
		return h.FindChild(s)
	}
	device := func(i int) (string, error) {
		s, err := a.at(i)
		if err != nil {
			return "", err
		}
		return h.FindDevice(s)
	}
	// withChild/withDevice: command whose first argument is a child or a device.
	withChild := func(fn func(id string) error) error {
		id, err := child(1)
		if err != nil {
			return err
		}
		return fn(id)
	}
	backupTarget := func(i int) (string, error) {
		name, err := a.at(i)
		if err != nil {
			return "", err
		}
		return h.FindBackupTarget(name)
	}
	withPassword := func(fn func() error) error {
		// ask for the password of the admin account if the action needs it
		for {
			err := fn()
			var need *parent.PasswordError
			if !errors.As(err, &need) {
				return err
			}
			pw, readErr := readPassword(need)
			if readErr != nil || pw == "" {
				return err
			}
			h.SetPassword(need.DeviceID, pw)
			cancel() // typing must not use up the time
			ctx, cancel = context.WithTimeout(context.Background(), limit)
		}
	}
	withDevice := func(fn func(id string) error) error {
		id, err := device(1)
		if err != nil {
			return err
		}
		return withPassword(func() error { return fn(id) })
	}

	switch cmd {
	case "status":
		syncErr := h.SyncAll(ctx)
		h.LookupGameNames()
		printStatus(h)
		if syncErr != nil {
			fmt.Println(i18n.T("\nNot reachable (the rules still apply there):\n "), strings.ReplaceAll(syncErr.Error(), "\n", "\n  "))
		}
		return nil
	case "warnings":
		syncErr := h.SyncAll(ctx)
		_, err := h.CheckWarnings(ctx)
		printWarnings(h, syncErr == nil && err == nil)
		return errors.Join(syncErr, err)
	case "add-child":
		name, err := a.at(1)
		if err != nil {
			return err
		}
		m, err := a.minutes(2)
		if err != nil {
			return err
		}
		_, err = h.AddChild(name, m)
		return err
	case "add-office":
		name, err := a.at(1)
		if err != nil {
			return err
		}
		_, err = h.AddOffice(name)
		return err
	case "emergency-off", "emergency-on":
		on := cmd == "emergency-off"
		if who, _ := a.at(1); who == "all" || who == "alle" {
			return h.EmergencyOffAll(ctx, on)
		}
		return withDevice(func(id string) error { return h.EmergencyOff(ctx, id, on) })
	case "rules":
		return withChild(func(id string) error {
			m, err := a.minutes(2)
			if err != nil {
				return err
			}
			from, _ := a.at(3)
			until, _ := a.at(4)
			return h.SetRules(ctx, id, m, from, until)
		})
	case "add-device":
		host, err := a.at(1)
		if err != nil {
			return err
		}
		id, err := child(2)
		if err != nil {
			return err
		}
		return h.AddDevice(ctx, host, id)
	case "connect":
		host, err := a.at(1)
		if err != nil {
			return err
		}
		id, err := child(2)
		if err != nil {
			return err
		}
		admin := os.Getenv("USER")
		if s, err := a.at(3); err == nil {
			admin = s
		}
		if err := confirmHost(ctx, func() error { return parent.EnsureAccess(ctx, host, admin) }); err != nil {
			return err
		}
		if id, err = h.AddSSHDevice(ctx, host, admin, id); err != nil || h.RootAccess(id) == parent.RootOpen {
			return err
		}
		command, err := parent.RootCommand(ctx)
		if err != nil {
			return err
		}
		fmt.Printf(i18n.T("Connected. Root there does not know the key yet: enter this command once on that PC, then nothing there needs a password any more.\n\n%s\n"), command)
		return nil
	case "pair":
		id, err := child(1)
		if err != nil {
			return err
		}
		code, err := a.at(2)
		if err != nil {
			return err
		}
		address, _ := a.at(3)
		if id, err = h.Pair(ctx, code, address, id); err != nil {
			return err
		}
		for _, c := range h.Children() {
			for _, d := range c.Devices {
				if d.ID == id {
					fmt.Printf(i18n.T("Connected: %s (%s)\n"), d.Name, d.Host)
				}
			}
		}
		return nil
	case "takeover-code":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		t, err := h.TakeOver(ctx, func(s pair.Shown) {
			fmt.Printf(i18n.T("Code:    %s\nAddress: %s\n\nOn the current main PC: settings, \"This PC and main PCs\", or \"hearthguard handover CODE\". The code is valid until %s, for one transfer. Ctrl+C ends it.\n"),
				s.Code, strings.Join(s.Addresses, ", "), s.Until.Format("15:04"))
			if s.Hint != "" {
				fmt.Println("\n" + s.Hint)
			}
		})
		if ctx.Err() != nil && err != nil {
			return errors.New(i18n.T("Cancelled. Nothing was changed on this PC."))
		}
		if err != nil {
			return err
		}
		for _, n := range t.Notes {
			fmt.Println(n)
		}
		fmt.Printf(i18n.T("Done: %d PCs taken over from %s.\n\nThat PC now stores the key of this one on all PCs. Until then, they are shown as waiting.")+"\n", t.PCs, t.From)
		return nil
	case "handover":
		code, err := a.at(1)
		if err != nil {
			return err
		}
		address, _ := a.at(2)
		for _, n := range h.HandOverNotes(ctx) {
			fmt.Println(n)
		}
		name, err := h.HandOver(ctx, code, address)
		if err != nil {
			return err
		}
		fmt.Printf(i18n.T("%s has everything now. Its key is being stored on the PCs:")+"\n", name)
		return forPCs(h, h.MainPCWork(), h.TellMainPC)
	case "main-pcs":
		if how, _ := a.at(1); how == "continue" || how == "weiter" {
			return forPCs(h, h.MainPCWork(), h.TellMainPC)
		}
		for _, m := range h.MainPCs() {
			state := fmt.Sprintf(i18n.T("%d of %d PCs ready"), m.PCs-len(m.Open), m.PCs)
			if m.Leaving {
				state = i18n.T("is being shut out")
			}
			fmt.Printf("%s: %s\n", m.Name, state)
			for _, r := range m.Open {
				fmt.Printf("  … %s: %s\n", r.Name, cmp.Or(r.Text(), i18n.T("still open")))
			}
		}
		return nil
	case "main-pc-remove":
		name, err := a.at(1)
		if err != nil {
			return err
		}
		key, err := h.FindMainPC(name)
		if err != nil {
			return err
		}
		if err := h.RemoveMainPC(key); err != nil {
			return err
		}
		fmt.Println(i18n.T("It still knows the logins of the backup destinations and the keys of the backups. If that PC is lost or stolen, please also change the passwords of the backup destinations."))
		return forPCs(h, h.MainPCWork(), h.TellMainPC)
	case "programs":
		return withDevice(func(id string) error {
			apps, note, err := h.Programs(ctx, id, nil)
			term := strings.Join(a[2:], " ")
			if term != "" {
				more, moreErr := h.SearchMore(ctx, id, term) // the catalog only has a part of them
				apps = catalog.Add(apps, more)
				if moreErr != nil {
					fmt.Fprintln(os.Stderr, moreErr)
				}
			}
			if term == "" && note != "" {
				fmt.Fprintln(os.Stderr, note)
			}
			for _, p := range catalog.Search(apps, term) {
				if term != "" || p.Installed {
					fmt.Printf("%s %s  %s – %s\n", map[bool]string{true: "✓", false: " "}[p.Installed], p.Key(), p.Name, p.Summary)
				}
			}
			return err
		})
	case "install", "remove-program":
		agreed := false
		return withDevice(func(id string) error {
			want, err := a.at(2)
			if err != nil {
				return err
			}
			app, err := h.FindProgram(ctx, id, want, "")
			if err != nil {
				return err
			}
			if cmd != "install" && !app.Installed {
				return fmt.Errorf(i18n.T("%q not found"), want)
			}
			if cmd == "install" && app.Classic && !agreed {
				fmt.Fprint(os.Stderr, i18n.T("This snap runs without confinement: it may access everything the account may."), "\n", i18n.T("Install it anyway? (y/n) "))
				var answer string
				fmt.Scanln(&answer)
				if agreed = slices.Contains([]string{"y", "yes", "j", "ja"}, strings.ToLower(answer)); !agreed {
					return errors.New(i18n.T("not installed"))
				}
			}
			if cmd == "install" {
				return h.InstallApp(ctx, id, app)
			}
			return h.RemoveApp(ctx, id, app)
		})
	case "updates":
		return withDevice(func(id string) error {
			u, err := h.Updates(ctx, id)
			if err != nil {
				return err
			}
			if u.Note() != "" {
				fmt.Println(u.Note())
			} else if u.System == "" && len(u.Apps) == 0 {
				fmt.Println(i18n.T("Everything is up to date."))
			}
			if list := strings.TrimSpace(u.System + "\n" + strings.Join(u.Apps, "\n")); list != "" {
				fmt.Println(list)
			}
			return nil
		})
	case "update":
		return withDevice(func(id string) error {
			progress := remote.NewProgress(0)
			err := h.Update(ctx, id, func(l string) {
				if progress.Line(l) {
					fmt.Println(l)
				}
			})
			return err
		})
	case "profiles":
		profiles, err := h.Profiles()
		for _, p := range profiles {
			fmt.Println(p.Name)
			for _, x := range p.Programs {
				fmt.Printf("  %s  (%s)\n", x.Name, strings.Join(x.Keys, ", "))
			}
		}
		return err
	case "profile-new":
		name, err := a.at(1)
		if err != nil {
			return err
		}
		_, err = h.AddProfile(name)
		return err
	case "profile-delete", "profile-add", "profile-remove":
		name, err := a.at(1)
		if err != nil {
			return err
		}
		id, err := h.FindProfile(name)
		if err != nil {
			return err
		}
		if cmd == "profile-delete" {
			return h.RemoveProfile(id)
		}
		key, err := a.at(2)
		if err != nil {
			return err
		}
		if cmd == "profile-add" {
			same, err := h.AddToProfile(id, "", key)
			if same != "" {
				fmt.Printf(i18n.T("added as another way to get %s")+"\n", same)
			}
			return err
		}
		return h.RemoveFromProfile(id, key)
	case "group-profile":
		return withChild(func(id string) error {
			name, err := a.at(2)
			if err != nil {
				return err
			}
			profile := ""
			if name != "none" && name != "keins" {
				if profile, err = h.FindProfile(name); err != nil {
					return err
				}
			}
			return h.SetGroupProfile(id, profile)
		})
	case "check-group", "complete-group":
		return withChild(func(id string) error {
			p, ok := h.GroupProfile(id)
			if !ok {
				return errors.New(i18n.T("this group has no profile yet: hearthguard group-profile GROUP PROFILE"))
			}
			do := h.CheckProfile
			if cmd == "complete-group" {
				do = h.ApplyProfile
			}
			return forGroup(h, id, func(ctx context.Context, id string) (string, error) { return do(ctx, id, p) })
		})
	case "share-key":
		s, err := a.at(1)
		if err != nil {
			return err
		}
		var ids []string
		if s == "all" || s == "alle" {
			for _, c := range h.Children() {
				for _, d := range c.Devices {
					if d.SSH {
						ids = append(ids, d.ID)
					}
				}
			}
		} else if id, err := h.FindDevice(s); err != nil {
			return err
		} else {
			ids = []string{id}
		}
		if len(ids) == 0 {
			return errors.New(i18n.T("no PC is managed over SSH only"))
		}
		return forPCs(h, ids, h.ShareKey)
	case "update-group", "install-group", "restart-group":
		return withChild(func(id string) error {
			action := func(ctx context.Context, id string) (string, error) {
				return i18n.T("updated"), h.Update(ctx, id, nil)
			}
			switch cmd {
			case "install-group":
				key, err := a.at(2)
				if err != nil {
					return err
				}
				action = func(ctx context.Context, id string) (string, error) { return h.EnsureProgram(ctx, id, key, "") }
			case "restart-group":
				m := 5
				if len(a) > 2 {
					var err error
					if m, err = a.minutes(2); err != nil || m < 0 {
						return cmpErr(err, i18n.T("minutes must be 0 or more"))
					}
				}
				action = func(ctx context.Context, id string) (string, error) {
					return fmt.Sprintf(i18n.T("restarts in %d minutes"), m), h.Restart(ctx, id, m)
				}
			}
			return forGroup(h, id, action)
		})
	case "time":
		return withChild(func(id string) error {
			m, err := a.minutes(2)
			if err != nil {
				return err
			}
			return h.AddTime(ctx, id, m)
		})
	case "lock":
		return withChild(func(id string) error { return h.Block(ctx, id) })
	case "unlock":
		return withChild(func(id string) error { return h.Unblock(ctx, id) })
	case "remove-child":
		return withChild(h.RemoveChild)
	case "shutdown", "restart":
		return withDevice(func(id string) error {
			m := 0
			if len(a) > 2 {
				var err error
				if m, err = a.minutes(2); err != nil || m < 0 {
					return cmpErr(err, i18n.T("minutes must be 0 or more"))
				}
			}
			if cmd == "restart" {
				return h.Restart(ctx, id, m)
			}
			return h.Shutdown(ctx, id, m)
		})
	case "cancel-shutdown":
		return withDevice(func(id string) error { return h.CancelShutdown(ctx, id) })
	case "console":
		return withDevice(func(id string) error {
			if admin, err := a.at(2); err == nil {
				if err := h.SetAdmin(id, admin); err != nil {
					return err
				}
			}
			argv, err := h.ConsoleCommand(id)
			if errors.Is(err, parent.ErrNoAdmin) {
				return errors.New(i18n.T("admin account unknown – give it once: hearthguard console DEVICE ADMINACCOUNT"))
			} else if err != nil {
				return err
			}
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		})
	case "accounts":
		return withDevice(func(id string) error {
			accounts, err := h.Accounts(ctx, id)
			for _, acc := range accounts {
				name, sub, state := view.Account(acc)
				for _, text := range []string{sub, state} {
					if text != "" {
						name += " – " + text
					}
				}
				fmt.Println(name)
			}
			return err
		})
	case "services", "service":
		return withDevice(func(id string) error { return services(ctx, h, id, cmd, a) })
	case "docker":
		return withDevice(func(id string) error { return containers(ctx, h, id, a) })
	case "account-new", "account-lock", "account-unlock", "account-password":
		return withDevice(func(id string) error {
			name, err := a.at(2)
			if err != nil {
				return err
			}
			pw := parent.NewPassword()
			switch cmd {
			case "account-new":
				acc := remote.Account{Name: name}
				rest := a[3:]
				if n := len(rest); n > 0 && rest[n-1] == "admin" {
					acc.Admin, rest = true, rest[:n-1]
				}
				acc.FullName = strings.Join(rest, " ")
				err = h.CreateAccount(ctx, id, acc, pw, false)
			case "account-password":
				err = h.SetAccountPassword(ctx, id, name, pw, false)
			default:
				return h.LockAccount(ctx, id, name, cmd == "account-lock")
			}
			if err == nil || errors.Is(err, remote.ErrNotRenewed) {
				fmt.Printf(i18n.T("Account: %s\nPassword: %s\n\nPlease pass it on now, Hearthguard does not keep it.")+"\n", name, pw)
			}
			return err
		})
	case "vpn":
		if v, on := h.VPNRouter(); on {
			fmt.Println(v.Endpoint())
			for _, c := range h.Children() {
				for _, d := range c.Devices {
					if d.RouterVPN != "" {
						fmt.Printf("%s: %s\n", d.Name, d.RouterVPN)
					}
				}
			}
			return nil
		}
		v := h.VPN()
		if !v.On() {
			return parent.ErrNoVPN
		}
		fmt.Println(v.Endpoint())
		return withPassword(func() error {
			list, err := h.VPNStates(ctx)
			for _, s := range list {
				fmt.Printf("%s: %s\n", s.Name, view.VPNState(s, h.Loc))
			}
			return err
		})
	case "vpn-server":
		address, err := a.at(2)
		if err != nil {
			return err
		}
		port := parent.DefaultVPNPort
		if len(a) > 3 {
			if port, err = strconv.Atoi(a[3]); err != nil {
				return fmt.Errorf(i18n.T("%q is not a port number"), a[3])
			}
		} else if v := h.VPN(); v.On() {
			port = v.Port
		}
		err = withDevice(func(id string) error { return h.SetUpVPN(ctx, id, address, port) })
		if err == nil {
			fmt.Printf(i18n.T("The server is ready. In your router, please forward UDP port %d to it.")+"\n", port)
		}
		return err
	case "vpn-on":
		join, pending := h.JoinVPN, parent.VPNPending
		if router, on := h.VPNRouter(); on {
			file, err := a.at(2)
			if err != nil {
				return err
			}
			v, err := remote.ReadRouterVPN(file)
			if err != nil {
				return err
			}
			if router.Address != "" {
				if note := router.OtherPort(v); note != "" {
					fmt.Println(note)
				}
			}
			join = func(ctx context.Context, id string) (bool, error) { return h.JoinRouterVPN(ctx, id, v) }
			pending = parent.RouterVPNPending
		}
		return withDevice(func(id string) error {
			connected, err := join(ctx, id)
			if err == nil && connected {
				fmt.Println(i18n.T("connected"))
			} else if err == nil {
				fmt.Println(pending)
			}
			return err
		})
	case "vpn-router":
		address, err := a.at(1)
		if err != nil {
			return err
		}
		port := parent.DefaultRouterPort
		if host, p, err := net.SplitHostPort(address); err == nil {
			address = host
			if port, err = strconv.Atoi(p); err != nil {
				return fmt.Errorf(i18n.T("%q is not a port number"), p)
			}
		}
		return withPassword(func() error {
			missed, err := h.SetVPNRouter(ctx, address, port)
			if err == nil && len(missed) > 0 {
				fmt.Printf(parent.OldRouterAddress+"\n", strings.Join(missed, ", "))
			}
			return err
		})
	case "vpn-off":
		return withDevice(func(id string) error {
			note, err := h.LeaveVPN(ctx, id)
			if note != "" {
				fmt.Println(note)
			}
			return err
		})
	case "vpn-end":
		if s, _ := a.at(1); s != "yes" && s != "ja" {
			return errors.New(i18n.T("please confirm: hearthguard vpn-end yes"))
		}
		return withPassword(func() error {
			_, router := h.VPNRouter()
			missed, err := h.EndVPN(ctx)
			if err == nil && router {
				fmt.Println(parent.DeleteClients)
			}
			if len(missed) > 0 {
				fmt.Printf(i18n.T("The VPN is off. These PCs could not be reached and still have its settings: %s")+"\n", strings.Join(missed, ", "))
			}
			return err
		})
	case "backups":
		for _, t := range h.BackupTargets() {
			fmt.Printf("%s\n%s\n", t.Name, t.Recovery())
		}
		return nil
	case "backup-target":
		if len(a) < 4 {
			return errors.New(i18n.T("NAME, ADDRESS and USER are needed"))
		}
		pw, err := readHidden(i18n.T("Password of the backup server: "))
		if err != nil {
			return err
		}
		t := parent.BackupTarget{Name: a[1], Address: a[2], User: a[3], Password: pw}
		if len(a) > 4 && a[4] != "rest" {
			t.Kind = a[4]
			if !slices.Contains(remote.Kinds, t.Kind) {
				return fmt.Errorf(i18n.T("unknown kind \"%s\": rest, sftp, nextcloud or s3"), t.Kind)
			}
			t.Path = strings.Join(a[5:], " ")
		}
		id, err := h.SaveBackupTarget(t)
		if err != nil {
			return err
		}
		err = h.CheckBackupGuard(ctx, id)
		for _, t := range h.BackupTargets() {
			if t.ID == id && t.SSHPublic != "" {
				fmt.Println(i18n.T("Please enter this SSH key at the server:") + "\n" + t.SSHPublic)
			}
			if text := view.Unprotected(t); t.ID == id && text != "" {
				fmt.Println(text)
			}
		}
		return err
	case "backup-target-remove":
		target, err := backupTarget(1)
		if err != nil {
			return err
		}
		return h.RemoveBackupTarget(target)
	case "system-snapshots", "system-snapshot", "system-snapshot-delete", "system-back":
		return withDevice(func(id string) error {
			switch cmd {
			case "system-snapshot":
				return h.CreateSystemSnapshot(ctx, id, strings.Join(a[2:], " "))
			case "system-snapshots":
				list, why, err := h.SystemSnapshots(ctx, id)
				if why != "" {
					return errors.New(why)
				}
				for _, s := range list {
					when, sub := view.SystemSnapshot(s, h.Loc)
					fmt.Println(s.ID, when, sub)
				}
				return err
			}
			snapshot, err := a.at(2)
			if err != nil {
				return err
			}
			if cmd == "system-back" {
				return h.RollBack(ctx, id, snapshot)
			}
			return h.DeleteSystemSnapshot(ctx, id, snapshot)
		})
	case "box-token", "box-snapshots", "box-snapshot":
		target, err := backupTarget(1)
		if err != nil {
			return err
		}
		switch cmd {
		case "box-token":
			token, err := readHidden(i18n.T("API token: "))
			if err != nil {
				return err
			}
			return h.SetHetznerToken(ctx, target, token)
		case "box-snapshot":
			return h.CreateBoxSnapshot(ctx, target, strings.Join(a[2:], " "))
		}
		box, err := h.StorageBox(ctx, target)
		if err != nil {
			return err
		}
		fmt.Println(view.BoxPlan(box))
		for _, s := range box.Snapshots {
			fmt.Println(view.BoxSnapshot(s, h.Loc))
		}
		return nil
	case "clean-login", "clean-on", "clean-off":
		target, err := backupTarget(1)
		if err != nil {
			return err
		}
		switch {
		case cmd == "clean-off":
			return h.SetClean(target, false)
		case cmd == "clean-login":
			address, err := a.at(2)
			if err != nil {
				return err
			}
			password, err := readHidden(i18n.T("Password:") + " ")
			if err != nil {
				return err
			}
			return h.SetCleanLogin(ctx, target, address, password)
		case len(a) > 2 && (a[2] == "yes" || a[2] == "ja"):
			if err := h.SetClean(target, true); err != nil {
				return err
			}
			return h.Clean(ctx, target)
		}
		list, err := h.CleanPlan(ctx, target)
		fmt.Println(view.CleanRules())
		for _, l := range view.CleanPlan(list, h.Loc) {
			fmt.Println(l)
		}
		if err == nil {
			fmt.Println(i18n.T("To delete them and do so every week from now on, add \"yes\"."))
		}
		return err
	case "backup":
		return withDevice(func(id string) error {
			list, err := h.Backups(ctx, id)
			for _, b := range list {
				text, _ := view.Backup(b, h.Loc)
				fmt.Printf("%s – %s\n", b.Name, text)
			}
			if err == nil && len(list) == 0 {
				fmt.Println(i18n.T("No backup is set up."))
			}
			return err
		})
	case "system-backup-on", "system-backup-off":
		return withDevice(func(id string) error {
			target, err := backupTarget(2)
			if err != nil {
				return err
			}
			return h.SystemBackup(ctx, id, target, cmd == "system-backup-on")
		})
	case "bring-back":
		return bringBack(ctx, h, a)
	case "backup-on", "backup-off", "backup-now", "snapshots", "restore":
		return withDevice(func(id string) error {
			target, err := backupTarget(2)
			if err != nil {
				return err
			}
			switch cmd {
			case "backup-on":
				return h.StartBackup(ctx, id, target)
			case "backup-off":
				return h.StopBackup(ctx, id, target)
			case "backup-now":
				return h.BackupNow(ctx, id, target, strings.Join(a[3:], " "))
			}
			if cmd == "snapshots" {
				list, err := h.Snapshots(ctx, id, target, id)
				for _, s := range list {
					fmt.Println(s.ID[:8], view.Snapshot(s, h.Loc))
				}
				return err
			}
			which, err := a.at(3)
			if err != nil {
				return err
			}
			account, err := a.at(4)
			if err != nil {
				return err
			}
			if which == "latest" {
				list, err := h.Snapshots(ctx, id, target, id)
				if err != nil {
					return err
				}
				if len(list) == 0 {
					return errors.New(i18n.T("There is no backup yet."))
				}
				which = list[remote.LatestFiles(list)].ID
			}
			folder, err := h.Restore(ctx, id, target, id, which, account, strings.Join(a[5:], " "))
			if err == nil {
				fmt.Println(folder)
			}
			return err
		})
	case "uninstall":
		return withDevice(func(id string) error { return h.UninstallDevice(ctx, id) })
	case "uninstall-all":
		if ok, _ := a.at(1); ok != "yes" && ok != "ja" {
			return errors.New(i18n.T("this removes Hearthguard from ALL managed PCs – confirm with: hearthguard uninstall-all yes"))
		}
		return h.UninstallAll(ctx)
	case "remove-device":
		if s := h.StillManaged(); s != "" {
			fmt.Println(s)
		}
		return withDevice(func(id string) error {
			switch how, _ := a.at(2); how {
			case "force", "erzwingen":
				return h.RemoveDevice(ctx, id, true)
			case "keep-access", "zugang-behalten":
				return h.RemoveDevice(ctx, id, false)
			}
			return h.RemoveAndTakeBack(ctx, id)
		})
	}
	return fmt.Errorf(i18n.T("unknown command %q – run \"hearthguard\" for a list"), cmd)
}

// confirmHost runs an action. At the first contact with a PC it asks whether its SSH key is the
// right one, and starts the action again.
func confirmHost(ctx context.Context, action func() error) error {
	err := action()
	var host *parent.HostKeyError
	if !errors.As(err, &host) {
		return err
	}
	fmt.Fprint(os.Stderr, host.Question(), " ", i18n.T("(y/n) "))
	var answer string
	fmt.Scanln(&answer)
	if !slices.Contains([]string{"y", "yes", "j", "ja"}, strings.ToLower(answer)) {
		return err
	}
	if err := host.Trust(ctx); err != nil {
		return err
	}
	return action()
}

// forGroup runs an action on all PCs of a group, prints the results and asks for missing
// passwords afterwards.
func forGroup(h *parent.Household, groupID string, action func(ctx context.Context, id string) (string, error)) error {
	var ids []string
	for _, c := range h.Children() {
		for _, d := range c.Devices {
			if c.ID == groupID {
				ids = append(ids, d.ID)
			}
		}
	}
	if len(ids) == 0 {
		return errors.New(i18n.T("no PC in this group"))
	}
	return forPCs(h, ids, action)
}

func forPCs(h *parent.Household, ids []string, action func(ctx context.Context, id string) (string, error)) error {
	failed := 0
	print := func(r parent.Result) {
		mark := "✓"
		if r.Err != nil {
			failed++
			mark = "✗"
		}
		fmt.Printf("%s %s: %s\n", mark, r.Name, r.Text())
	}
	for len(ids) > 0 {
		results := h.ForEach(context.Background(), ids, action, func(r parent.Result) {
			if need := (*parent.PasswordError)(nil); !errors.As(r.Err, &need) {
				print(r)
			}
		})
		ids = nil
		for _, r := range results {
			need := (*parent.PasswordError)(nil)
			if !errors.As(r.Err, &need) {
				continue
			}
			if pw, err := readPassword(need); err != nil || pw == "" {
				print(r)
			} else {
				h.SetPassword(need.DeviceID, pw)
				ids = append(ids, r.DeviceID)
			}
		}
	}
	if failed > 0 {
		return fmt.Errorf(i18n.T("%d PCs reported an error."), failed)
	}
	return nil
}

// readPassword asks for the password of an admin account.
func readPassword(e *parent.PasswordError) (string, error) {
	prompt := fmt.Sprintf(i18n.T("Password of %s on %s: "), e.Admin, e.Device)
	if n := e.Notice(); n != "" {
		prompt = n + "\n" + prompt
	}
	if e.Wrong {
		prompt = i18n.T("That password was refused.") + "\n" + prompt
	}
	return readHidden(prompt)
}

// readHidden reads a line from the terminal without showing it.
func readHidden(prompt string) (string, error) {
	stty := func(arg string) error {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		return c.Run()
	}
	if err := stty("-echo"); err != nil {
		return "", err // not a terminal
	}
	defer stty("echo")
	stop, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer func() { signal.Stop(stop); close(done) }()
	go func() { // Ctrl+C must not leave a terminal that shows no input
		select {
		case <-stop:
			stty("echo")
			fmt.Fprintln(os.Stderr)
			os.Exit(130)
		case <-done:
		}
	}()
	fmt.Fprint(os.Stderr, prompt)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Fprintln(os.Stderr)
	return strings.TrimRight(line, "\r\n"), err
}

func cmpErr(err error, msg string) error {
	if err != nil {
		return err
	}
	return errors.New(msg)
}

func printWarnings(h *parent.Household, complete bool) {
	none := complete // otherwise the error follows
	for _, c := range h.Children() {
		for _, d := range c.Devices {
			active, _ := d.DueWarnings(time.Now())
			for _, w := range active {
				text, help := view.Warning(w, h.Loc)
				fmt.Printf("%s: %s\n  %s\n", d.Name, text, help)
				none = false
			}
		}
	}
	if none {
		fmt.Println(i18n.T("No warnings"))
	}
}

func printStatus(h *parent.Household) {
	for _, c := range h.Children() {
		s := view.Child(c)
		fmt.Println(strings.TrimSuffix(c.Name+": "+strings.Trim(s.Headline+" – "+s.Detail, " –"), ": "))
		if s.Games != "" {
			fmt.Println("  " + s.Games)
		}
		for _, d := range c.Devices {
			ds := view.Device(d, h.Loc)
			line := fmt.Sprintf("  %s (%s): %s", d.Name, d.Host, ds.Line)
			if ds.Error != "" {
				line += " – " + ds.Error
			}
			if ds.Shutdown != "" {
				line += " · " + ds.Shutdown
			}
			fmt.Println(line)
			if ds.Info != "" {
				fmt.Println("    " + ds.Info)
			}
			if ds.Warning != "" {
				fmt.Println("    ⚠ " + ds.Warning)
			}
			if d.Status != nil && d.Err == "" {
				if l := view.LoadLine(d.Status.Load); l != "" {
					fmt.Println("    " + l)
				}
			}
		}
	}
}
