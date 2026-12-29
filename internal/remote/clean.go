package remote

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Deleting old backups. This happens on this PC, not on the managed ones: they do not get
// the login for it.

// ErrNoBackups: the PC has never saved anything there.
var ErrNoBackups = errors.New("no backups")

// before 0.16, restic does not wait for a backup that is running
const localRestic = `umask 077
dir=$1; shift
restic=$(command -v restic) && v=$("$restic" version 2>/dev/null | sed -nE 's/^restic 0\.([0-9]+).*/\1/p; s/^restic [1-9].*/99/p') && [ "${v:-0}" -ge 16 ] || restic=$dir/restic
` + fetchTool + `if ! [ -x "$restic" ]; then
` + fetchRestic + `  [ $? = 0 ] && [ -s "$tmp/p" ] && mkdir -p "$dir" && chmod 700 "$tmp/p" && mv "$tmp/p" "$restic"; r=$?
  rm -rf "$tmp"; [ $r = 0 ] || { echo @no-restic >&2; exit 1; }
fi
rs() { "$restic" "$@"; }
` + unlockOld + `[ "$1" != unlock ] || { unlock_old; exit; }
exec "$restic" "$@"`

// Restic is the one on this PC.
type Restic struct {
	Dir  string   // for the program and what it remembers
	Hold *os.File // may be nil; stays open until restic has ended, even if this program ends first
}

const localWait = 90 * time.Second // for an answer; restic itself keeps trying much longer

// quick is for what takes only seconds.
func (r Repo) quick(ctx context.Context, rs Restic, args ...string) (string, error) {
	// this may have to download it first
	if _, err := r.Local(ctx, rs, "version"); err != nil {
		return "", err
	}
	short, cancel := context.WithTimeout(ctx, localWait)
	defer cancel()
	out, err := r.Local(short, rs, args...)
	if err != nil && short.Err() != nil && ctx.Err() == nil {
		err = errors.New(plainError("@timeout"))
	}
	return out, err
}

// Local runs restic on this PC for a repository on a rest-server.
func (r Repo) Local(ctx context.Context, rs Restic, args ...string) (string, error) {
	if r.Kind != KindREST {
		return "", errors.New("only for a rest-server")
	}
	if _, err := r.settings(); err != nil {
		return "", err
	}
	c := exec.CommandContext(ctx, "sh", append([]string{"-c", localRestic, "sh", rs.Dir}, args...)...)
	c.Env = append(slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "RESTIC_") }),
		"RESTIC_REPOSITORY="+r.login(), "RESTIC_PASSWORD="+r.Key, "RESTIC_CACHE_DIR="+rs.Dir+"/cache")
	if rs.Hold != nil {
		c.ExtraFiles = []*os.File{rs.Hold}
	}
	// It must not be torn off in the middle, that would leave a lock on the backups: when
	// this program ends, it goes on, therefore files instead of pipes. SIGINT ends it cleanly.
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Cancel = func() error { return c.Process.Signal(os.Interrupt) }
	c.WaitDelay = time.Minute
	var files [2]*os.File
	for i := range files {
		f, err := os.CreateTemp("", "hearthguard-restic-")
		if err != nil {
			return "", err
		}
		defer f.Close()
		os.Remove(f.Name())
		files[i] = f
	}
	c.Stdout, c.Stderr = files[0], files[1]
	err := c.Run()
	read := func(f *os.File) string {
		st, statErr := f.Stat()
		if statErr != nil {
			return ""
		}
		b := make([]byte, st.Size())
		n, _ := f.ReadAt(b, 0)
		return strings.TrimSpace(string(b[:n]))
	}
	if err == nil {
		return read(files[0]), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	why := read(files[1])
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 10 || strings.Contains(why, "Is there a repository at the following location?") {
		return "", ErrNoBackups
	}
	why = strings.ReplaceAll(why, r.login(), r.Location()) // no password on the screen
	return "", errors.New(plainError(cmp.Or(why, err.Error())))
}

// LocalSnapshots lists the backups like Snapshots, but from this PC.
func (r Repo) LocalSnapshots(ctx context.Context, rs Restic) ([]Snapshot, error) {
	out, err := r.quick(ctx, rs, "snapshots", "--no-lock", "--json")
	if err != nil {
		return nil, err
	}
	return parseSnapshots(out)
}

// Forget deletes these backups and what only they contain.
func (r Repo) Forget(ctx context.Context, rs Restic, list []Snapshot) error {
	// A lock that somebody left behind, e.g. by a power cut, would also stop the backups of
	// the PC.
	if _, err := r.quick(ctx, rs, "unlock"); err != nil {
		return err
	}
	args := []string{"forget", "--retry-lock", "5m", "--"}
	for _, s := range list {
		if !snapshotID.MatchString(s.ID) {
			return errors.New("invalid backup")
		}
		args = append(args, s.ID)
	}
	if len(list) > 0 {
		if _, err := r.Local(ctx, rs, args...); err != nil {
			return err
		}
	}
	// also without any: the last time may have ended before this
	_, err := r.Local(ctx, rs, "prune", "--retry-lock", "5m")
	return err
}

func parseSnapshots(out string) ([]Snapshot, error) {
	var list []Snapshot
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b Snapshot) int { return b.Time.Compare(a.Time) })
	return list, nil
}
