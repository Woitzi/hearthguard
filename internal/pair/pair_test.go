package pair

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIabc+/="

type result struct {
	name string
	err  error
}

// start shows the code on a free port of this PC.
func start(t *testing.T, ctx context.Context, code string, setup func(string) (Answer, error)) (string, chan result) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	o, done := &offer{code: code, setup: setup}, make(chan result, 1)
	go func() {
		name, err := o.serve(ctx, l)
		done <- result{name, err}
	}()
	return l.Addr().String(), done
}

func accept(keys *[]string) func(string) (Answer, error) {
	return func(k string) (Answer, error) {
		*keys = append(*keys, k)
		return Answer{Hostname: "kid\x1b[31m-pc", Account: "boss", HostKeys: []string{"ssh-ed25519 AAAA"}}, nil
	}
}

func TestCode(t *testing.T) {
	for range 200 {
		c := newCode()
		if got, ok := ParseCode(" " + strings.ToLower(c[:3]) + "–" + c[3:] + "\n"); !ok || got != c {
			t.Fatalf("%q %q %v", c, got, ok)
		}
		if got, ok := ParseCode(Pretty(c)); !ok || got != c {
			t.Fatalf("%q %q %v", c, got, ok)
		}
	}
	for _, s := range []string{"", "ABCD-EFG", "ABCD-EFGHJ", "ABCD-EFG0", "ABCD-EFGI", "ABCDÄEFG"} {
		if _, ok := ParseCode(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestPair(t *testing.T) {
	var keys []string
	addr, done := start(t, context.Background(), "ABCDEFGH", accept(&keys))
	// a wrong code first: the right one still works
	if _, err := connect(context.Background(), addr, "ABCDEFGJ", testKey, "x"); err != ErrCode {
		t.Fatal(err)
	}
	ans, err := connect(context.Background(), addr, "ABCDEFGH", testKey+" me@pc", "main\npc")
	if err != nil || ans.Account != "boss" || ans.Hostname != "kid[31m-pc" || ans.Address != "127.0.0.1" {
		t.Fatalf("%+v %v", ans, err)
	}
	if r := <-done; r.err != nil || r.name != "mainpc" || !slices.Equal(keys, []string{testKey}) {
		t.Fatalf("%+v %q", r, keys)
	}
	if _, err := connect(context.Background(), addr, "ABCDEFGH", testKey, "x"); err != ErrSilent {
		t.Fatal("the code was used twice", err)
	}
}

func TestAttempts(t *testing.T) {
	var keys []string
	addr, done := start(t, context.Background(), "ABCDEFGH", accept(&keys))
	for range Attempts {
		if _, err := connect(context.Background(), addr, "ABCDEFGJ", testKey, "x"); err != ErrCode {
			t.Fatal(err)
		}
	}
	if r := <-done; r.err != ErrAttempts || len(keys) != 0 {
		t.Fatalf("%+v %q", r, keys)
	}
	if _, err := connect(context.Background(), addr, "ABCDEFGH", testKey, "x"); err == nil {
		t.Fatal("still open")
	}
}

func TestExpires(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var keys []string
	addr, done := start(t, ctx, "ABCDEFGH", accept(&keys))
	if r := <-done; !errors.Is(r.err, context.DeadlineExceeded) {
		t.Fatal(r.err)
	}
	if _, err := connect(context.Background(), addr, "ABCDEFGH", testKey, "x"); err != ErrSilent {
		t.Fatal(err)
	}
}

// Somebody in between ends both TLS connections and passes on everything that is said.
func TestManInTheMiddle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var keys []string
	addr, done := start(t, ctx, "ABCDEFGH", accept(&keys))
	conf, err := serverConfig(protocolV1)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp4", "127.0.0.1:0", conf)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		victim, err := l.Accept()
		if err != nil {
			return
		}
		defer victim.Close()
		target, err := tls.Dial("tcp4", addr, clientConfig(protocolV1))
		if err != nil {
			return
		}
		defer target.Close()
		go io.Copy(target, victim)
		io.Copy(victim, target)
	}()
	if _, err := connect(context.Background(), l.Addr().String(), "ABCDEFGH", testKey, "x"); err != ErrCode {
		t.Fatal(err)
	}
	cancel()
	if <-done; len(keys) != 0 {
		t.Fatal("the key got through")
	}
}

// Somebody who only pretends to show a code is not believed.
func TestStranger(t *testing.T) {
	conf, _ := serverConfig(protocolV1)
	l, err := tls.Listen("tcp4", "127.0.0.1:0", conf)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			var req request
			receive(c, &req, patience)
			// sends the proof of the main PC back
			send(c, Answer{Proof: req.Proof, Account: "boss", HostKeys: []string{"ssh-ed25519 AAAA"}})
			c.Close()
		}
	}()
	if _, err := connect(context.Background(), l.Addr().String(), "ABCDEFGH", testKey, "x"); err != ErrStranger {
		t.Fatal(err)
	}
}

