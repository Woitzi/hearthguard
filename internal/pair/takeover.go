package pair

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// A new main PC takes over everything from the current one. It shows the code, the current one
// connects. Unlike pairing, this transfers secrets (the logins of the backup servers and the
// keys of the backups). Therefore the current main PC sends them only after the other side
// has proved that it knows the code, and waits for that no longer than patience: nobody in
// between can try out the codes in that time.
const (
	protocolTakeover = "hearthguard-takeover/1"
	maxParcel        = 64 << 20
	parcelTime       = 2 * time.Minute
)

var (
	ErrFormat = errors.New(i18n.T("The two PCs have different versions of Hearthguard. Please bring both to the same version first. Nothing was transferred."))
	ErrApply  = errors.New(i18n.T("The other PC could not take over the data. It says why."))
	ErrUnsure = errors.New(i18n.T("The connection broke off. If the other PC does not say that it is done, please transfer once more."))
	ErrBroken = errors.New(i18n.T("The connection broke off. Nothing was changed on this PC. Please try again with a new code."))
)

// Peer is one of the two main PCs.
type Peer struct {
	Name   string `json:"name"`
	Key    string `json:"key"`    // public SSH key: type and data
	Device string `json:"device"` // device ID, in case it is managed as well
	Format int    `json:"format"` // of the data
}

// welcome is the answer of the new main PC.
type welcome struct {
	Error string `json:"error,omitempty"` // "code", "over", "format", "apply"
	Proof []byte `json:"proof,omitempty"`
	Peer
}

type parcel struct {
	Data []byte `json:"data"`
}

func (p Peer) clean() (Peer, bool) {
	p.Name = cleanText(p.Name)
	return p, p.Name != "" && keyPattern.MatchString(p.Key)
}

// Bare is a public key without its comment.
func Bare(key string) string {
	if f := strings.Fields(key); len(f) > 1 {
		return f[0] + " " + f[1]
	}
	return ""
}

// Receive shows a code and waits for the current main PC. apply stores what it sends, all of it
// or nothing.
func Receive(ctx context.Context, own Peer, show func(Shown), apply func(from Peer, data []byte) error) error {
	l, err := net.Listen("tcp4", ":"+strconv.Itoa(Port))
	if err != nil {
		return fmt.Errorf(i18n.T("Another program is using port %d, or a code is already being shown: %w"), Port, err)
	}
	ctx, cancel := context.WithTimeout(ctx, Validity)
	defer cancel()
	code := newCode()
	until, _ := ctx.Deadline()
	show(Shown{Code: Pretty(code), Addresses: ownAddresses(), Until: until, Hint: firewall(ctx)})
	err = receiveAt(ctx, l, code, own, apply)
	if errors.Is(err, context.DeadlineExceeded) {
		err = ErrExpired
	}
	return err
}

func receiveAt(ctx context.Context, l net.Listener, code string, own Peer, apply func(from Peer, data []byte) error) error {
	o := offer{code: code, protocol: protocolTakeover, proceed: func(c *tls.Conn, req *request) *outcome {
		from, ok := Peer{Name: req.Name, Key: req.Key, Device: req.Device, Format: req.Format}.clean()
		if !ok {
			return &outcome{err: ErrAnswer}
		}
		if from.Format != own.Format {
			send(c, welcome{Error: "format"})
			return &outcome{err: ErrFormat}
		}
		var p parcel
		if send(c, welcome{Proof: req.Proof, Peer: own}) != nil || receiveUpTo(c, &p, parcelTime, maxParcel) != nil {
			return &outcome{err: ErrBroken}
		}
		if err := apply(from, p.Data); err != nil {
			send(c, welcome{Error: "apply"})
			return &outcome{err: err}
		}
		send(c, welcome{}) // if this fails, the other PC says that it is not sure
		c.CloseWrite()
		return &outcome{name: from.Name}
	}}
	_, err := o.serve(ctx, l)
	return err
}

// HandOver sends the data to the new main PC, which shows the code. data is only called once
// that one proved that it knows the code.
func HandOver(ctx context.Context, address, code string, own Peer, data func(to Peer) ([]byte, error)) (Peer, error) {
	return handOver(ctx, net.JoinHostPort(address, strconv.Itoa(Port)), code, own, data)
}

func handOver(ctx context.Context, address, code string, own Peer, data func(to Peer) ([]byte, error)) (Peer, error) {
	if !keyPattern.MatchString(own.Key) {
		return Peer{}, errors.New(i18n.T("this PC's SSH key is not readable"))
	}
	c, err := dial(ctx, address, 5*time.Second, protocolTakeover)
	if err != nil {
		return Peer{}, ErrSilent
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	mine, theirs, err := proofs(c, code)
	if err != nil {
		return Peer{}, err
	}
	var w welcome
	if send(c, request{Proof: mine, Key: own.Key, Name: own.Name, Device: own.Device, Format: own.Format}) != nil || receive(c, &w, patience) != nil {
		return Peer{}, ErrAnswer
	}
	switch w.Error {
	case "":
	case "code":
		return Peer{}, ErrCode
	case "over":
		return Peer{}, ErrOver
	case "format":
		return Peer{}, ErrFormat
	default:
		return Peer{}, ErrAnswer
	}
	if subtle.ConstantTimeCompare(theirs, w.Proof) != 1 {
		return Peer{}, ErrStranger
	}
	to, ok := w.Peer.clean()
	if !ok {
		return Peer{}, ErrAnswer
	}
	if to.Format != own.Format {
		return Peer{}, ErrFormat
	}
	b, err := data(to)
	if err != nil {
		return Peer{}, err
	}
	w = welcome{}
	if sendWithin(c, parcel{b}, parcelTime) != nil || receive(c, &w, parcelTime) != nil {
		return to, ErrUnsure
	}
	if w.Error != "" {
		return to, ErrApply
	}
	return to, nil
}

// firewall says how to open the port if a firewall of this PC seems to block it; pairing does
// that by itself, but it has the rights of root. "" = nothing to do, or nobody knows.
func firewall(ctx context.Context) string {
	port := strconv.Itoa(Port) + "/tcp"
	command := ""
	if b, _ := os.ReadFile("/etc/ufw/ufw.conf"); strings.Contains("\n"+string(b), "\nENABLED=yes") {
		command = "sudo ufw allow " + port
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// answers "no" if the port is closed; anything else is no answer
	if out, _ := exec.CommandContext(ctx, "firewall-cmd", "--query-port="+port).Output(); strings.TrimSpace(string(out)) == "no" {
		command = "sudo firewall-cmd --add-port=" + port
	}
	if command == "" {
		return ""
	}
	return fmt.Sprintf(i18n.T("The firewall of this PC may keep the other one out. If it does not find this one, this command in a terminal here opens the way:\n%s"), command)
}

// FindTakeover looks for PCs that wait to take over the data of a main PC.
func FindTakeover(ctx context.Context) []string { return find(ctx, protocolTakeover) }
