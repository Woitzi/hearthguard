package parent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/fsutil"
)

// Mehrere Eltern-Programme gleichzeitig (Qt-App im Hintergrund, Befehl im
// Terminal) teilen sich household.json. Jede Änderung läuft deshalb so ab:
// Datei sperren (flock), frisch einlesen, ändern, speichern, entsperren –
// so überschreibt keiner die Änderungen des anderen. Lesen geht ohne Sperre:
// die Datei wird immer als Ganzes ersetzt (rename).

// change ändert unter Sperre und speichert. fn prüft zuerst und ändert erst,
// wenn alles passt (gibt also nur vor einer Änderung einen Fehler zurück).
func (h *Household) change(fn func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	unlock, err := lockFile(h.Path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	if err := h.load(); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	if err := fsutil.WriteJSON(h.Path, &h.d); err != nil {
		return err
	}
	h.loadedMod = modTime(h.Path)
	return nil
}

// refresh liest die Datei neu, wenn ein anderes Programm sie geändert hat.
// Aufruf mit h.mu gesperrt.
func (h *Household) refresh() {
	if !modTime(h.Path).Equal(h.loadedMod) {
		if err := h.load(); err != nil {
			fmt.Fprintln(os.Stderr, "Haushalt neu lesen:", err)
		}
	}
}

// load liest household.json (fehlt sie: leerer Haushalt).
func (h *Household) load() error {
	var d data
	mod := modTime(h.Path)
	if err := fsutil.ReadJSON(h.Path, &d); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if d.GameNames == nil {
		d.GameNames = map[string]string{}
	}
	for _, c := range d.Children {
		if c.Bonus == nil {
			c.Bonus = map[string]int{}
		}
	}
	for _, dev := range d.Devices {
		if dev.Totals == nil {
			dev.Totals = map[string]int{}
		}
		if dev.Games == nil {
			dev.Games = map[string]map[string]int{}
		}
	}
	h.d, h.loadedMod = d, mod
	return nil
}

func modTime(path string) time.Time {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// lockFile sperrt exklusiv (wartet, bis ein anderes Programm fertig ist).
func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { // Ordner fehlt beim allerersten Mal
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return nil, err
			}
			f, err = os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil // Schließen gibt die Sperre frei
}

// nextSeq: fortlaufende Befehlsnummer (steigt immer; nach Verlust der Datei
// geht es mit der Uhrzeit in Millisekunden weiter, also höher als vorher).
func (h *Household) nextSeq(now time.Time) int64 {
	h.d.Seq = max(h.d.Seq+1, now.UnixMilli())
	return h.d.Seq
}
