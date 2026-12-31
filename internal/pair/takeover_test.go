package pair

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
)

var newPC, oldPC = Peer{Name: "new", Key: testKey, Device: "d1", Format: 1}, Peer{Name: "old", Key: testKey, Format: 1}

func startTakeover(t *testing.T, own Peer, apply func(Peer, []byte) error) (string, chan error) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- receiveAt(t.Context(), l, "ABCDEFGH", own, apply) }()
	return l.Addr().String(), done
}

// never must not be asked for the data.
func never(t *testing.T) func(Peer) ([]byte, error) {
	return func(Peer) ([]byte, error) {
		t.Error("the data was given away")
		return nil, nil
	}
}

func TestTakeover(t *testing.T) {
	big := bytes.Repeat([]byte("secret \x00"), 1<<17)
	var got []byte
	addr, done := startTakeover(t, newPC, func(from Peer, b []byte) error {
		got = b
		if from != oldPC {
			t.Errorf("%+v", from)
		}
		return nil
	})
	if _, err := handOver(t.Context(), addr, "ABCDEFGJ", oldPC, never(t)); err != ErrCode {
		t.Fatal(err)
	}
	// a code for one thing does not open the other
	if _, err := connect(t.Context(), addr, "ABCDEFGH", testKey, "x"); err != ErrSilent {
		t.Fatal(err)
	}
	to, err := handOver(t.Context(), addr, "ABCDEFGH", oldPC, func(to Peer) ([]byte, error) { return big, nil })
	if err != nil || to != newPC {
		t.Fatalf("%+v %v", to, err)
	}
	if err := <-done; err != nil || !bytes.Equal(got, big) {
		t.Fatal(err, len(got))
	}
	var keys []string
	addr, _ = start(t, t.Context(), "ABCDEFGH", accept(&keys))
	if _, err := handOver(t.Context(), addr, "ABCDEFGH", oldPC, never(t)); err != ErrSilent || len(keys) > 0 {
		t.Fatal(err)
	}
}

func TestTakeoverRefused(t *testing.T) {
	other := newPC
	other.Format = 2
	addr, done := startTakeover(t, other, nil)
	if _, err := handOver(t.Context(), addr, "ABCDEFGH", oldPC, never(t)); err != ErrFormat {
		t.Fatal(err)
	}
	if err := <-done; err != ErrFormat {
		t.Fatal(err)
	}
	boom := errors.New("disk full")
	addr, done = startTakeover(t, newPC, func(Peer, []byte) error { return boom })
	if _, err := handOver(t.Context(), addr, "ABCDEFGH", oldPC, func(Peer) ([]byte, error) { return []byte("x"), nil }); err != ErrApply {
		t.Fatal(err)
	}
	if err := <-done; err != boom {
		t.Fatal(err)
	}
	// the current main PC gives up in the middle
	addr, done = startTakeover(t, newPC, func(Peer, []byte) error { t.Error("applied"); return nil })
	if _, err := handOver(t.Context(), addr, "ABCDEFGH", oldPC, func(Peer) ([]byte, error) { return nil, boom }); err != boom {
		t.Fatal(err)
	}
	if err := <-done; err != ErrBroken {
		t.Fatal(err)
	}
}

// Neither somebody who only pretends to show a code nor somebody in between gets the data.
func TestTakeoverStranger(t *testing.T) {
	conf, _ := serverConfig(protocolTakeover)
	listen := func(fn func(c net.Conn)) string {
		l, err := tls.Listen("tcp4", "127.0.0.1:0", conf)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			if c, err := l.Accept(); err == nil {
				defer c.Close()
				fn(c)
			}
		}()
		return l.Addr().String()
	}
	fake := listen(func(c net.Conn) {
		var req request
		receive(c, &req, patience)
		send(c, welcome{Proof: req.Proof, Peer: newPC})
		io.Copy(io.Discard, c)
	})
	if _, err := handOver(t.Context(), fake, "ABCDEFGH", oldPC, never(t)); err != ErrStranger {
		t.Fatal(err)
	}
	real, _ := startTakeover(t, newPC, func(Peer, []byte) error { t.Error("applied"); return nil })
	between := listen(func(victim net.Conn) {
		target, err := tls.Dial("tcp4", real, clientConfig(protocolTakeover))
		if err != nil {
			return
		}
		defer target.Close()
		go io.Copy(target, victim)
		io.Copy(victim, target)
	})
	if _, err := handOver(context.Background(), between, "ABCDEFGH", oldPC, never(t)); err != ErrCode {
		t.Fatal(err)
	}
}
