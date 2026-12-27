package parent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstall imitates the managed PC: an "ssh" that runs the remote command locally with
// sh, and a "sudo" that checks the password.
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
	// ssh: the last argument is the remote command
	write(filepath.Join(bin, "ssh"), "#!/bin/sh\nfor a; do last=$a; done\nexec sh -c \"$last\"\n")
	// sudo remembers nothing (like timestamp_timeout=0): every call reads the password;
	// -v may only get ONE line (no second attempt)
	write(filepath.Join(bin, "sudo"), "#!/bin/sh\n[ \"$1\" = -S ] || exit 9\nshift 3\nIFS= read -r pw\n"+
		"[ \"$pw\" = \"sec ret's\" ] || { echo 'Sorry, try again.' >&2; exit 1; }\n"+
		"if [ \"$1\" = -v ]; then IFS= read -r more && { echo 'second attempt read' >&2; exit 1; }; exit 0; fi\nexec \"$@\"\n")
	// an "agent" with the GRUB option reads the hash from stdin and reports it
	grubAgent := filepath.Join(dir, "grub-agent")
	write(grubAgent, "#!/bin/sh\nfor a; do f=$a; done\necho \"$* | $(cat \"$f\")\"\n")
	// "agent": reports its arguments and that it arrived completely
	agent := filepath.Join(dir, "hearthguard-agent")
	write(agent, "#!/bin/sh\necho \"setup-args: $*\"\n"+strings.Repeat("# padding\n", 5000))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HOME", home)

	key := "ssh-ed25519 AAAAC3Nza parent's pc"
	o := InstallOptions{Host: "child-pc", Admin: "Papa", ChildUser: "mia", Password: "sec ret's", Agent: agent, Key: key}
	out, err := Install(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if want := "setup-args: setup -user mia -key " + key + " -unlock"; out != want {
		t.Fatalf("output %q, want %q", out, want)
	}
	if left, _ := os.ReadDir(home); len(left) != 0 {
		t.Fatalf("leftovers in the home directory: %v", left)
	}

	og := o
	og.Agent, og.Lockdown, og.RemoveAdmin, og.GrubPassword = grubAgent, true, true, "start"
	out, err = Install(context.Background(), og)
	if err != nil || !strings.Contains(out, "-lock -remove-admin -grub-password-file ") || !strings.Contains(out, "/grub | grub.pbkdf2.sha512.10000.") {
		t.Fatalf("lockdown/GRUB not passed on: %q %v", out, err)
	}

	o.Password = "wrong"
	if _, err := Install(context.Background(), o); err == nil || !strings.Contains(err.Error(), "may not use sudo") {
		t.Fatalf("wrong password: %v", err)
	}
	for _, bad := range []InstallOptions{
		{Host: "-oProxyCommand=x", Admin: "papa", ChildUser: "mia"},
		{Host: "pc", Admin: "papa", ChildUser: "mia; rm"},
		{Host: "pc", Admin: "mia", ChildUser: "mia"},
	} {
		if _, err := Install(context.Background(), bad); err == nil {
			t.Fatalf("%+v should have been refused", bad)
		}
	}
}

func TestAskPassFile(t *testing.T) {
	// Install creates the password file and cleans it up again
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o755)
	// fake ssh: calls the password prompt like the real ssh
	os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\n\"$SSH_ASKPASS\" 'user@pc password:'\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "askpass"), []byte("#!/bin/sh\nprintf 'got:'; cat \"$HEARTHGUARD_ASKPASS_FILE\"; echo\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	agent := filepath.Join(dir, "agent")
	os.WriteFile(agent, []byte("x"), 0o755)
	out, err := Install(context.Background(), InstallOptions{Host: "pc", Admin: "papa", ChildUser: "mia",
		Password: "secret", Agent: agent, Key: "ssh-ed25519 AAAA", AskPass: filepath.Join(bin, "askpass")})
	if err != nil || out != "got:secret" {
		t.Fatalf("%q %v", out, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "hearthguard-*")); len(left) != 0 {
		t.Fatalf("password file not removed: %v", left)
	}
}
