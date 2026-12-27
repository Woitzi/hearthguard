// hearthguard-agent läuft als root-Dienst auf dem Kinder-PC.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // Zeitzone des Haushalts auch ohne Systemdaten

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/fsutil"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

const usage = `Hearthguard-Agent ` + agent.Version + `

  sudo hearthguard-agent setup -user KINDERKONTO -key "ssh-ed25519 AAAA…"
        Kinder-PC einrichten: Dienst, SSH-Zugang nur für Hearthguard-Befehle
  sudo hearthguard-agent entfernen     Hearthguard von diesem PC entfernen
  hearthguard-agent run [-dry-run]     Dienst (startet systemd)
  hearthguard-agent ssh                Befehl der Eltern-App weiterreichen
                                       (wird per SSH aufgerufen, nicht von Hand)
  sudo hearthguard-agent pruefe-start -user KONTO [-sperren] [-sekunden 120]
        Programmstart-Sperre ausprobieren: zeigt, was für KONTO gesperrt
        würde (mit -sperren wirklich sperren), endet nach der Zeit von selbst
`

func main() {
	log.SetFlags(log.LstdFlags)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "setup":
		setup(os.Args[2:])
	case "entfernen":
		fs := flag.NewFlagSet("entfernen", flag.ExitOnError)
		fs.Usage = func() {
			fmt.Fprintln(os.Stderr, "sudo hearthguard-agent entfernen – entfernt Hearthguard sofort von diesem PC (keine weiteren Angaben)")
		}
		fs.Parse(os.Args[2:])
		if fs.NArg() > 0 {
			fs.Usage()
			os.Exit(2)
		}
		if os.Geteuid() != 0 {
			log.Fatal("Bitte mit sudo ausführen.")
		}
		if err := agent.Uninstall("", agent.RunCommand, os.Stdout); err != nil {
			log.Fatalf("Nicht alles entfernt:\n%v", err)
		}
		fmt.Println("Hearthguard ist entfernt.")
	case "run":
		runAgent(os.Args[2:])
	case "pruefe-start":
		checkExec(os.Args[2:])
	case "ssh":
		fs := flag.NewFlagSet("ssh", flag.ExitOnError)
		socket := fs.String("socket", agent.SocketPath(), "Steuer-Socket des Agenten")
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
	username := fs.String("user", "", "Linux-Benutzername des Kindes")
	key := fs.String("key", "", "öffentlicher SSH-Schlüssel des Eltern-PCs (Inhalt von ~/.ssh/id_ed25519.pub)")
	lock := fs.Bool("sperren", false, "abriegeln: Installieren, Systemeinstellungen, Admin-Programme sperren")
	unlock := fs.Bool("entsperren", false, "Abriegeln wieder aufheben (ohne beide Schalter bleibt es, wie es ist)")
	rmAdmin := fs.Bool("admin-entfernen", false, "Admin-Rechte des Kinderkontos entfernen (nur wenn es ein anderes Admin-Konto gibt)")
	grub := fs.String("grub-passwort-datei", "", "GRUB-Passwort setzen: Datei mit dem Hash (grub.pbkdf2.sha512…, z. B. von grub2-mkpasswd-pbkdf2)")
	fs.Parse(args)
	if *username == "" || *key == "" {
		fs.Usage()
		os.Exit(2)
	}
	if os.Geteuid() != 0 {
		log.Fatal("Bitte mit sudo ausführen.")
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
		log.Fatalf("Einrichtung fehlgeschlagen: %v", err)
	}
}

func runAgent(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfgPath := fs.String("config", agent.ConfigPath, "Konfigurationsdatei")
	statePath := fs.String("state", "/var/lib/hearthguard/state.json", "Zustandsdatei")
	socket := fs.String("socket", agent.SocketPath(), "Steuer-Socket")
	dryRun := fs.Bool("dry-run", false, "Probelauf: nur protokollieren, nichts abmelden/sperren/ausschalten")
	interval := fs.Duration("interval", 15*time.Second, "Prüfabstand")
	peerPort := fs.Int("peer-port", protocol.PeerPort, "UDP-Port für den Abgleich mit den anderen PCs des Kindes (0 = aus)")
	fs.Parse(args)

	var cfg agent.Config
	if err := fsutil.ReadJSON(*cfgPath, &cfg); err != nil {
		log.Fatalf("Konfiguration %s: %v (zuerst „hearthguard-agent setup“ ausführen)", *cfgPath, err)
	}
	if !*dryRun && os.Geteuid() != 0 {
		log.Fatal("Der Agent muss als root laufen (oder mit -dry-run testen).")
	}
	a := &agent.Agent{Cfg: cfg, StatePath: *statePath, Sys: agent.LinuxSystem{DryRun: *dryRun}, Interval: *interval}
	if err := a.Init(); err != nil {
		log.Fatal(err)
	}
	ln, err := agent.Listen(*socket)
	if err != nil {
		log.Fatalf("Steuer-Socket %s: %v", *socket, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go a.Serve(ctx, ln)
	if *peerPort != 0 {
		// ohne Abgleich läuft der Schutz weiter (Eltern-App verteilt die Stände)
		go a.RunPeers(ctx, *peerPort, 2*a.Interval) // Interval erst nach Init gültig
	}
	if !*dryRun {
		go func() { // Programmstart-Sperre; wirkt nur, solange abgeriegelt
			for {
				a.SetExecError(agent.RunExecGuard(a.ExecPolicy(), a.SetExecError))
				time.Sleep(time.Minute)
			}
		}()
	}
	log.Printf("Hearthguard-Agent %s läuft für %s, Socket %s%s", agent.Version, cfg.User, *socket, map[bool]string{true: " – PROBELAUF"}[*dryRun])
	a.Run(ctx)
}

// checkExec: Programmstart-Sperre befristet für ein Konto ausprobieren – ohne
// Einrichtung, ohne Dienst. Endet sie, gibt der Kernel wieder alles frei.
func checkExec(args []string) {
	fs := flag.NewFlagSet("pruefe-start", flag.ExitOnError)
	username := fs.String("user", "", "Konto, dessen Programmstarts geprüft werden")
	enforce := fs.Bool("sperren", false, "wirklich sperren (sonst nur anzeigen)")
	secs := fs.Int("sekunden", 120, "so lange läuft die Prüfung")
	fs.Parse(args)
	if *username == "" {
		fs.Usage()
		os.Exit(2)
	}
	if os.Geteuid() != 0 {
		log.Fatal("Bitte mit sudo ausführen.")
	}
	u, err := user.Lookup(*username)
	if err != nil {
		log.Fatal(err)
	}
	uid, _ := strconv.ParseUint(u.Uid, 10, 32)
	p := agent.NewExecPolicy("/proc")
	p.SetChild(uint32(uid), u.Username, u.HomeDir)
	p.Set(true, nil)
	p.SetAudit(!*enforce)
	p.Report = func(b protocol.Blocked) {
		if *enforce {
			log.Printf("GESPERRT: %s (%s)", b.Path, b.Reason)
		}
	}
	go func() { log.Fatal(agent.RunExecGuard(p, nil)) }()
	mode := "nur anzeigen"
	if *enforce {
		mode = "SPERRT"
	}
	log.Printf("Programmstart-Prüfung für %s (%s) – %d Sekunden. Jetzt als %s Programme starten.", u.Username, mode, *secs, u.Username)
	time.Sleep(time.Duration(*secs) * time.Second)
	log.Print("Prüfung beendet – alles wieder frei.")
}
