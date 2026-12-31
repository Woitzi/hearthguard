package parent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/pair"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// mainPCHousehold has the PCs a and b; answer decides what happens with a script on them.
func mainPCHousehold(t *testing.T, answer func(id, script string) (string, error)) *Household {
	t.Helper()
	h, err := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	if err != nil {
		t.Fatal(err)
	}
	h.pc = func(d Device) remote.PC {
		return remote.PC{Admin: d.Admin, Shell: func(_ context.Context, s string) (string, string, error) {
			errOut, err := answer(d.ID, s)
			return "", errOut, err
		}}
	}
	h.change(func() error {
		h.d.Children, h.d.Devices = []*Child{group("g", "Office", "")}, []*Device{sshPC("a", "g"), sshPC("b", "g")}
		h.d.Devices[0].Root, h.d.Devices[1].Root = false, false
		return nil
	})
	return h
}

func exit(code string) error { return exec.Command("sh", "-c", "exit "+code).Run() }

func TestTakeOver(t *testing.T) {
	newHome, oldHome := t.TempDir(), t.TempDir()
	var mu sync.Mutex
	stored, down := map[string]bool{}, true
	old := mainPCHousehold(t, func(id, s string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if id == "b" && down {
			return "no route", exit("255")
		}
		if strings.Contains(s, "authorized_keys") {
			stored[id] = !strings.Contains(s, "sed -i")
		}
		return "", nil
	})
	os.Mkdir(filepath.Join(oldHome, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(oldHome, ".ssh/known_hosts"), []byte("a.local "+testHostKey+"\n"), 0o600)

	fresh := mainPCHousehold(t, func(id, s string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if !stored[id] {
			return "boss@a: Permission denied (publickey).", exit("255")
		}
		return "", nil
	})
	fresh.change(func() error { fresh.d.Children, fresh.d.Devices = []*Child{group("x", "Mine", "")}, nil; return nil })

	t.Setenv("HOME", newHome)
	shown, done := make(chan string, 1), make(chan error, 1)
	var taken Taken
	go func() {
		var err error
		taken, err = fresh.TakeOver(t.Context(), func(s pair.Shown) { shown <- s.Code })
		done <- err
	}()
	var code string
	select {
	case code = <-shown:
	case err := <-done:
		t.Skip("the port is in use here: ", err)
	}
	if _, err := old.HandOver(t.Context(), code, "127.0.0.1"); err == nil { // has the same key now
		t.Fatal("handed over to itself")
	}
	<-done
	go func() {
		var err error
		taken, err = fresh.TakeOver(t.Context(), func(s pair.Shown) { shown <- s.Code })
		done <- err
	}()
	code = <-shown
	t.Setenv("HOME", oldHome)
	if name, err := old.HandOver(t.Context(), code, "127.0.0.1"); err != nil || name == "" {
		t.Fatal(name, err)
	}
	if err := <-done; err != nil || taken.PCs != 2 {
		t.Fatalf("%+v %v", taken, err)
	}
	if b, _ := os.ReadFile(filepath.Join(oldHome, ".ssh/known_hosts")); strings.Count(string(b), testHostKey) != 1 { // both use this file here
		t.Errorf("%q", b)
	}
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(fresh.Path), "household-before-transfer.json")); err != nil || !strings.Contains(string(b), "Mine") {
		t.Error("no copy of the old settings", err)
	}
	if err := fresh.on("a", func(pc remote.PC, _ string) error { return pc.Reach(t.Context()) }); !errors.Is(err, errAwaitKey) {
		t.Errorf("%v", err)
	}

	fresh.SyncAll(t.Context())
	if d := fresh.Children()[1].Devices[0]; !d.Waiting() {
		t.Errorf("%q", d.Err)
	}

	// one PC is off: it follows later
	for _, r := range old.ForEach(t.Context(), old.MainPCWork(), old.TellMainPC, nil) {
		if (r.Err == nil) != (r.DeviceID == "a") {
			t.Errorf("%+v", r)
		}
	}
	m := old.MainPCs()
	if len(m) != 1 || m[0].PCs != 2 || len(m[0].Open) != 1 || m[0].Open[0].Err == nil {
		t.Fatalf("%+v", m)
	}
	if err := fresh.on("a", func(pc remote.PC, _ string) error { return pc.Reach(t.Context()) }); err != nil {
		t.Error(err)
	}
	fresh.mu.Lock()
	if fresh.device("a").AwaitKey || !fresh.device("b").AwaitKey {
		t.Error("AwaitKey is wrong")
	}
	fresh.mu.Unlock()
	mu.Lock()
	down = false
	mu.Unlock()
	old.catchUp(t.Context(), "b")
	if m := old.MainPCs(); !stored["b"] || len(m[0].Open) != 0 || len(m[0].Errors) != 0 {
		t.Fatalf("%+v", m)
	}

	// shut out, while one is off again; it stays visible until then
	down = true
	if err := old.RemoveMainPC(m[0].Key); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		old.SetPassword(id, "secret")
		old.TellMainPC(t.Context(), id)
	}
	if m := old.MainPCs(); stored["a"] || !stored["b"] || len(m) != 1 || !m[0].Leaving || len(m[0].Open) != 1 {
		t.Fatalf("%+v %v", m, stored)
	}
	down = false
	old.catchUp(t.Context(), "b") // still pauses
	if !stored["b"] {
		t.Error("no pause")
	}
	old.Now = func() time.Time { return time.Now().Add(time.Hour) }
	old.catchUp(t.Context(), "b")
	if stored["b"] || len(old.MainPCs()) != 0 {
		t.Errorf("%+v", old.MainPCs())
	}
}

func TestRemovedPCIsNotWaitedFor(t *testing.T) {
	h := mainPCHousehold(t, func(string, string) (string, error) { return "", exit("255") })
	h.change(func() error {
		h.d.MainPCs = []*MainPC{{Name: "x", Key: "ssh-ed25519 AAAA", Leaving: true, Waiting: []string{"a"}}}
		return nil
	})
	if err := h.RemoveDevice(t.Context(), "a", true); err != nil || len(h.MainPCs()) != 0 {
		t.Errorf("%v %+v", err, h.MainPCs())
	}
}

// A damaged transfer changes nothing.
func TestUnpackDamaged(t *testing.T) {
	h := mainPCHousehold(t, nil)
	before, _ := os.ReadFile(h.Path)
	for _, b := range []string{"{", `{"data":{"children":[],"devices":[{"id":"c","ssh":true,"host":"c","admin":"boss","child_id":"no"}]}}`} {
		if _, err := h.unpack(t.Context(), []byte(b), sender, ""); err == nil {
			t.Error("accepted", b)
		}
	}
	if b, _ := os.ReadFile(h.Path); string(b) != string(before) || len(h.MainPCWork()) != 0 {
		t.Error("changed")
	}
}
