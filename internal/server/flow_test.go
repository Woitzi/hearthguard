package server

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/agent"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type fakeSys struct {
	clk                *clock    // Laufzeit seit Start folgt der Testuhr
	bootAt             time.Time // Start dieses „Systemlaufs“
	boot               string
	active             bool
	game               string
	logouts, poweroffs int
	locked             bool
	notes              []string
}

func (f *fakeSys) SessionActive(uint32) bool             { return f.active }
func (f *fakeSys) RunningGame(uint32, int) (string, int) { return f.game, 0 }
func (f *fakeSys) Notify(_ *user.User, title, _ string)  { f.notes = append(f.notes, title) }
func (f *fakeSys) Logout(string) error                   { f.logouts++; f.active = false; return nil }
func (f *fakeSys) SetLocked(_ string, l bool) error      { f.locked = l; return nil }
func (f *fakeSys) BootClock() (string, time.Duration)    { return f.boot, f.clk.Now().Sub(f.bootAt) }
func (f *fakeSys) Poweroff() error                       { f.poweroffs++; return nil }

func TestFullFlow(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(store, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: at("15:00")}
	srv.now = clk.Now
	srv.gameLookup = func(string) (string, error) { return "Testspiel", nil }
	created, err := srv.EnsurePassword()
	if err != nil || !created {
		t.Fatal("kein Startpasswort", err)
	}
	pwb, err := os.ReadFile(srv.InitialPasswordFile())
	if err != nil {
		t.Fatal(err)
	}
	pw := strings.TrimSpace(string(pwb))
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	host := strings.TrimPrefix(ts.URL, "http://")

	jar, _ := cookiejar.New(nil)
	web := &http.Client{Jar: jar}
	post := func(path string, form url.Values) int {
		req, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://"+host)
		resp, err := web.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	// Ohne Anmeldung landet man auf /login
	if post("/child", url.Values{"name": {"X"}, "limit": {"1"}}); len(store.d.Children) != 0 {
		t.Fatal("Kind ohne Anmeldung angelegt")
	}
	post("/login", url.Values{"password": {"falsch"}})
	if post("/child", url.Values{"name": {"X"}, "limit": {"1"}}); len(store.d.Children) != 0 {
		t.Fatal("falsches Passwort akzeptiert")
	}
	post("/login", url.Values{"password": {pw}})
	post("/child", url.Values{"name": {"Mia"}, "limit": {"10"}})
	if len(store.d.Children) != 1 {
		t.Fatal("Kind nicht angelegt")
	}
	child := store.d.Children[0]

	// Fremde Seite (CSRF) wird abgewiesen
	req, _ := http.NewRequest("POST", ts.URL+"/child/"+child.ID+"/bonus", strings.NewReader("minutes=600"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://boese.example")
	if resp, _ := web.Do(req); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("CSRF nicht abgewiesen: %d", resp.StatusCode)
	}

	post("/child/"+child.ID+"/pair", nil)
	if len(store.d.Pairings) != 1 {
		t.Fatal("kein Kopplungscode")
	}
	code := store.d.Pairings[0].Code

	me, _ := user.Current()
	ctx := context.Background()
	if _, err := agent.Pair(ctx, ts.URL, "FALSCH-00", me.Username); err == nil {
		t.Fatal("falscher Code akzeptiert")
	}
	cfg, err := agent.Pair(ctx, ts.URL, strings.ToLower(code), me.Username)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Pair(ctx, ts.URL, code, me.Username); err == nil {
		t.Fatal("Code zweimal nutzbar")
	}

	sys := &fakeSys{clk: clk, bootAt: clk.Now(), boot: "lauf1", active: true, game: "570"}
	var skew time.Duration // verstellte PC-Uhr
	a := &agent.Agent{Cfg: *cfg, StatePath: filepath.Join(t.TempDir(), "state.json"), Sys: sys,
		Interval: 15 * time.Second, Now: func() time.Time { return clk.Now().Add(skew) }}
	if err := a.Init(); err != nil {
		t.Fatal(err)
	}
	tick := func() { clk.Add(15 * time.Second); a.Tick(ctx) }

	tick()
	tick()
	day := clk.Now().Format(dayFmt)
	store.View(func(d *data) {
		c := d.child(child.ID) // frisch holen: fehlgeschlagene Updates ersetzen die Daten
		if got := c.Usage[day]; got != 30 {
			t.Errorf("Nutzung %d, erwartet 30", got)
		}
		if c.GameUsage[day]["570"] != 30 {
			t.Errorf("Spielzeit falsch: %v", c.GameUsage[day])
		}
	})

	// Dashboard zeigt Kind und Spielnamen (Name wird im Hintergrund geholt)
	time.Sleep(50 * time.Millisecond)
	resp, err := web.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	buf := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	resp.Body.Close()
	if page := sb.String(); !strings.Contains(page, "Mia") || !strings.Contains(page, "Testspiel") {
		t.Fatalf("Dashboard unvollständig:\n%s", page)
	}

	// Zeit aufgebraucht → Konto gesperrt + abgemeldet
	store.Update(func(d *data) error { d.child(child.ID).Usage[day] = 600; return nil })
	tick()
	if !sys.locked || sys.logouts != 1 {
		t.Fatalf("nicht gesperrt/abgemeldet: locked=%v logouts=%d", sys.locked, sys.logouts)
	}
	// Bonus → wieder frei
	post("/child/"+child.ID+"/bonus", url.Values{"minutes": {"15"}})
	tick()
	if sys.locked {
		t.Fatal("nach Bonus noch gesperrt")
	}

	// „Jetzt sperren“ von den Eltern: abmelden + Konto sperren (gegen Auto-Login)
	sys.active = true
	post("/child/"+child.ID+"/block", nil)
	tick()
	if sys.logouts != 2 || !sys.locked {
		t.Fatalf("Eltern-Sperre nicht ausgeführt: logouts=%d locked=%v", sys.logouts, sys.locked)
	}
	post("/child/"+child.ID+"/unblock", nil)
	tick()
	if sys.locked {
		t.Fatal("nach Freigabe noch gesperrt")
	}

	// Ausschalten sofort – nur einmal; die Bestätigung löscht den Termin auf dem Server
	devID := store.d.Devices[0].ID
	post("/device/"+devID+"/shutdown", url.Values{"minutes": {"0"}})
	tick()
	tick()
	if sys.poweroffs != 1 {
		t.Fatalf("Ausschalten %d-mal statt 1-mal", sys.poweroffs)
	}
	if store.d.device(devID).ShutdownAt != nil {
		t.Fatal("Server hat erledigten Ausschalt-Termin nicht gelöscht")
	}

	// Sperrzeit einstellen, Agent holt sie ab
	post("/child/"+child.ID+"/settings", url.Values{"name": {"Mia"}, "limit": {"10"}, "from": {"08:00"}, "until": {"20:00"}})
	// Ausschalt-Timer für 19:00 – das Kind macht den PC vorher selbst aus
	post("/device/"+devID+"/shutdown", url.Values{"minutes": {strconv.Itoa(int(at("19:00").Sub(clk.Now()).Minutes()))}})
	tick()
	day = clk.Now().Format(dayFmt)

	// Haupt-PC aus: Zeit wird pro Tag lokal gesammelt
	sys.active = true
	before := a.RemainingNow()
	ts.Close()
	tick()
	tick()
	if got := a.RemainingNow(); got != before-30 {
		t.Fatalf("offline: Rest %d, erwartet %d", got, before-30)
	}
	if p := a.Unsent(day); p != 30 {
		t.Fatalf("offline: %d s gesammelt, erwartet 30", p)
	}

	// Kind stellt die PC-Uhr einen Tag vor – im selben Systemlauf ohne Wirkung
	skew = 24 * time.Hour
	tick()
	if a.Unsent(day) != 45 {
		t.Fatalf("Uhr vorgestellt: Zeit dem falschen Tag angerechnet (%d)", a.Unsent(day))
	}
	skew = 0

	// Haupt-PC aus und es wird 20 Uhr → Sperrzeit greift trotzdem
	sys.active = false
	clk.Add(at("20:01").Sub(clk.Now()))
	sys.poweroffs = 0
	tick()
	if !sys.locked {
		t.Fatal("offline: Sperrzeit nicht durchgesetzt")
	}
	// Nächster Morgen 6:30 (vor dem Fenster), Server immer noch aus
	clk.Add(at("06:30").AddDate(0, 0, 1).Sub(clk.Now()))
	tick()
	if !sys.locked {
		t.Fatal("offline: vor 8 Uhr nicht gesperrt")
	}
	if sys.poweroffs != 0 {
		t.Fatal("verfallener Ausschalt-Termin von gestern hat den PC ausgeschaltet")
	}
	// 8:30: Fenster offen → frei, mit Limit ohne gestrigen Bonus (10 Min)
	clk.Add(2 * time.Hour)
	tick()
	if sys.locked {
		t.Fatal("offline: um 8:30 noch gesperrt")
	}
	if got := a.RemainingNow(); got != 600 {
		t.Fatalf("offline neuer Tag: Rest %d, erwartet 600 (Limit ohne Bonus)", got)
	}
}

func TestReportRejectsBadToken(t *testing.T) {
	store, _ := OpenStore(t.TempDir())
	srv, _ := New(store, time.Local)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/report", strings.NewReader(`{}`))
	req.Header.Set("X-Device-ID", "gibtsnicht")
	req.Header.Set("Authorization", "Bearer x")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Status %d", resp.StatusCode)
	}
}

func TestLoginLockoutPerIP(t *testing.T) {
	s := newSessions()
	for range maxFailures {
		if !s.beginAttempt("10.0.0.5") {
			t.Fatal("zu früh gesperrt")
		}
	}
	if s.beginAttempt("10.0.0.5") {
		t.Fatal("nach 5 Fehlversuchen nicht gesperrt")
	}
	if !s.beginAttempt("10.0.0.9") {
		t.Fatal("andere Adresse mitgesperrt")
	}
	s.succeeded("10.0.0.9")
	if len(s.byIP) != 1 {
		t.Fatal("erfolgreiche Anmeldung nicht zurückgesetzt")
	}
}

func TestStoreSingleUserAndRollback(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir); err != ErrInUse {
		t.Fatalf("zweiter Prozess nicht abgewiesen: %v", err)
	}
	if err := st.Update(func(d *data) error { d.Children = append(d.Children, &Child{ID: "a"}); return nil }); err != nil {
		t.Fatal(err)
	}
	// Speichern schlägt fehl (Ordner schreibgeschützt) → Änderung wird zurückgenommen
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	if err := st.Update(func(d *data) error { d.Children = append(d.Children, &Child{ID: "b"}); return nil }); err == nil {
		t.Skip("Ordner trotz 0500 beschreibbar (root?)")
	}
	if len(st.d.Children) != 1 {
		t.Fatalf("keine Rücknahme: %d Kinder", len(st.d.Children))
	}
}

