package parent

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/remote"
)

func snap(n int, t time.Time, tags ...string) remote.Snapshot {
	return remote.Snapshot{ID: fmt.Sprintf("%064x", n), Time: t, Tags: tags}
}

func TestExpired(t *testing.T) {
	now := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	own := func(s remote.Snapshot) time.Time { return s.Time }
	var list []remote.Snapshot
	for i := range 400 { // two a day, of the files and of the whole PC
		at := now.Add(-time.Duration(i) * 12 * time.Hour)
		list = append(list, snap(i, at), snap(1000+i, at, "hearthguard-system"))
	}
	list = append(list, snap(5000, now.AddDate(-1, 0, 0), "before the move"), snap(5001, now.AddDate(-1, 0, 0), "hearthguard-system", "old"))
	gone := map[string]bool{}
	for _, s := range expired(list, own, now, time.UTC) {
		gone[s.ID] = true
	}
	var files, whole []string
	for _, s := range list {
		if gone[s.ID] {
			continue
		}
		if s.Name() != "" {
			continue
		}
		if s.System() {
			whole = append(whole, s.Time.Format("0102-15"))
		} else {
			files = append(files, s.Time.Format("0102-15"))
		}
	}
	// 14 of the last 7 days, then the ends of the weeks before and of the months
	want := "1229-15 1229-03 1228-15 1228-03 1227-15 1227-03 1226-15 1226-03 1225-15 1225-03 1224-15 1224-03 1223-15 1223-03 1220-15 1213-15 1130-15 1031-15 0930-15 0831-15 0731-15"
	if got := strings.Join(files, " "); got != want {
		t.Error(got)
	}
	if strings.Join(whole, " ") != want {
		t.Error(whole)
	}
	if gone[snap(5000, now).ID] || gone[snap(5001, now).ID] {
		t.Error("those with a name stay")
	}
	// off for two years: the last ones stay
	if got := expired(list[:20], own, now.AddDate(2, 0, 0), time.UTC); len(got) == 0 || len(got) > 14 {
		t.Error(len(got))
	}
	if got := expired([]remote.Snapshot{snap(1, now.AddDate(-5, 0, 0))}, own, now, time.UTC); len(got) != 0 {
		t.Error("the only one must stay")
	}
}

// Malicious software on a PC adds backups with other dates: the real ones have to stay.
func TestExpiredForged(t *testing.T) {
	now := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	var list []remote.Snapshot
	for i := range 200 {
		list = append(list, snap(i, now.AddDate(0, 0, -7-i)))
	}
	var pc BackupPC
	pc.Looked = now.AddDate(0, 0, -7)
	pc.Arrived = BackupPC{}.arrivals(list, pc.Looked) // the first time
	drop := func(list []remote.Snapshot) map[string]bool {
		at := pc.arrivals(list, now)
		out := map[string]bool{}
		for _, s := range expired(list, func(s remote.Snapshot) time.Time { return at[s.ID] }, now, time.UTC) {
			out[s.ID] = true
		}
		return out
	}
	before := drop(list)
	months := 0
	forged := list
	for i := range 200 {
		forged = append(forged, snap(1000+i, now.AddDate(0, 0, -7-i).Add(time.Hour)), snap(2000+i, now.AddDate(0, 0, i)))
	}
	after := drop(forged)
	for _, s := range list {
		if !before[s.ID] && s.Time.Before(now.AddDate(0, 0, -40)) {
			months++
			if after[s.ID] {
				t.Error("pushed out:", s.Time)
			}
		}
	}
	if months < 4 {
		t.Error(months)
	}
}

