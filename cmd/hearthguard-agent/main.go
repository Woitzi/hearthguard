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
	"syscall"
	"time"
	_ "time/tzdata" // Zeitzone des Haushalts auch ohne Systemdaten

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/fsutil"
)

const usage = `Hearthguard-Agent

  hearthguard-agent pair -server URL -code CODE -user KINDERKONTO   Gerät koppeln (als root)
  hearthguard-agent run [-dry-run]                                  Dienst starten

Optionen siehe: hearthguard-agent pair -h / run -h
`

func main() {
	log.SetFlags(log.LstdFlags)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "pair":
		pair(os.Args[2:])
	case "run":
		runAgent(os.Args[2:])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func pair(args []string) {
	fs := flag.NewFlagSet("pair", flag.ExitOnError)
	server := fs.String("server", "", "Adresse des Eltern-Servers, z. B. http://192.168.1.50:8950")
	code := fs.String("code", "", "Kopplungscode aus der Eltern-Oberfläche")
	username := fs.String("user", "", "Linux-Benutzername des Kindes")
	cfgPath := fs.String("config", "/etc/hearthguard/agent.json", "Konfigurationsdatei")
	fs.Parse(args)
	if *server == "" || *code == "" || *username == "" {
		fs.Usage()
		os.Exit(2)
	}
	u, err := user.Lookup(*username)
	if err != nil {
		log.Fatalf("Benutzer %q gibt es nicht: %v", *username, err)
	}
	if agent.IsAdmin(u) {
		fmt.Fprintf(os.Stderr, "WARNUNG: %s ist Administrator (wheel/sudo). Das Kind könnte Hearthguard\n"+
			"damit abschalten. Für echten Schutz ein Konto ohne Admin-Rechte verwenden.\n", *username)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cfg, err := agent.Pair(ctx, *server, *code, *username)
	if err != nil {
		log.Fatalf("Koppeln fehlgeschlagen: %v", err)
	}
	if err := fsutil.WriteJSON(*cfgPath, cfg); err != nil {
		log.Fatalf("Konfiguration speichern: %v", err)
	}
	fmt.Printf("Gekoppelt. Konfiguration: %s\nJetzt den Dienst starten: systemctl enable --now hearthguard-agent\n", *cfgPath)
}

func runAgent(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfgPath := fs.String("config", "/etc/hearthguard/agent.json", "Konfigurationsdatei")
	statePath := fs.String("state", "/var/lib/hearthguard/state.json", "Zustandsdatei")
	dryRun := fs.Bool("dry-run", false, "Probelauf: nur protokollieren, nichts abmelden/sperren/ausschalten")
	interval := fs.Duration("interval", 15*time.Second, "Prüfabstand")
	fs.Parse(args)

	var cfg agent.Config
	if err := fsutil.ReadJSON(*cfgPath, &cfg); err != nil {
		log.Fatalf("Konfiguration %s: %v (zuerst „hearthguard-agent pair“ ausführen)", *cfgPath, err)
	}
	if !*dryRun && os.Geteuid() != 0 {
		log.Fatal("Der Agent muss als root laufen (oder mit -dry-run testen).")
	}
	a := &agent.Agent{Cfg: cfg, StatePath: *statePath, Sys: agent.LinuxSystem{DryRun: *dryRun}, Interval: *interval}
	if err := a.Init(); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("Hearthguard-Agent läuft für %s (Server %s)%s", cfg.User, cfg.Server, map[bool]string{true: " – PROBELAUF"}[*dryRun])
	a.Run(ctx)
}
