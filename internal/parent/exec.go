package parent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Stufe 2c: Anfragen gesperrter Programmstarts und Freigaben je Kind. Eine
// Freigabe gilt für genau diese Datei (Prüfsumme) auf allen PCs des Kindes.

// ExecRequest: ein gesperrter Start, zusammengefasst über alle PCs des Kindes.
type ExecRequest struct {
	protocol.Blocked
	ID      string   // kurze Kennung für Kommandozeile und Knöpfe
	Devices []string // auf welchen PCs versucht
}

// CanAllow: Lässt sich der Start freigeben? (Ohne Prüfsumme nicht.)
func (r ExecRequest) CanAllow() bool { return r.SHA256 != "" }

// ExecApproval: ein freigegebenes Programm.
type ExecApproval struct {
	ID, SHA256, Name string
}

// shortID: kurze, stabile Kennung einer Anfrage oder Freigabe.
func shortID(key string) string {
	if strings.HasPrefix(key, "pfad:") {
		s := sha256.Sum256([]byte(key))
		key = hex.EncodeToString(s[:])
	}
	return key[:min(8, len(key))]
}

// requests sammelt die offenen Anfragen aus dem letzten Stand der Geräte.
func (h *Household) requests(c *Child, devs []*Device) []ExecRequest {
	var out []ExecRequest
	for _, d := range devs {
		st := h.live[d.ID].status
		if st == nil {
			continue
		}
		for _, b := range st.Blocked {
			key := b.Key()
			if slices.Contains(c.Dismissed, key) || slices.Contains(c.Rules.AllowedExec, b.SHA256) {
				continue
			}
			i := slices.IndexFunc(out, func(r ExecRequest) bool { return r.Key() == key })
			if i < 0 {
				out = append(out, ExecRequest{Blocked: b, ID: shortID(key)})
				i = len(out) - 1
			} else {
				out[i].Count += b.Count
				if b.At.After(out[i].At) {
					out[i].At = b.At
				}
			}
			if !slices.Contains(out[i].Devices, d.Name) {
				out[i].Devices = append(out[i].Devices, d.Name)
			}
		}
	}
	slices.SortFunc(out, func(a, b ExecRequest) int { return b.At.Compare(a.At) })
	return out
}

func approvals(c *Child) []ExecApproval {
	var out []ExecApproval
	for _, sum := range c.Rules.AllowedExec {
		out = append(out, ExecApproval{ID: shortID(sum), SHA256: sum, Name: c.ExecNames[sum]})
	}
	return out
}

// findRequest sucht eine offene Anfrage des Kindes über ihre Kennung –
// unbekannt (z. B. frisch gestartete Kommandozeile), wird erst abgeglichen.
func (h *Household) findRequest(ctx context.Context, childID, id string) (ExecRequest, error) {
	r, err := h.findKnownRequest(childID, id)
	if errors.Is(err, errNoRequest) {
		h.SyncChild(ctx, childID) // nicht erreichbare Geräte: Fehler zeigt gleich die Suche
		r, err = h.findKnownRequest(childID, id)
	}
	return r, err
}

var errNoRequest = errors.New("keine offene Anfrage mit dieser Kennung")

// pick findet den Eintrag zu einer Kennung: die volle Prüfsumme bzw. der
// volle Schlüssel – oder ein Anfang davon, aber nur wenn er eindeutig ist
// (die kurze Kennung könnte zwei Dateien treffen).
func pick[T any](items []T, id string, keys func(T) []string, notFound error) (T, error) {
	id = strings.TrimSpace(id)
	for _, it := range items {
		if slices.Contains(keys(it), id) && len(id) > 8 { // voller Schlüssel (Pfade: Groß/klein zählt)
			return it, nil
		}
	}
	id = strings.ToLower(id) // Prüfsummen und Kennungen: hex, Groß/klein egal
	var hits []T
	for _, it := range items {
		if id != "" && slices.ContainsFunc(keys(it), func(k string) bool { return k != "" && strings.HasPrefix(k, id) }) {
			hits = append(hits, it)
		}
	}
	var zero T
	switch len(hits) {
	case 0:
		return zero, notFound
	case 1:
		return hits[0], nil
	}
	return zero, errors.New("Kennung nicht eindeutig – bitte die volle Prüfsumme angeben")
}

func (h *Household) findKnownRequest(childID, id string) (ExecRequest, error) {
	for _, v := range h.Children() {
		if v.ID != childID {
			continue
		}
		return pick(v.Requests, id, func(r ExecRequest) []string { return []string{r.Key(), r.ID, r.SHA256} }, errNoRequest)
	}
	return ExecRequest{}, ErrNotFound
}

// AllowExec gibt das Programm einer Anfrage frei (auf allen PCs des Kindes).
func (h *Household) AllowExec(ctx context.Context, childID, id string) error {
	r, err := h.findRequest(ctx, childID, id)
	if err != nil {
		return err
	}
	if !r.CanAllow() {
		return errors.New(r.Name + " lässt sich nicht freigeben (" + r.Reason + ")")
	}
	return h.withChild(ctx, childID, func(c *Child) {
		if !slices.Contains(c.Rules.AllowedExec, r.SHA256) {
			c.Rules.AllowedExec = append(c.Rules.AllowedExec, r.SHA256)
		}
		if c.ExecNames == nil {
			c.ExecNames = map[string]string{}
		}
		c.ExecNames[r.SHA256] = r.Name
	})
}

// DismissExec lehnt eine Anfrage ab: Das Programm bleibt gesperrt, die
// Anfrage verschwindet aus der Liste.
func (h *Household) DismissExec(ctx context.Context, childID, id string) error {
	r, err := h.findRequest(ctx, childID, id)
	if err != nil {
		return err
	}
	return h.change(func() error {
		c := h.child(childID)
		if c == nil {
			return ErrNotFound
		}
		if !slices.Contains(c.Dismissed, r.Key()) {
			c.Dismissed = append(c.Dismissed, r.Key())
		}
		if len(c.Dismissed) > 200 { // die ältesten vergessen
			c.Dismissed = slices.Delete(c.Dismissed, 0, len(c.Dismissed)-200)
		}
		return nil
	})
}

// RevokeExec nimmt eine Freigabe zurück (Kennung oder Prüfsumme).
func (h *Household) RevokeExec(ctx context.Context, childID, id string) error {
	var pickErr error
	err := h.withChild(ctx, childID, func(c *Child) {
		sum, err := pick(c.Rules.AllowedExec, id, func(s string) []string { return []string{s} },
			errors.New("keine Freigabe mit dieser Kennung"))
		if err != nil {
			pickErr = err
			return
		}
		c.Rules.AllowedExec = slices.DeleteFunc(c.Rules.AllowedExec, func(s string) bool { return s == sum })
		delete(c.ExecNames, sum)
	})
	return cmp.Or(err, pickErr)
}

// RequestAge: „vor 5 Min“, „heute 14:03“ usw. für Anzeigen.
func RequestAge(at, now time.Time) string {
	switch d := now.Sub(at); {
	case d < time.Minute:
		return "gerade eben"
	case d < time.Hour:
		return "vor " + strconv.Itoa(int(d.Minutes())) + " Min"
	case protocol.Day(at) == protocol.Day(now):
		return "heute " + at.Format("15:04")
	default:
		return at.Format("02.01. 15:04")
	}
}
