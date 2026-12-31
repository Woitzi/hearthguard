// Package pair introduces two PCs to each other with a short code: the PC to be managed
// shows it, on the main PC somebody types it in. After that everything is plain SSH with
// keys; nothing of this package keeps running.
//
// The two talk over TLS 1.3 with throwaway certificates, which nobody can check on their
// own. The code does that: each side proves that it knows the code AND sits at the other
// end of this very connection. The proof is PBKDF2 over the code, salted with a value that
// TLS derives from the connection (channel binding, "tls-exporter" in RFC 9266). Somebody
// in between has two connections with two different values, so a proof passed on is worthless.
//
// The code has 40 bits, is valid once, for a few minutes and for a few attempts. Somebody
// in between who gets hold of a proof would have to try the codes at 600,000 rounds each
// within that time; afterwards it is of no use. Pairing transfers nothing secret, only public
// keys and the name of the account; for more, see takeover.go. The idea comes from FamilyTux by mordu646 (GPL-3.0).
package pair

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

const (
	// Port on which a PC that shows a code listens, only while it does.
	Port = 47148
	// Validity of a code; it ends earlier when it was used or Attempts are used up.
	Validity = 10 * time.Minute
	Attempts = 5

	alphabet   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // without I, O, 0 and 1: 32 characters, 5 bits each
	codeLength = 8
	rounds     = 600_000
	protocolV1 = "hearthguard-pair/1"
	patience   = 10 * time.Second // for the handshake and for a message
	maxMessage = 32 << 10
	maxClients = 16
)

var (
	ErrCode     = errors.New(i18n.T("That code is not right. Please have another look at the other PC."))
	ErrOver     = errors.New(i18n.T("That code is not valid any more. Please have the other PC show a new one."))
	ErrSetup    = errors.New(i18n.T("The other PC could not set up the access. It says why."))
	ErrStranger = errors.New(i18n.T("The other PC could not prove that it knows the code. Nothing was changed here."))
	ErrAnswer   = errors.New(i18n.T("The other PC did not answer properly."))
	ErrSilent   = errors.New(i18n.T("The other PC does not answer. Is it still showing the code, and are both in the same network?"))
	// for the PC that shows the code
	ErrExpired  = errors.New(i18n.T("Nobody entered the code in time. Nothing was changed on this PC."))
	ErrAttempts = errors.New(i18n.T("A wrong code was entered too often. Nothing was changed on this PC."))
)

// request: from the main PC.
type request struct {
	Proof []byte `json:"proof"`
	Key   string `json:"key"`  // public SSH key: type and data
	Name  string `json:"name"` // shown on the managed PC
	// only in takeover.go
	Device string `json:"device,omitempty"`
	Format int    `json:"format,omitempty"`
}

// Answer of the managed PC.
type Answer struct {
	Error    string   `json:"error,omitempty"` // "code", "over", "setup"
	Proof    []byte   `json:"proof,omitempty"`
	Hostname string   `json:"hostname,omitempty"`
	Account  string   `json:"account,omitempty"`   // admin account that accepts the key now
	HostKeys []string `json:"host_keys,omitempty"` // of its SSH server
	Address  string   `json:"-"`                   // from which it answered
}