func TestDuplicateReportCountsOnce(t *testing.T) {
	store, _ := OpenStore(t.TempDir())
	srv, _ := New(store, time.Local)
	clk := &clock{t: at("15:00")}
	srv.now = clk.Now
	day := clk.Now().Format(dayFmt)
	store.Update(func(d *data) error {
		c := &Child{ID: "k", Name: "Mia", LimitMin: 60}
		c.ensureMaps()
		d.Children = append(d.Children, c)
		d.Devices = append(d.Devices, &Device{ID: "g", ChildID: "k", TokenHash: hashToken("tok"), Applied: map[string]int{}})
		return nil
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	send := func(total int) {
		body := `{"totals":{"` + day + `":` + strconv.Itoa(total) + `}}`
		req, _ := http.NewRequest("POST", ts.URL+"/api/v1/report", strings.NewReader(body))
		req.Header.Set("X-Device-ID", "g")
		req.Header.Set("Authorization", "Bearer tok")
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatal("Bericht fehlgeschlagen", err)
		}
		resp.Body.Close()
	}
	send(900)
	send(900) // Antwort ging verloren, Agent sendet nochmal
	send(960)
	if got := store.d.child("k").Usage[day]; got != 960 {
		t.Fatalf("Nutzung %d, erwartet 960", got)
	}
	send(30) // Agent hat neu angefangen (Zustand verloren)
	if got := store.d.child("k").Usage[day]; got != 990 {
		t.Fatalf("nach Neustart des Agenten: %d, erwartet 990", got)
	}
}
