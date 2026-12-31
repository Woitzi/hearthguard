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

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// Remote setup of a managed PC: the agent is copied over SSH using the managed PC's admin
// account and set up there with sudo – the same steps as by hand (scp + "sudo
// ./hearthguard-agent setup").

// InstallOptions: input for Install.
type InstallOptions struct {
	Host      string // address of the managed PC
	Admin     string // account with sudo rights on the managed PC
	ChildUser string // the child's account
	Password  string // password of the admin account (for SSH and sudo; not stored)
	Agent     string // path to the hearthguard-agent program ("" = AgentBinary())
	Key       string // this PC's public key ("" = CreateKey())
	AskPass   string // program that ssh runs to ask for the password (see AskPassMain)
	// lockdown (stage 2)
	Lockdown     bool   // block installing, system settings and admin programs
	RemoveAdmin  bool   // take admin rights away from the managed account
	GrubPassword string // boot menu password ("" = do not change)
}

// GrubHash creates a password hash like grub2-mkpasswd-pbkdf2 (PBKDF2-SHA512, 10000
// rounds, 64-byte salt) – the password itself never leaves the main PC.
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

// Account names: upper/lower case matters (Fedora allows e.g. "Alex").
var userName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*\$?$`)

// Environment variables for ssh's password prompt.
const (
	askPassEnv  = "HEARTHGUARD_ASKPASS"
	passwordEnv = "HEARTHGUARD_ASKPASS_FILE" // path of a file (0600) containing the password
)

// AskPassMain: if ssh starts this program as its password prompt (SSH_ASKPASS), it prints
// the password and returns true – exit right away then. Only password prompts are
// answered, nothing else.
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

// AgentBinary looks for hearthguard-agent next to the running program, otherwise in PATH.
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
	return "", errors.New(i18n.T("program hearthguard-agent not found – it must be next to the main app"))
}

// shellQuote puts s in single quotes (for sh).
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// installScript runs on the managed PC. Stdin carries the password and the GRUB hash first
// (one line each, the hash may be empty), then size bytes of program. The password never
// appears on a command line (printf is built into sh); the hash is written to a file in
// the private working folder. sudo -v first checks ONLY the password – a typo then
// counts once, not twice. After that sudo gets it again in case it does not remember it
// (timestamp_timeout=0).
func installScript(size int, childUser, key, flags string) string {
	return fmt.Sprintf(`set -e
