// hearthguard-agent runs as a root service on the child PC.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // household time zone even without system data

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

var usage = i18n.T(`Hearthguard agent `) + agent.Version + i18n.T(`

  sudo hearthguard-agent setup -user CHILDACCOUNT -key "ssh-ed25519 AAAA…"
        set up a child PC: service, SSH access for Hearthguard commands only
  sudo hearthguard-agent uninstall     remove Hearthguard from this PC
  hearthguard-agent run [-dry-run]     service (started by systemd)
  hearthguard-agent ssh                pass on a command from the parent app
                                       (called over SSH, not by hand)
`)

func main() {
	log.SetFlags(log.LstdFlags)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "setup":
		setup(os.Args[2:])
	case "uninstall", "entfernen": // old name: agents 0.6.0 still call it after an update of the file
		fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
		fs.Usage = func() {
			fmt.Fprintln(os.Stderr, i18n.T("sudo hearthguard-agent uninstall – removes Hearthguard from this PC immediately (takes no arguments)"))
		}
		fs.Parse(os.Args[2:])
		if fs.NArg() > 0 {
			fs.Usage()
			os.Exit(2)
		}
		if os.Geteuid() != 0 {
			log.Fatal(i18n.T("Please run with sudo."))
		}
		if err := agent.Uninstall("", agent.RunCommand, os.Stdout); err != nil {
			log.Fatalf(i18n.T("Not everything was removed:\n%v"), err)
		}
		fmt.Println(i18n.T("Hearthguard has been removed."))
	case "run":
		runAgent(os.Args[2:])
	case "ssh":
		fs := flag.NewFlagSet("ssh", flag.ExitOnError)
		socket := fs.String("socket", agent.SocketPath(), i18n.T("control socket of the agent"))
		fs.Parse(os.Args[2:])
		if err := agent.Forward(os.Stdin, os.Stdout, *socket); err != nil {
			fmt.Fprintln(os.Stderr, "hearthguard:", err)
			os.Exit(1)
		}
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func setup(args []string) {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	username := fs.String("user", "", i18n.T("Linux user name of the child"))
	key := fs.String("key", "", i18n.T("public SSH key of the parent PC (contents of ~/.ssh/id_ed25519.pub)"))
	lock := fs.Bool("lock", false, i18n.T("lock down: block installing software, system settings and admin programs"))
	unlock := fs.Bool("unlock", false, i18n.T("lift the lockdown (without either switch it stays as it is)"))
	rmAdmin := fs.Bool("remove-admin", false, i18n.T("remove admin rights from the child account (only if there is another admin account)"))
	grub := fs.String("grub-password-file", "", i18n.T("set the GRUB password: file containing the hash (grub.pbkdf2.sha512…, e.g. from grub2-mkpasswd-pbkdf2)"))
	fs.Parse(args)
	if *username == "" || *key == "" {
		fs.Usage()
		os.Exit(2)
	}
	if os.Geteuid() != 0 {
		log.Fatal(i18n.T("Please run with sudo."))
	}
	o := agent.SetupOptions{User: *username, Key: *key, Run: agent.RunCommand, Out: os.Stdout, RemoveAdmin: *rmAdmin}
	if *lock || *unlock {
		on := *lock && !*unlock
		o.Lockdown = &on
	}
	if *grub != "" {
		f, err := os.Open(*grub)
		if err != nil {
			log.Fatal(err)
		}
		o.GrubHash, err = agent.ReadGrubHash(f)
		f.Close()
		if err != nil {
			log.Fatal(err)
		}
	}
	err := agent.Setup(o)
	if err != nil {
		log.Fatalf(i18n.T("Setup failed: %v"), err)
	}
}

func runAgent(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfgPath := fs.String("config", agent.ConfigPath, i18n.T("configuration file"))
	statePath := fs.String("state", "/var/lib/hearthguard/state.json", i18n.T("state file"))
	socket := fs.String("socket", agent.SocketPath(), i18n.T("control socket"))
	dryRun := fs.Bool("dry-run", false, i18n.T("dry run: only log, never log out, lock or shut down"))
	interval := fs.Duration("interval", 15*time.Second, i18n.T("check interval"))
	peerPort := fs.Int("peer-port", protocol.PeerPort, i18n.T("UDP port for syncing with the child's other PCs (0 = off)"))
	fs.Parse(args)

	var cfg agent.Config
	if err := fsutil.ReadJSON(*cfgPath, &cfg); err != nil {
		log.Fatalf(i18n.T("Configuration %s: %v (run \"hearthguard-agent setup\" first)"), *cfgPath, err)
	}
	if !*dryRun && os.Geteuid() != 0 {
		log.Fatal(i18n.T("The agent must run as root (or use -dry-run for testing)."))
	}
	a := &agent.Agent{Cfg: cfg, StatePath: *statePath, Sys: agent.LinuxSystem{DryRun: *dryRun}, Interval: *interval}
	if err := a.Init(); err != nil {
		log.Fatal(err)
	}
	ln, err := agent.Listen(*socket)
	if err != nil {
		log.Fatalf(i18n.T("Control socket %s: %v"), *socket, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go a.Serve(ctx, ln)
	if *peerPort != 0 {
		// without syncing, protection keeps working (the parent app distributes the
		// totals)
		go a.RunPeers(ctx, *peerPort, 2*a.Interval) // Interval is only valid after Init
	}
	log.Printf("Hearthguard agent %s running for %s, socket %s%s", agent.Version, cfg.User, *socket, map[bool]string{true: " – DRY RUN"}[*dryRun])
	a.Run(ctx)
}