var (
	keyPattern     = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)|sk-(ssh-ed25519|ecdsa-sha2-nistp256)@openssh\.com) [A-Za-z0-9+/]+={0,2}$`)
	hostKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9@.-]* [A-Za-z0-9+/]+={0,2}$`) // any type, OpenSSH keeps adding some
	accountPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*\$?$`)
)

// IsHostKey: type and data of a public SSH host key, nothing else.
func IsHostKey(s string) bool { return hostKeyPattern.MatchString(s) }

func newCode() string {
	b := make([]byte, codeLength)
	rand.Read(b) // never fails
	for i := range b {
		b[i] = alphabet[b[i]%32] // 256 is a multiple of 32: all characters are equally likely
	}
	return string(b)
}

// Pretty is the code as it is shown: ABCD-EFGH.
func Pretty(code string) string { return code[:codeLength/2] + "-" + code[codeLength/2:] }

// ParseCode reads a code the way people type it; false = it cannot be one.
func ParseCode(s string) (string, bool) {
	s = strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) { // dashes of any length
			return -1
		}
		return r
	}, s))
	if len(s) != codeLength || strings.Trim(s, alphabet) != "" {
		return "", false
	}
	return s, true
}

// proofs of both sides for one connection. They are two halves of one PBKDF2 block, so
// knowing one says nothing about the other.
func proofs(c *tls.Conn, code string) (mainPC, managed []byte, err error) {
	st := c.ConnectionState()
	salt, err := st.ExportKeyingMaterial("EXPORTER-hearthguard-pair", nil, 32)
	if err != nil {
		return nil, nil, err
	}
	k, err := pbkdf2.Key(sha512.New, code, salt, rounds, 64)
	if err != nil {
		return nil, nil, err
	}
	return k[:32], k[32:], nil
}

func serverConfig(protocol string) (*tls.Config, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	t := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{protocol}, SessionTicketsDisabled: true,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, nil
}

// clientConfig: the certificate says nothing, the proofs do (see above).
func clientConfig(protocol string) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{protocol}, InsecureSkipVerify: true}
}

func send(c net.Conn, v any) error { return sendWithin(c, v, patience) }

func sendWithin(c net.Conn, v any, limit time.Duration) error {
	c.SetWriteDeadline(time.Now().Add(limit))
	return json.NewEncoder(c).Encode(v)
}

func receive(c net.Conn, v any, wait time.Duration) error { return receiveUpTo(c, v, wait, maxMessage) }

func receiveUpTo(c net.Conn, v any, wait time.Duration, size int64) error {
	c.SetReadDeadline(time.Now().Add(wait))
	return json.NewDecoder(io.LimitReader(c, size)).Decode(v)
}

// cleanText keeps names from the network harmless and short.
func cleanText(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 64 {
		s = string(r[:64])
	}
	return s
}

// ── The managed PC ──

// offer waits for the main PC until ctx ends, the code was used or was wrong too often.
type offer struct {
	code  string
	setup func(key string) (Answer, error) // stores the key
	// another protocol than protocolV1: goes on after the main PC proved that it knows the
	// code. req.Proof is the one of this PC then.
	protocol string
	proceed  func(c *tls.Conn, req *request) *outcome

	mu   sync.Mutex
	left int
}

type outcome struct {
	name string
	err  error
}

// serve returns the name of the main PC that is connected now.
func (o *offer) serve(ctx context.Context, l net.Listener) (string, error) {
	conf, err := serverConfig(cmp.Or(o.protocol, protocolV1))
	if err != nil {
		return "", err
	}
	defer l.Close()
	defer context.AfterFunc(ctx, func() { l.Close() })()
	o.left = Attempts
	done, slots := make(chan outcome, 1), make(chan struct{}, maxClients)
	go func() {
		for {
			slots <- struct{}{}
			c, err := l.Accept()
			if err != nil {
				if ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
					select { // e.g. too many open files: say so instead of waiting in vain
					case done <- outcome{err: err}:
					default:
					}
				}
				return
			}
			go func() {
				defer func() { <-slots }()
				defer c.Close()
				if r := o.talk(tls.Server(c, conf)); r != nil {
					done <- *r // only once: the code is used up
				}
			}()
		}
	}()
	select {
	case r := <-done:
		return r.name, r.err
	case <-ctx.Done():
	}
	// Somebody may have entered the code at the last moment: then wait for the result.
	o.mu.Lock()
	used := o.left < 0
	if !used {
		o.left = 0
	}
	o.mu.Unlock()
	if used {
		r := <-done
		return r.name, r.err
	}
	return "", ctx.Err()
}

// talk with one client; a result ends the offer.
func (o *offer) talk(c *tls.Conn) *outcome {
	c.SetDeadline(time.Now().Add(patience))
	if c.Handshake() != nil || c.ConnectionState().NegotiatedProtocol != cmp.Or(o.protocol, protocolV1) {
		return nil
	}
	var req request
	if receive(c, &req, patience) != nil { // nonsense from outside or just a search; the code stays valid
		return nil
	}
	refusal, last := o.check(c, &req)
	if refusal != "" {
		send(c, Answer{Error: refusal})
		if last {
			return &outcome{err: ErrAttempts}
		}
		return nil
	}
	if o.proceed != nil {
		return o.proceed(c, &req)
	}
	name := cleanText(req.Name)
	if !keyPattern.MatchString(req.Key) {
		send(c, Answer{Error: "setup"})
		return &outcome{err: ErrAnswer}
	}
	ans, err := o.setup(req.Key)
	if err != nil {
		send(c, Answer{Error: "setup"})
		return &outcome{err: err}
	}
	ans.Proof = req.Proof // replaced by check with the proof of this PC
	send(c, ans)          // if this fails the main PC says so; the access exists nevertheless
	c.CloseWrite()
	return &outcome{name: name}
}

// check compares the proof of the main PC and replaces it with the one of this PC. last =
// this was the last attempt. One at a time, so that nobody gets more attempts in parallel.
func (o *offer) check(c *tls.Conn, req *request) (refusal string, last bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.left <= 0 {
		return "over", false
	}
	o.left--
	want, own, err := proofs(c, o.code)
	if err != nil || subtle.ConstantTimeCompare(want, req.Proof) != 1 {
		return "code", o.left == 0
	}
	o.left = -1 // valid only once
	req.Proof = own
	return "", false
}

// ── The main PC ──

// Connect gives this PC's public key to the PC at the address, which shows the code. The
// answer is only returned if that PC proved that it knows the code as well.
func Connect(ctx context.Context, address, code, key, name string) (Answer, error) {
	return connect(ctx, net.JoinHostPort(address, strconv.Itoa(Port)), code, key, name)
}

func connect(ctx context.Context, address, code, key, name string) (Answer, error) {
	f := strings.Fields(key)
	if len(f) < 2 || !keyPattern.MatchString(f[0]+" "+f[1]) {
		return Answer{}, errors.New(i18n.T("this PC's SSH key is not readable"))
	}
	c, err := dial(ctx, address, 5*time.Second, protocolV1)
	if err != nil {
		return Answer{}, ErrSilent
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	own, theirs, err := proofs(c, code)
	if err != nil {
		return Answer{}, err
	}
	if send(c, request{Proof: own, Key: f[0] + " " + f[1], Name: name}) != nil {
		return Answer{}, ErrAnswer
	}
	var ans Answer
	if receive(c, &ans, time.Minute) != nil {
		return Answer{}, ErrAnswer
	}
	switch ans.Error {
	case "":
	case "code":
		return Answer{}, ErrCode
	case "over":
		return Answer{}, ErrOver
	case "setup":
		return Answer{}, ErrSetup
	default:
		return Answer{}, ErrAnswer
	}
	if subtle.ConstantTimeCompare(theirs, ans.Proof) != 1 {
		return Answer{}, ErrStranger
	}
	if !accountPattern.MatchString(ans.Account) || len(ans.HostKeys) == 0 {
		return Answer{}, ErrAnswer
	}
	for _, k := range ans.HostKeys {
		if !IsHostKey(k) {
			return Answer{}, ErrAnswer
		}
	}
	ans.Hostname = cleanText(ans.Hostname)
	ans.Address, _, _ = net.SplitHostPort(c.RemoteAddr().String())
	return ans, nil
}

// dial: an error also if something else than Hearthguard listens there.
func dial(ctx context.Context, address string, limit time.Duration, protocol string) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c, err := (&tls.Dialer{Config: clientConfig(protocol)}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	t := c.(*tls.Conn)
	if t.ConnectionState().NegotiatedProtocol != protocol {
		t.Close()
		return nil, ErrAnswer
	}
	return t, nil
}
