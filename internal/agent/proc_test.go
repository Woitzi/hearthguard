package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSteamAppID(t *testing.T) {
	cases := map[string]string{
		"reaper\x00SteamLaunch\x00AppId=570\x00--\x00/x/game\x00": "570",
		"reaper\x00SteamLaunch\x00AppId=0\x00--\x00":              "",
		"reaper\x00--\x00SteamLaunch\x00AppId=570\x00":            "", // nach -- zählt nicht
		"game\x00AppId=570\x00":                                   "", // ohne SteamLaunch
		"reaper\x00SteamLaunch\x00AppId=abc\x00":                  "",
		"":                                                        "",
	}
	for in, want := range cases {
		if got := steamAppID([]byte(in)); got != want {
			t.Errorf("%q: got %q, want %q", strings.ReplaceAll(in, "\x00", " "), got, want)
		}
	}
}

func TestRunningSteamGame(t *testing.T) {
	root := t.TempDir()
	write := func(pid, cmd string) {
		os.MkdirAll(filepath.Join(root, pid), 0o755)
		os.WriteFile(filepath.Join(root, pid, "cmdline"), []byte(cmd), 0o644)
	}
	write("100", "bash\x00")
	write("self", "reaper\x00SteamLaunch\x00AppId=999\x00") // kein Prozessordner
	write("200", "reaper\x00SteamLaunch\x00AppId=1091500\x00--\x00x\x00")
	uid := uint32(os.Getuid())
	if got, pid := RunningSteamGame(root, uid, 0); got != "1091500" || pid != 200 {
		t.Fatalf("got %q/%d", got, pid)
	}
	if got, _ := RunningSteamGame(root, uid+1, 0); got != "" {
		t.Fatalf("fremder Benutzer: got %q", got)
	}
	// Merk-Prozess läuft noch → direkt gefunden; beendet → volle Suche
	if got, pid := RunningSteamGame(root, uid, 200); got != "1091500" || pid != 200 {
		t.Fatalf("mit Hinweis: %q/%d", got, pid)
	}
	if got, pid := RunningSteamGame(root, uid, 999); got != "1091500" || pid != 200 {
		t.Fatalf("veralteter Hinweis: %q/%d", got, pid)
	}
}

func TestSaveOnlyOncePerMinuteForCounters(t *testing.T) {
	a := &Agent{StatePath: t.TempDir() + "/state.json"}
	a.st.Totals, a.st.Acked = map[string]int{}, map[string]int{}
	start := time.Now()
	a.save(start)
	first := a.savedAt
	for i := 1; i <= 3; i++ { // drei Berichte: Zähler und Uhr-Anker ändern sich
		a.st.Totals["2026-12-26"] += 15
		a.st.SyncTime = start.Add(time.Duration(i) * 15 * time.Second)
		a.st.ClockOffset = time.Duration(i) * time.Second
		a.save(start.Add(time.Duration(i) * 15 * time.Second))
	}
	if a.savedAt != first {
		t.Fatal("reine Zähleränderung sofort geschrieben")
	}
	a.st.Locked = true // wichtige Änderung → sofort
	a.save(start.Add(50 * time.Second))
	if a.savedAt == first {
		t.Fatal("Sperre nicht sofort geschrieben")
	}
}