func TestSetupFails(t *testing.T) {
	boom := errors.New("disk full")
	addr, done := start(t, context.Background(), "ABCDEFGH", func(string) (Answer, error) { return Answer{}, boom })
	if _, err := connect(context.Background(), addr, "ABCDEFGH", testKey, "x"); err != ErrSetup {
		t.Fatal(err)
	}
	if r := <-done; r.err != boom {
		t.Fatal(r.err)
	}
}

func TestBadKey(t *testing.T) {
	for _, k := range []string{"", "ssh-ed25519", "ssh-ed25519 AA;reboot", "command=\"x\" ssh-ed25519 AAAA"} {
		if _, err := connect(context.Background(), "127.0.0.1:1", "ABCDEFGH", k, "x"); err == nil || err == ErrSilent {
			t.Errorf("%q: %v", k, err)
		}
	}
}

func TestFind(t *testing.T) {
	var keys []string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr, _ := start(t, ctx, "ABCDEFGH", accept(&keys))
	_, p, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(p)
	if got := ask(ctx, []string{"127.0.0.1", "127.0.0.2"}, port, protocolV1); !slices.Equal(got, []string{"127.0.0.1"}) {
		t.Fatal(got)
	}
	// looking for it costs no attempt
	for range Attempts + 1 {
		ask(ctx, []string{"127.0.0.1"}, port, protocolV1)
	}
	if _, err := connect(ctx, addr, "ABCDEFGH", testKey, "x"); err != nil {
		t.Fatal(err)
	}
	// another program on the port is not it
	l, _ := net.Listen("tcp4", "127.0.0.1:0")
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, "SSH-2.0-x\r\n")
			c.Close()
		}
	}()
	if got := ask(ctx, []string{"127.0.0.1"}, l.Addr().(*net.TCPAddr).Port, protocolV1); len(got) != 0 {
		t.Fatal(got)
	}
	if n := neighbours(netip.MustParsePrefix("10.1.2.3/8")); len(n) != 255 || n[0] != "10.1.2.0" || slices.Contains(n, "10.1.2.3") {
		t.Fatal(len(n), n[0])
	}
	if n := neighbours(netip.MustParsePrefix("10.1.2.3/30")); !slices.Equal(n, []string{"10.1.2.0", "10.1.2.1", "10.1.2.2"}) {
		t.Fatal(n)
	}
}

