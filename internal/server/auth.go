package server

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pbkdfIter    = 210_000 // OWASP-Empfehlung für PBKDF2-HMAC-SHA512
	sessionTTL   = 12 * time.Hour
	sessionName  = "hg_session"
	maxFailures  = 5
	lockDuration = 5 * time.Minute
)

// randomToken: n zufällige Bytes, URL-sicher kodiert. rand.Read bricht bei
// fehlendem Zufall selbst ab (Go ≥ 1.24) – daher keine Fehlerbehandlung.
func randomToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashPassword liefert „pbkdf2-sha512$iter$salt$hash“.
func HashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha512.New, pw, salt, pbkdfIter, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha512$%d$%s$%s", pbkdfIter, hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

func checkPassword(stored, pw string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha512" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 {
		return false
	}
	salt, err1 := hex.DecodeString(parts[2])
	want, err2 := hex.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha512.New, pw, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// hashToken: Geräte-Tokens (32 Zufallsbytes) werden nur als SHA-256 gespeichert.
func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

type attempts struct {
	failures int
	until    time.Time // gesperrt bis
}

// sessions verwaltet Eltern-Anmeldungen im Speicher (Neustart = neu anmelden)
// und bremst Passwort-Raten pro Adresse: Ein Kind im selben Netz soll die
// Eltern nicht durch absichtliche Fehlversuche aussperren können.
type sessions struct {
	mu      sync.Mutex
	byToken map[string]time.Time
	byIP    map[string]*attempts
}

func newSessions() *sessions {
	return &sessions{byToken: map[string]time.Time{}, byIP: map[string]*attempts{}}
}

// clientIP: Adresse des Browsers (ohne Port). Kommt die Anfrage von einem
// Reverse-Proxy auf demselben Rechner (z. B. Caddy), zählt die Adresse, die der
// Proxy als letzte in X-Forwarded-For eingetragen hat – sonst teilten sich alle
// Browser die Proxy-Adresse und ein Kind könnte die Eltern aussperren.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	return host
}

func (s *sessions) create() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for t, exp := range s.byToken {
		if now.After(exp) {
			delete(s.byToken, t)
		}
	}
	t := randomToken(32)
	s.byToken[t] = now.Add(sessionTTL)
	return t
}

func (s *sessions) valid(t string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.byToken[t]
	return ok && time.Now().Before(exp)
}

func (s *sessions) drop(t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byToken, t)
}

func (s *sessions) dropAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.byToken)
}

// beginAttempt zählt einen Versuch vorab als Fehlversuch (so können parallele
// Anfragen die Grenze nicht umgehen) und meldet, ob überhaupt geprüft werden darf.
// Nach 5 Fehlversuchen ist die Adresse 5 Minuten gesperrt.
func (s *sessions) beginAttempt(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	a := s.byIP[ip]
	if a == nil {
		a = &attempts{}
		s.byIP[ip] = a
	}
	if now.Before(a.until) {
		return false
	}
	a.failures++
	if a.failures >= maxFailures {
		a.failures = 0
		a.until = now.Add(lockDuration)
	}
	return true
}

// succeeded nimmt den vorab gezählten Fehlversuch zurück.
func (s *sessions) succeeded(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byIP, ip)
}

func (srv *Server) loggedIn(r *http.Request) bool {
	c, err := r.Cookie(sessionName)
	return err == nil && srv.sessions.valid(c.Value)
}
