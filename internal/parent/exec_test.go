package parent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
	"github.com/Woitzi/hearthguard/internal/agent/agenttest"
	"github.com/Woitzi/hearthguard/internal/protocol"
)

func TestExecRequests(t *testing.T) {
	ctx := context.Background()
	clk := agenttest.NewClock(at("15:00"))
	a1, _ := newAgent(t, "geraet-a", clk)
	h, err := Open(filepath.Join(t.TempDir(), "household.json"), time.Local,
		newNet(t, map[string]*agent.Agent{"pc-a": a1}))
	if err != nil {
		t.Fatal(err)
	}
	h.Now = clk.Now
	mia, _ := h.AddChild("Mia", 60)
	if err := h.AddDevice(ctx, "pc-a", mia); err != nil {
		t.Fatal(err)
	}
	sum := strings.Repeat("ab", 32)
	a1.ExecPolicy().Report(protocol.Blocked{SHA256: sum, Name: "Spiel.AppImage", Path: "/home/mia/Spiel.AppImage", Reason: "x", At: clk.Now(), Count: 1})
	a1.ExecPolicy().Report(protocol.Blocked{Name: "fuse", Path: "/tmp/fuse/x", Reason: "y", At: clk.Now(), Count: 1})
	a1.ExecPolicy().Report(protocol.Blocked{SHA256: sum, Name: "Spiel.AppImage", Path: "/home/mia/Spiel.AppImage", Reason: "x", At: clk.Now(), Count: 1})
	h.SyncAll(ctx)
	reqs := h.Children()[0].Requests
	if len(reqs) != 2 || reqs[0].Count+reqs[1].Count != 3 {
		t.Fatalf("Anfragen: %+v", reqs)
	}
	var app, fuse ExecRequest
	for _, r := range reqs {
		if r.CanAllow() {
			app = r
		} else {
			fuse = r
		}
	}
	if app.ID != "abababab" || app.Devices[0] != h.Children()[0].Devices[0].Name {
		t.Fatalf("Anfrage: %+v", app)
	}
	if err := h.AllowExec(ctx, mia, fuse.ID); err == nil {
		t.Fatal("Anfrage ohne Prüfsumme freigegeben")
	}
	if err := h.AllowExec(ctx, mia, app.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.SetRules(ctx, mia, 90, "", ""); err != nil {
		t.Fatal(err)
	}
	v := h.Children()[0]
	if len(v.Approvals) != 1 || v.Approvals[0].Name != "Spiel.AppImage" || len(v.Requests) != 1 {
		t.Fatalf("nach Freigabe (und Regeländerung): %+v / %+v", v.Approvals, v.Requests)
	}
	if err := h.DismissExec(ctx, mia, fuse.ID); err != nil {
		t.Fatal(err)
	}
	if v := h.Children()[0]; len(v.Requests) != 0 {
		t.Fatalf("abgelehnte Anfrage noch da: %+v", v.Requests)
	}
	if err := h.RevokeExec(ctx, mia, app.ID); err != nil {
		t.Fatal(err)
	}
	if v := h.Children()[0]; len(v.Approvals) != 0 || len(v.Rules.AllowedExec) != 0 {
		t.Fatal("Freigabe nicht entzogen")
	}
	if err := h.RevokeExec(ctx, mia, "gibtsnicht"); err == nil {
		t.Fatal("unbekannte Freigabe ohne Fehler")
	}
}

func TestPick(t *testing.T) {
	items := []string{"abcd1111ffff", "abcd2222ffff", "beef3333ffff"}
	keys := func(s string) []string { return []string{s} }
	nf := errors.New("nicht da")
	if s, err := pick(items, "BEEF", keys, nf); err != nil || s != "beef3333ffff" {
		t.Fatalf("eindeutiger Anfang: %q %v", s, err)
	}
	if _, err := pick(items, "abcd", keys, nf); err == nil || err == nf {
		t.Fatalf("mehrdeutig nicht erkannt: %v", err)
	}
	if s, err := pick(items, "abcd2222ffff", keys, nf); err != nil || s != "abcd2222ffff" {
		t.Fatalf("voller Schlüssel: %q %v", s, err)
	}
	if s, err := pick([]string{"pfad:/var/home/Kind/Spiel"}, "pfad:/var/home/Kind/Spiel", keys, nf); err != nil || s == "" {
		t.Fatalf("Pfad mit Großbuchstaben: %v", err)
	}
	if _, err := pick(items, "", keys, nf); err != nf {
		t.Fatalf("leer: %v", err)
	}
}