// The script with stand-ins for the programs of the system. Every shell that a
// distribution uses as sh has to understand it.
func TestScript(t *testing.T) {
	for _, shell := range []string{"dash", "bash", "busybox"} {
		path, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		t.Run(shell, func(t *testing.T) {
			for _, c := range []struct {
				name, key, sshd string
				want, never     []string
			}{
				{"cancelled", "", "port 22\npermitrootlogin without-password",
					[]string{"systemctl enable --now sshd", "systemctl disable sshd.service", "systemctl stop sshd.service", "firewall-cmd --remove-port=47148/tcp"}, []string{"root key", "admin key", "--permanent"}},
				{"paired", testKey, "Port 22\nPermitRootLogin prohibit-password",
					[]string{"admin key " + testKey + " hearthguard", "root key restrict " + testKey + " hearthguard-root", "firewall-cmd --permanent --add-service=ssh", "firewall-cmd --remove-port=47148/tcp"}, []string{"disable", "stop"}},
				{"no root", testKey, "port 22\npermitrootlogin forced-commands-only", []string{"admin key " + testKey + " hearthguard"}, []string{"root key"}},
				{"other port", "", "port 2222", []string{"systemctl stop sshd.service"}, []string{"admin key"}},
			} {
				t.Run(c.name, func(t *testing.T) {
					dir := t.TempDir()
					log := filepath.Join(dir, "log")
					fake := `systemctl() { case "$*" in *is-*|"cat ssh."*|"cat ssh"*.socket) return 3 ;; cat*) return 0 ;; esac; echo "systemctl $*" >> ` + log + `; }
id() { echo 1000; }
sshd() { printf '%s\n' '` + c.sshd + `'; }
getent() { echo "x:x:0:0::` + dir + `/$2:/bin/sh"; }
firewall-cmd() { echo "firewall-cmd $*" >> ` + log + `; case $* in *--query*) return 1 ;; esac; }
runuser() { shift 3; "$@"; }
restorecon() { :; }
command() { case $2 in ufw) return 1 ;; esac; return 0; }
`
					if shell != "bash" { // cannot name a function like that
						fake = strings.ReplaceAll(fake, "firewall-cmd()", "firewall_cmd()")
					}
					script := strings.Replace(allowScript, "\nexport PATH\n", "\nPATH=$PATH:$TESTPATH; export PATH\n"+fake, 1)
					if shell != "bash" {
						script = strings.NewReplacer("firewall-cmd -", "firewall_cmd -").Replace(script)
					}
					script = strings.ReplaceAll(script, "/etc/ssh/", dir+"/")
					os.WriteFile(filepath.Join(dir, "ssh_host_ed25519_key.pub"), []byte("ssh-ed25519 AAAA root@pc\n"), 0o644)
					argv := []string{path, "-s", "--", "boss", "47148"}
					if shell == "busybox" {
						argv = append([]string{path, "sh"}, argv[1:]...)
					}
					os.MkdirAll(filepath.Join(dir, "root"), 0o700)
					os.MkdirAll(filepath.Join(dir, "boss"), 0o700)
					cmd := exec.Command(argv[0], argv[1:]...)
					cmd.Env = append(os.Environ(), "TESTPATH="+os.Getenv("PATH"))
					in, _ := cmd.StdinPipe()
					var out strings.Builder
					cmd.Stdout, cmd.Stderr = &out, &out
					if err := cmd.Start(); err != nil {
						t.Fatal(err)
					}
					io.WriteString(in, script)
					time.Sleep(300 * time.Millisecond) // the key only comes when somebody typed the code
					if c.key != "" {
						io.WriteString(in, c.key+"\n")
					}
					in.Close()
					cmd.Wait()
					b, _ := os.ReadFile(log)
					got := string(b)
					for _, u := range []struct{ who, home string }{{"admin", "boss"}, {"root", "root"}} {
						k, _ := os.ReadFile(filepath.Join(dir, u.home, ".ssh/authorized_keys"))
						if len(k) > 0 {
							got += u.who + " key " + string(k)
						}
					}
					for _, w := range c.want {
						if !strings.Contains(got, w) {
							t.Errorf("missing %q in\n%s\n%s", w, got, out.String())
						}
					}
					for _, w := range c.never {
						if strings.Contains(got, w) {
							t.Errorf("unexpected %q in\n%s", w, got)
						}
					}
					if !strings.Contains(out.String(), "@@hostkey ssh-ed25519 AAAA\n") && c.name != "other port" {
						t.Error(out.String())
					}
					if ready := strings.Contains(out.String(), "@@ready"); ready == (c.name == "other port") {
						t.Error(out.String())
					}
					if done := strings.Contains(out.String(), "@@done"); done != (c.key != "") {
						t.Error(out.String())
					}
				})
			}
		})
	}
}