func TestClean(t *testing.T) {
	const user = "hg"
	server := func(password string, status int) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if u, p, _ := r.BasicAuth(); u != user || !strings.Contains(password, "|"+p+"|") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Method != http.MethodDelete || !strings.HasPrefix(r.URL.Path, "/hg/hearthguard-check/") {
				t.Error(r.Method, r.URL)
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	good, appendOnly, open := server("|del|", 404), server("|del|pcs|", 403), server("|del|pcs|", 404)

	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	now := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("RESTIC_PASSWORD_FILE", "/none") // of somebody who uses restic, too
	script := `#!/bin/sh
[ "$1" != version ] || { echo restic 0.20.0; exit; }
echo "$RESTIC_REPOSITORY $RESTIC_PASSWORD$RESTIC_PASSWORD_FILE $*" >> ` + log + `
case $RESTIC_REPOSITORY in */new/) echo no >&2; exit 10 ;; esac
case $1 in
snapshots) cat ` + dir + `/list ;;
forget) [ ! -e ` + dir + `/locked ] || { echo "unable to create lock in backend: repository is already locked by $RESTIC_REPOSITORY" >&2; exit 11; } ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "restic"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := fmt.Sprintf("%064x", 7)
	list := `[{"id":"` + old + `","time":"2026-12-10T01:00:00Z"},{"id":"` + fmt.Sprintf("%064x", 8) + `","time":"2026-12-10T02:00:00Z"}]`
	if err := os.WriteFile(filepath.Join(dir, "list"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}

	h, _ := Open(filepath.Join(dir, "h.json"), time.UTC, noAgent{t})
	h.Now = func() time.Time { return now }
	ctx := t.Context()
	id, err := h.SaveBackupTarget(BackupTarget{Name: "nas", Address: appendOnly, User: user, Password: "pcs"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.change(func() error {
		h.backupTarget(id).PCs = map[string]BackupPC{"a": {Name: "a", Folder: "a", Key: "k"}, "n": {Name: "n", Folder: "new", Key: "k"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.CleanPlan(ctx, id); err != ErrNoCleanLogin {
		t.Error(err)
	}
	if h.SetClean(id, true) == nil {
		t.Error("switched on without a login")
	}
	for _, x := range [][2]string{{good, "wrong"}, {good, "pcs"}, {appendOnly, "del"}, {open, "del"}, {good, ""}, {"x", "del"}} {
		if h.SetCleanLogin(ctx, id, x[0], x[1]) == nil {
			t.Error("accepted:", x)
		}
	}
	if err := h.SetCleanLogin(ctx, id, good, "del"); err != nil {
		t.Fatal(err)
	}
	target := h.BackupTargets()[0]
	target.Password = "del"
	if _, err := h.SaveBackupTarget(target); err == nil {
		t.Error("the PCs must not get this password")
	}
	calls := func() string {
		b, _ := os.ReadFile(log)
		os.Remove(log)
		return string(b)
	}
	plan, err := h.CleanPlan(ctx, id)
	if err != nil || len(plan) != 1 || plan[0].All != 2 || len(plan[0].Drop) != 1 || plan[0].Drop[0].ID != old {
		t.Fatal(plan, err)
	}
	if c := calls(); strings.Contains(c, "forget") || !strings.Contains(c, "hg:del@") || strings.Contains(c, "/none") {
		t.Error(c)
	}
	h.CleanDue(ctx)
	if c := calls(); c != "" {
		t.Error("it is off:", c)
	}
	_ = h.SetClean(id, true)
	_ = os.WriteFile(filepath.Join(dir, "locked"), nil, 0o600)
	h.CleanDue(ctx)
	if x := h.BackupTargets()[0]; x.CleanError == "" || strings.Contains(x.CleanError, "del@") || !x.PCs["a"].Cleaned.IsZero() || x.PCs["n"].Cleaned.IsZero() {
		t.Error(x)
	}
	calls()
	h.CleanDue(ctx)
	if c := calls(); c != "" {
		t.Error("no pause:", c)
	}
	os.Remove(filepath.Join(dir, "locked"))
	now = now.Add(2 * time.Hour)
	f, err := h.holdBackups(syscall.LOCK_SH) // somebody brings something back
	if err != nil {
		t.Fatal(err)
	}
	h.CleanDue(ctx)
	if c := calls(); c != "" || h.Clean(ctx, id) != errBackupsBusy {
		t.Error("deleted while bringing back:", c)
	}
	f.Close()
	h.CleanDue(ctx)
	if c := calls(); strings.Count(c, "forget --retry-lock 5m -- "+old+"\n") != 1 || strings.Count(c, "prune --retry-lock 5m\n") != 1 || strings.Contains(c, "/new/") {
		t.Error(c)
	}
	if x := h.BackupTargets()[0]; x.CleanError != "" || !x.PCs["a"].Cleaned.Equal(now) {
		t.Error(x)
	}
	now = now.Add(6 * 24 * time.Hour)
	h.CleanDue(ctx)
	if c := calls(); c != "" {
		t.Error("too early:", c)
	}
	if strings.Contains(h.BackupTargets()[0].Recovery(), "del") {
		t.Error("the login for deleting is not needed there")
	}
}

func TestBackupGuard(t *testing.T) {
	status := http.StatusNotFound
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	defer s.Close()
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.UTC, noAgent{t})
	if _, err := h.SaveBackupTarget(BackupTarget{Name: "nas", Address: s.URL, User: "hg", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	h.Now = func() time.Time { return now }
	for _, x := range []struct {
		status int
		want   bool
	}{{404, true}, {401, true}, {403, false}, {500, false}, {200, true}} {
		status = x.status
		h.CheckBackupGuardDue(t.Context())
		if got := h.BackupTargets()[0].Unprotected; got != x.want {
			t.Errorf("%d: %v", x.status, got)
		}
		now = now.Add(25 * time.Hour)
	}
	unprotected := func() bool { h.CheckBackupGuardDue(t.Context()); return h.BackupTargets()[0].Unprotected }
	unprotected()
	status = 403
	if !unprotected() {
		t.Error("asked again at once")
	}
	now = now.Add(2 * time.Hour) // soon notices that it was put right
	if unprotected() {
		t.Error("not asked again")
	}
	status = 404
	now = now.Add(2 * time.Hour)
	if unprotected() {
		t.Error("asked again on the same day")
	}
	now = now.Add(25 * time.Hour)
	unprotected()
	x := h.BackupTargets()[0]
	x.Address = "http://127.0.0.1:1"
	if _, err := h.SaveBackupTarget(x); err != nil {
		t.Fatal(err)
	}
	if err := h.CheckBackupGuard(t.Context(), x.ID); err == nil || h.BackupTargets()[0].Unprotected {
		t.Error("another server:", err)
	}
}
