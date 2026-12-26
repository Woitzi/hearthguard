// hearthguard-server: Eltern-Oberfläche und Gegenstelle für die Agenten.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // Zeitzonen auch in schlanken Containern

	"github.com/Woitzi/hearthguard/internal/server"
)

// systemZone ermittelt den IANA-Namen der Systemzeitzone (TZ oder Verweis
// /etc/localtime). "" = nicht erkennbar (dann muss -tz angegeben werden).
func systemZone() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && !strings.HasPrefix(tz, "/") {
		return tz
	}
	if target, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(target, "zoneinfo/"); ok {
			return name
		}
	}
	return ""
}

func main() {
	listen := flag.String("listen", ":8950", "Adresse:Port")
	dataDir := flag.String("data", "./data", "Datenordner")
	tz := flag.String("tz", systemZone(), "Zeitzone des Haushalts für Tageswechsel und Sperrzeiten, z. B. Europe/Berlin")
	cert := flag.String("tls-cert", "", "TLS-Zertifikat (optional, sonst HTTP)")
	key := flag.String("tls-key", "", "TLS-Schlüssel")
	secure := flag.Bool("secure-cookies", false, "Cookies nur über HTTPS (hinter HTTPS-Reverse-Proxy setzen)")
	resetPW := flag.Bool("reset-password", false, "Neues Eltern-Passwort setzen (liest es von der Eingabe) und beenden – Server vorher stoppen")
	flag.Parse()

	if *tz == "" {
		log.Fatal("Zeitzone nicht erkennbar – bitte angeben, z. B. -tz Europe/Berlin")
	}
	loc, err := time.LoadLocation(*tz)
	if err != nil {
		log.Fatalf("Zeitzone %q: %v", *tz, err)
	}
	store, err := server.OpenStore(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	srv, err := server.New(store, loc)
	if err != nil {
		log.Fatal(err)
	}
	if *resetPW {
		fmt.Print("Neues Passwort (mind. 8 Zeichen): ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		pw := strings.TrimSpace(line)
		if len(pw) < 8 {
			log.Fatal("zu kurz")
		}
		if err := srv.SetPassword(pw); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Passwort gesetzt.")
		return
	}
	created, err := srv.EnsurePassword()
	if err != nil {
		log.Fatal(err)
	}
	if created {
		log.Printf("Erster Start – das Eltern-Passwort steht in %s (bitte in der Oberfläche ändern, dann wird die Datei gelöscht)", srv.InitialPasswordFile())
	}
	srv.SecureCookies = *secure || *cert != ""
	log.Printf("Hearthguard-Server auf %s, Zeitzone %s", *listen, loc)
	log.Fatal(srv.ListenAndServe(*listen, *cert, *key))
}
