package parent

import (
	"bytes"
	"cmp"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Fernes Einrichten eines Kinder-PCs: der Agent wird über das Admin-Konto
// des Kinder-PCs per SSH hinübergeschoben und dort mit sudo eingerichtet –
// dieselben Schritte wie von Hand (scp + „sudo ./hearthguard-agent setup“).

// InstallOptions: Angaben für Install.
type InstallOptions struct {
	Host      string // Adresse des Kinder-PCs
	Admin     string // Konto mit sudo-Rechten auf dem Kinder-PC
	ChildUser string // Konto des Kindes
	Password  string // Passwort des Admin-Kontos (für SSH und sudo; wird nicht gespeichert)
	Agent     string // Pfad zum Programm hearthguard-agent ("" = AgentBinary())
	Key       string // öffentlicher Schlüssel dieses PCs ("" = PublicKey())
	AskPass   string // Programm, das ssh nach dem Passwort fragt (siehe AskPassMain)
	// Abriegeln (Stufe 2)
	Lockdown     bool   // Installieren, Systemeinstellungen, Admin-Programme sperren
	RemoveAdmin  bool   // Kinderkonto die Admin-Rechte nehmen
	GrubPassword string // Startmenü-Passwort ("" = nicht ändern)
}

// GrubHash erzeugt einen Passwort-Hash wie grub2-mkpasswd-pbkdf2
// (PBKDF2-SHA512, 10000 Runden, 64 Byte Salz) – das Passwort selbst verlässt
// den Eltern-PC nie.
func GrubHash(password string) (string, error) {
	salt := make([]byte, 64)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const iter = 10000
	key, err := pbkdf2.Key(sha512.New, password, salt, iter, 64)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("grub.pbkdf2.sha512.%d.%X.%X", iter, salt, key), nil
}

// Kontonamen: Groß-/Kleinschreibung zählt (Fedora erlaubt z. B. „Woitzi“).
var userName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*\$?$`)

// Umgebungsvariablen für die Passwortabfrage von ssh.
const (
	askPassEnv  = "HEARTHGUARD_ASKPASS"
	passwordEnv = "HEARTHGUARD_ASKPASS_FILE" // Pfad einer Datei (0600) mit dem Passwort
)

// AskPassMain: Wird das Programm von ssh als Passwortabfrage gestartet
// (SSH_ASKPASS), gibt es das Passwort aus und meldet true – dann sofort
// beenden. Nur Passwortfragen werden beantwortet, nichts anderes.
func AskPassMain() bool {
	if os.Getenv(askPassEnv) != "1" {
		return false
	}
	prompt := strings.ToLower(strings.Join(os.Args[1:], " "))
	if !strings.Contains(prompt, "password") && !strings.Contains(prompt, "passwort") {
		os.Exit(1)
	}
	pw, err := os.ReadFile(os.Getenv(passwordEnv))
	if err != nil {
		os.Exit(1)
	}
	fmt.Println(string(pw))
	return true
}

// AgentBinary sucht hearthguard-agent neben dem laufenden Programm, sonst im
// Suchpfad.
func AgentBinary() (string, error) {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "hearthguard-agent")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	if p, err := exec.LookPath("hearthguard-agent"); err == nil {
		return p, nil
	}
	return "", errors.New("Programm hearthguard-agent nicht gefunden – es muss neben der Eltern-App liegen")
}

// shellQuote setzt s in einfache Anführungszeichen (für sh).
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// installScript läuft auf dem Kinder-PC. Über stdin kommen zuerst das
// Passwort und der GRUB-Hash (je eine Zeile, Hash ggf. leer), dann size Bytes
// Programm. Das Passwort steht nie in einer Befehlszeile (printf ist in sh
// eingebaut). sudo -v prüft zuerst NUR das Passwort – bei einem Tippfehler
// zählt das einmal, nicht doppelt. Danach bekommt setup das (nun sicher
// richtige) Passwort noch einmal, falls sudo es sich nicht merkt
// (timestamp_timeout=0); setup überspringt diese Zeile und liest den Hash.
func installScript(size int, childUser, key, flags string) string {
	return fmt.Sprintf(`set -e
IFS= read -r pw
IFS= read -r gh
d=$(mktemp -d "$HOME/.hearthguard.XXXXXX")
trap 'rm -rf "$d"' EXIT
head -c %d > "$d/hearthguard-agent"
[ "$(wc -c < "$d/hearthguard-agent")" -eq %d ] || { echo "Übertragung unvollständig" >&2; exit 1; }
chmod 755 "$d/hearthguard-agent"
printf '%%s\n' "$pw" | sudo -S -p '' -v
printf '%%s\n%%s\n' "$pw" "$gh" | sudo -S -p '' "$d/hearthguard-agent" setup -user %s -key %s%s
`, size, size, shellQuote(childUser), shellQuote(key), flags)
}

// remoteCommand verpackt das Skript so, dass es unter jeder Anmelde-Shell
// (bash, zsh, fish, …) gleich ankommt: nur Base64-Zeichen in einfachen
// Anführungszeichen, ausgeführt von sh.
func remoteCommand(script string) string {
	return `sh -c 'eval "$(printf %s ` + base64.StdEncoding.EncodeToString([]byte(script)) + ` | base64 -d)"'`
}

// Install richtet einen Kinder-PC per SSH ein und gibt die Ausgabe von
// „setup“ zurück.
func Install(ctx context.Context, o InstallOptions) (string, error) {
	o.Host, o.Admin, o.ChildUser = strings.TrimSpace(o.Host), strings.TrimSpace(o.Admin), strings.TrimSpace(o.ChildUser)
	switch {
	case o.Host == "" || strings.HasPrefix(o.Host, "-") || strings.ContainsAny(o.Host, " @"):
		return "", errors.New("Adresse fehlt oder ist ungültig (nur Rechnername oder IP)")
	case !userName.MatchString(o.Admin):
		return "", errors.New("Admin-Konto fehlt oder ist ungültig")
	case !userName.MatchString(o.ChildUser):
		return "", errors.New("Kinderkonto fehlt oder ist ungültig")
	case o.Admin == o.ChildUser:
		return "", errors.New("Admin-Konto und Kinderkonto müssen verschieden sein")
	case strings.ContainsAny(o.Password, "\n\r"):
		return "", errors.New("Passwort darf keinen Zeilenumbruch enthalten")
	}
	var err error
	if o.Agent == "" {
		if o.Agent, err = AgentBinary(); err != nil {
			return "", err
		}
	}
	if o.Key == "" {
		if o.Key, err = PublicKey(); err != nil {
			return "", err
		}
	}
	bin, err := os.ReadFile(o.Agent)
	if err != nil {
		return "", err
	}
	flags, grubHash := "", ""
	if o.Lockdown {
		flags += " -sperren"
	} else {
		flags += " -entsperren"
	}
	if o.RemoveAdmin {
		flags += " -admin-entfernen"
	}
	if o.GrubPassword != "" {
		if grubHash, err = GrubHash(o.GrubPassword); err != nil {
			return "", err
		}
		flags += " -grub-passwort-stdin"
	}
	cmd := exec.CommandContext(ctx, "ssh",
		"-o", "StrictHostKeyChecking=accept-new", "-o", "ConnectTimeout=10",
		"-o", "NumberOfPasswordPrompts=1", "-o", "ControlPath=none",
		"-l", o.Admin, "--", o.Host, remoteCommand(installScript(len(bin), o.ChildUser, o.Key, flags)))
	cmd.Stdin = io.MultiReader(strings.NewReader(o.Password+"\n"+grubHash+"\n"), bytes.NewReader(bin))
	cmd.Env = os.Environ()
	if o.AskPass != "" {
		// Passwort nicht in die Umgebung (die erben alle Kindprozesse von ssh),
		// sondern in eine nur für uns lesbare Datei, die gleich wieder verschwindet
		dir, err := os.MkdirTemp(cmp.Or(os.Getenv("XDG_RUNTIME_DIR"), os.TempDir()), "hearthguard-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(dir)
		pwFile := filepath.Join(dir, "pw")
		if err := os.WriteFile(pwFile, []byte(o.Password), 0o600); err != nil {
			return "", err
		}
		cmd.Env = append(cmd.Env, "SSH_ASKPASS="+o.AskPass, "SSH_ASKPASS_REQUIRE=force",
			askPassEnv+"=1", passwordEnv+"="+pwFile)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	text := strings.TrimSpace(out.String())
	if err == nil {
		return text, nil
	}
	// Hinweise nur für die typischen Meldungen von ssh und sudo selbst
	switch low := strings.ToLower(text); {
	case strings.Contains(low, "connection refused"):
		text += "\n\nAuf dem Kinder-PC läuft kein SSH. Dort einmalig ausführen:\n  sudo systemctl enable --now sshd"
	case strings.Contains(low, "incorrect password") || strings.Contains(low, "sorry, try again") ||
		strings.Contains(low, "not in the sudoers"):
		text += "\n\nDas Admin-Konto darf auf dem Kinder-PC kein sudo, oder das Passwort stimmt nicht."
	case strings.Contains(low, "permission denied (") || strings.Contains(low, "permission denied, please try again"):
		text += "\n\nAdmin-Konto oder Passwort falsch."
	}
	return "", fmt.Errorf("Einrichten fehlgeschlagen: %s", cmp.Or(text, err.Error()))
}
