package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Steuerweg: Eltern-App ──ssh──► „hearthguard-agent ssh“ (erzwungener Befehl,
// läuft als root) ──Unix-Socket──► laufender Agent. Der Socket gehört root und
// ist nur für root les- und schreibbar – das Kinderkonto kommt nicht heran.

const (
	maxRequest  = 64 << 10 // größer wird ein Befehl nie
	connTimeout = 10 * time.Second
)

// SocketPath: als root /run/hearthguard/agent.sock (systemd legt den Ordner
// an, RuntimeDirectory 0700); ohne root (Probelauf) im Laufzeitordner des Benutzers.
func SocketPath() string {
	if os.Geteuid() == 0 {
		return "/run/hearthguard/agent.sock"
	}
	return filepath.Join(cmp.Or(os.Getenv("XDG_RUNTIME_DIR"), os.TempDir()), "hearthguard", "agent.sock")
}

// Listen öffnet den Steuer-Socket (nur für root zugänglich).
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err // alter Socket vom letzten Lauf
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// Serve beantwortet Befehle, bis ctx endet.
func (a *Agent) Serve(ctx context.Context, ln net.Listener) {
	go func() { <-ctx.Done(); ln.Close() }()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("Steuer-Socket: %v", err)
			}
			return
		}
		go a.serveConn(conn)
	}
}

func (a *Agent) serveConn(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(connTimeout))
	var req protocol.Request
	// Unbekannte Felder ignorieren: eine neuere Eltern-App darf mehr schicken,
	// als dieser Agent kennt.
	dec := json.NewDecoder(io.LimitReader(conn, maxRequest))
	if err := dec.Decode(&req); err != nil {
		json.NewEncoder(conn).Encode(protocol.Status{Error: "ungültiger Befehl: " + err.Error()})
		return
	}
	json.NewEncoder(conn).Encode(a.Handle(req))
}

// Forward ist „hearthguard-agent ssh“: liest einen Befehl (JSON) von in,
// reicht ihn an den laufenden Agenten weiter und gibt die Antwort aus.
// Leere Eingabe = nur Stand abfragen.
func Forward(in io.Reader, out io.Writer, socket string) error {
	body, err := io.ReadAll(io.LimitReader(in, maxRequest+1))
	if err != nil {
		return err
	}
	if len(body) > maxRequest {
		return errors.New("Befehl zu groß")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	conn, err := net.DialTimeout("unix", socket, connTimeout)
	if err != nil {
		return fmt.Errorf("Agent läuft nicht? %w", err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(connTimeout))
	if _, err := conn.Write(body); err != nil {
		return err
	}
	if uc, ok := conn.(*net.UnixConn); ok {
		uc.CloseWrite() // Ende des Befehls signalisieren
	}
	_, err = io.Copy(out, io.LimitReader(conn, maxRequest))
	return err
}