IFS= read -r pw
IFS= read -r gh
d=$(mktemp -d "$HOME/.hearthguard.XXXXXX")
trap 'rm -rf "$d"' EXIT
head -c %d > "$d/hearthguard-agent"
[ "$(wc -c < "$d/hearthguard-agent")" -eq %d ] || { echo "transfer incomplete" >&2; exit 1; }
chmod 755 "$d/hearthguard-agent"
printf '%%s\n' "$gh" > "$d/grub"
printf '%%s\n' "$pw" | sudo -S -p '' -v
printf '%%s\n' "$pw" | sudo -S -p '' "$d/hearthguard-agent" setup -user %s -key %s%s
`, size, size, shellQuote(childUser), shellQuote(key), flags)
}

// remoteCommand wraps the script so that it arrives unchanged under any login shell
// (bash, zsh, fish, …): only base64 characters in single quotes, run by sh.
func remoteCommand(script string) string {
	return `sh -c 'eval "$(printf %s ` + base64.StdEncoding.EncodeToString([]byte(script)) + ` | base64 -d)"'`
}

// Install sets up a managed PC over SSH and returns the output of "setup". At the first
// contact it returns a HostKeyError.
func Install(ctx context.Context, o InstallOptions) (string, error) {
	o.Host, o.Admin, o.ChildUser = strings.TrimSpace(o.Host), strings.TrimSpace(o.Admin), strings.TrimSpace(o.ChildUser)
	switch {
	case o.Host == "" || strings.HasPrefix(o.Host, "-") || strings.ContainsAny(o.Host, " @"):
		return "", errors.New(i18n.T("address missing or invalid (host name or IP only)"))
	case !userName.MatchString(o.Admin):
		return "", errors.New(i18n.T("admin account missing or invalid"))
	case !userName.MatchString(o.ChildUser):
		return "", errors.New(i18n.T("managed account missing or invalid"))
	case o.Admin == o.ChildUser:
		return "", errors.New(i18n.T("admin account and managed account must be different"))
	case strings.ContainsAny(o.Password, "\n\r"):
		return "", errors.New(i18n.T("the password must not contain a line break"))
	}
	var err error
	if o.Agent == "" {
		if o.Agent, err = AgentBinary(); err != nil {
			return "", err
		}
	}
	if o.Key == "" {
		if o.Key, err = CreateKey(ctx); err != nil {
			return "", err
		}
	}
	bin, err := os.ReadFile(o.Agent)
	if err != nil {
		return "", err
	}
	flags, grubHash := "", ""
	if o.Lockdown {
		flags += " -lock"
	} else {
		flags += " -unlock"
	}
	if o.RemoveAdmin {
		flags += " -remove-admin"
	}
	if o.GrubPassword != "" {
		if grubHash, err = GrubHash(o.GrubPassword); err != nil {
			return "", err
		}
		flags += ` -grub-password-file "$d/grub"`
	}
	args := append([]string{strictHost[0], strictHost[1], "-o", "ConnectTimeout=10",
		"-o", "NumberOfPasswordPrompts=1", "-o", "ControlPath=none", "-l", o.Admin}, remote.Identity()...)
	cmd := exec.CommandContext(ctx, "ssh", append(args, "--", o.Host, remoteCommand(installScript(len(bin), o.ChildUser, o.Key, flags)))...)
	cmd.Stdin = io.MultiReader(strings.NewReader(o.Password+"\n"+grubHash+"\n"), bytes.NewReader(bin))
	cmd.Env = os.Environ()
	if o.AskPass != "" {
		env, cleanup, err := askPassEnviron(o.Password, o.AskPass)
		if err != nil {
			return "", err
		}
		defer cleanup()
		cmd.Env = env
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	text := strings.TrimSpace(out.String())
	if err == nil {
		return text, nil
	}
	if isUnknownHost(text) {
		return "", unknownHost(ctx, o.Host, o.Admin, pinHost)
	}
	// hints only for the typical messages of ssh and sudo themselves
	switch low := strings.ToLower(text); {
	case strings.Contains(low, "connection refused"):
		text += i18n.T("\n\nSSH is not running on the managed PC. Run this there once:\n  sudo systemctl enable --now sshd")
	case strings.Contains(low, "incorrect password") || strings.Contains(low, "sorry, try again") ||
		strings.Contains(low, "not in the sudoers"):
		text += i18n.T("\n\nThe admin account may not use sudo on the managed PC, or the password is wrong.")
	case strings.Contains(low, "permission denied (") || strings.Contains(low, "permission denied, please try again"):
		text += i18n.T("\n\nWrong admin account or password.")
	}
	return "", fmt.Errorf(i18n.T("setup failed: %s"), cmp.Or(text, err.Error()))
}

// askPassEnviron: environment in which ssh gets the password from the program askPass. The
// password is not in the environment itself (all child processes of ssh inherit it) but in
// a file only we can read; cleanup deletes it.
func askPassEnviron(password, askPass string) (env []string, cleanup func(), err error) {
	dir, err := os.MkdirTemp(cmp.Or(os.Getenv("XDG_RUNTIME_DIR"), os.TempDir()), "hearthguard-")
	if err != nil {
		return nil, nil, err
	}
	cleanup = func() { os.RemoveAll(dir) }
	pwFile := filepath.Join(dir, "pw")
	if err := os.WriteFile(pwFile, []byte(password), 0o600); err != nil {
		cleanup()
		return nil, nil, err
	}
	return append(os.Environ(), "SSH_ASKPASS="+askPass, "SSH_ASKPASS_REQUIRE=force",
		askPassEnv+"=1", passwordEnv+"="+pwFile), cleanup, nil
}
