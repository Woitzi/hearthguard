package parent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstall spielt den Kinder-PC nach: ein „ssh“, das den fernen Befehl
// lokal mit sh ausführt, und ein „sudo“, das das Passwort prüft.
func TestInstall(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	home := filepath.Join(dir, "home")
	for _, d := range []string{bin, home} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// ssh: letztes Argument ist der ferne Befehl
	write(filepath.Join(bin, "ssh"), "#!/bin/sh\nfor a; do last=$a; done\nexec sh -c \"$last\"\n")
	// sudo merkt sich nichts (wie timestamp_timeout=0): jeder Aufruf liest
	// das Passwort; -v darf dabei nur EINE Zeile bekommen (kein Zweitversuch)
	write(filepath.Join(bin, "sudo"), "#!/bin/sh\n[ \"$1\" = -S ] || exit 9\nshift 3\nIFS= read -r pw\n"+
		"[ \"$pw\" = \"geh eim's\" ] || { echo 'Sorry, try again.' >&2; exit 1; }\n"+
		"if [ \"$1\" = -v ]; then IFS= read -r more && { echo 'zweiter Versuch gelesen' >&2; exit 1; }; exit 0; fi\nexec \"$@\"\n")
	// „Agent“ mit GRUB-Option liest den Hash von stdin und meldet ihn
	grubAgent := filepath.Join(dir, "grub-agent")
	write(grubAgent, "#!/bin/sh\nfor a; do f=$a; done\necho \"$* | $(cat \"$f\")\"\n")
	// „Agent“: meldet seine Argumente und dass er vollständig ankam
	agent := filepath.Join(dir, "hearthguard-agent")
	write(agent, "#!/bin/sh\necho \"setup-args: $*\"\n"+strings.Repeat("# Füllung\n", 5000))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HOME", home)

	key := "ssh-ed25519 AAAAC3Nza eltern's pc"
	o := InstallOptions{Host: "kinder-pc", Admin: "Papa", ChildUser: "mia", Password: "geh eim's", Agent: agent, Key: key}
	out, err := Install(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if want := "setup-args: setup -user mia -key " + key + " -entsperren"; out != want {
		t.Fatalf("Ausgabe %q, erwartet %q", out, want)
	}
	if left, _ := os.ReadDir(home); len(left) != 0 {
		t.Fatalf("Reste im Home-Verzeichnis: %v", left)
	}

	og := o
	og.Agent, og.Lockdown, og.RemoveAdmin, og.GrubPassword = grubAgent, true, true, "start"
	out, err = Install(context.Background(), og)
	if err != nil || !strings.Contains(out, "-sperren -admin-entfernen -grub-passwort-datei ") || !strings.Contains(out, "/grub | grub.pbkdf2.sha512.10000.") {
		t.Fatalf("Abriegeln/GRUB nicht übergeben: %q %v", out, err)
	}

	o.Password = "falsch"
	if _, err := Install(context.Background(), o); err == nil || !strings.Contains(err.Error(), "kein sudo") {
		t.Fatalf("falsches Passwort: %v", err)
	}
	for _, bad := range []InstallOptions{
		{Host: "-oProxyCommand=x", Admin: "papa", ChildUser: "mia"},
		{Host: "pc", Admin: "papa", ChildUser: "mia; rm"},
		{Host: "pc", Admin: "mia", ChildUser: "mia"},
	} {
		if _, err := Install(context.Background(), bad); err == nil {
			t.Fatalf("%+v hätte abgelehnt werden müssen", bad)
		}
	}
}

func TestAskPassFile(t *testing.T) {
	// Install legt die Passwortdatei an und räumt sie wieder weg
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o755)
	// ssh-Attrappe: ruft die Passwortabfrage auf wie das echte ssh
	os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\n\"$SSH_ASKPASS\" 'user@pc password:'\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "askpass"), []byte("#!/bin/sh\nprintf 'got:'; cat \"$HEARTHGUARD_ASKPASS_FILE\"; echo\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	agent := filepath.Join(dir, "agent")
	os.WriteFile(agent, []byte("x"), 0o755)
	out, err := Install(context.Background(), InstallOptions{Host: "pc", Admin: "papa", ChildUser: "mia",
		Password: "geheim", Agent: agent, Key: "ssh-ed25519 AAAA", AskPass: filepath.Join(bin, "askpass")})
	if err != nil || out != "got:geheim" {
		t.Fatalf("%q %v", out, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "hearthguard-*")); len(left) != 0 {
		t.Fatalf("Passwortdatei nicht entfernt: %v", left)
	}
}
