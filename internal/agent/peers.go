package agent

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Direkter Abgleich zwischen den PCs eines Kindes (Schritt C): Jeder Agent
// schickt regelmäßig seine eigenen Stände an die anderen Geräte des Kindes
// (an die bekannten Adressen und als Rundruf ins Heimnetz) und übernimmt
// deren Stände – so stimmt die Gesamtzeit auch, wenn der Eltern-PC aus ist.

// PeerAddr: Absender des letzten gültigen Berichts eines Geräts. Sent schützt
// davor, dass ein mitgeschnittener alter Bericht von anderswo die Adresse
// umbiegt.
type PeerAddr struct {
	Addr string    `json:"addr"` // IP:Port
	Sent time.Time `json:"sent"`
	At   time.Time `json:"at"` // empfangen (eigene Uhr)
}

// peerSeen: wann zuletzt ein gültiger Bericht je Gerät kam.
func (a *Agent) peerSeen() map[string]time.Time {
	if len(a.st.PeerHeard) == 0 {
		return nil
	}
	m := map[string]time.Time{}
	for dev, p := range a.st.PeerHeard {
		m[dev] = p.At
	}
	return m
}

// localAddrs: eigene IPv4-Adressen im Heimnetz (ohne Loopback).
func localAddrs() []string {
	addrs, _ := net.InterfaceAddrs()
	var out []string
	for _, ad := range addrs {
		if ipn, ok := ad.(*net.IPNet); ok && ipn.IP.To4() != nil && ipn.IP.IsPrivate() {
			out = append(out, ipn.IP.String())
		}
	}
	return out
}

// ListenPeers öffnet den UDP-Port für den Abgleich (Rundruf erlaubt).
func ListenPeers(addr string) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		})
		if err != nil {
			return err
		}
		return serr
	}}
	pc, err := lc.ListenPacket(context.Background(), "udp4", addr)
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

// ServePeers nimmt Berichte der anderen Geräte an, bis ctx endet.
func (a *Agent) ServePeers(ctx context.Context, conn *net.UDPConn) {
	go func() { <-ctx.Done(); conn.Close() }()
	buf := make([]byte, protocol.MaxPeerPacket+1)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("Abgleich empfangen: %v", err)
			time.Sleep(time.Second)
			continue
		}
		a.takeReport(buf[:n], from)
	}
}

// takeReport übernimmt einen gültigen Bericht. Angenommen wird nur, was mit
// dem Schlüssel des Kindes signiert ist und von einem seiner Geräte stammt.
// Geprüft wird ohne Sperre – Datenmüll aus dem Netz hält den Agenten nicht auf.
func (a *Agent) takeReport(pkt []byte, from *net.UDPAddr) bool {
	a.mu.Lock()
	key := a.st.GroupKey
	a.mu.Unlock()
	r, err := protocol.OpenReport(key, pkt)
	if err != nil || len(r.Totals) > 3 {
		return false // fremdes Kind, fremdes Programm, gefälscht oder unsinnig
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	days, ok := a.st.Peers[r.DeviceID]
	if !ok || r.DeviceID == a.Cfg.DeviceID || !bytes.Equal(key, a.st.GroupKey) {
		return false // (nicht mehr) Gerät dieses Kindes
	}
	// Nur heute und gestern nach der eigenen Uhr: ein PC mit vorgestellter
	// Uhr bringt so keine Zeiten für künftige Tage mit.
	local := a.clock(a.Now())
	for _, d := range []string{protocol.Day(local), protocol.Day(local.AddDate(0, 0, -1))} {
		if sec, ok := r.Totals[d]; ok {
			days[d] = max(days[d], min(max(sec, 0), 86400))
		}
	}
	protocol.PruneDays(days, local)
	sent := r.Sent
	if limit := local.Add(5 * time.Minute); sent.After(limit) {
		sent = limit // Uhr des anderen PCs nicht blind glauben
	}
	if last := a.st.PeerHeard[r.DeviceID]; from != nil && sent.After(last.Sent) {
		a.st.PeerHeard[r.DeviceID] = PeerAddr{from.String(), sent, local} // aktuelle Adresse (DHCP)
	}
	return true
}

// report: eigener Bericht (heute und gestern) und Ziele – nil, solange das
// Gerät keinem Kind mit anderen Geräten gehört. port: für Adressen der
// Eltern-App (gehörte Adressen bringen ihren Port mit).
func (a *Agent) report(port int) ([]byte, []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.st.GroupKey) == 0 || len(a.st.Peers) == 0 {
		return nil, nil
	}
	local := a.clock(a.Now())
	totals := map[string]int{}
	for _, t := range []time.Time{local, local.AddDate(0, 0, -1)} {
		if sec, ok := a.st.Totals[protocol.Day(t)]; ok {
			totals[protocol.Day(t)] = sec
		}
	}
	pkt, err := protocol.SealReport(a.st.GroupKey, protocol.PeerReport{DeviceID: a.Cfg.DeviceID, Totals: totals, Sent: local})
	if err != nil {
		log.Printf("Abgleich: %v", err)
		return nil, nil
	}
	// an die zuletzt gehörte Adresse und an die der Eltern-App – nach einem
	// Adresswechsel stimmt mindestens eine davon
	var hosts []string
	for dev := range a.st.Peers {
		targets := []string{a.st.PeerHeard[dev].Addr}
		for _, h := range a.st.PeerHosts[dev] {
			targets = append(targets, peerTarget(h, port))
		}
		for _, h := range targets {
			if h != "" && !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	}
	return pkt, hosts
}

// peerTarget: aus dem SSH-Ziel der Eltern-App („ssh://konto@rechner:2222“,
// „konto@rechner“, „[fe80::1]“ …) den Rechner, dazu der Abgleich-Port.
func peerTarget(sshDest string, port int) string {
	h := strings.TrimPrefix(sshDest, "ssh://")
	h = h[strings.LastIndex(h, "@")+1:]
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	if h == "" {
		return ""
	}
	return net.JoinHostPort(h, strconv.Itoa(port))
}

// SendPeers schickt den eigenen Bericht an alle bekannten Geräte und (mit
// broadcast) als Rundruf ins Heimnetz.
func (a *Agent) SendPeers(conn *net.UDPConn, port int, broadcast bool) {
	pkt, hosts := a.report(port)
	if pkt == nil {
		return
	}
	if broadcast {
		hosts = append(hosts, net.JoinHostPort("255.255.255.255", strconv.Itoa(port)))
	}
	for _, hp := range hosts {
		h, p, err := net.SplitHostPort(hp)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", h)
		cancel()
		if err != nil || len(addrs) == 0 {
			continue // gerade nicht auflösbar – der Rundruf erreicht es vielleicht
		}
		pn, _ := strconv.Atoi(p)
		conn.WriteToUDP(pkt, &net.UDPAddr{IP: addrs[0].AsSlice(), Port: pn})
	}
}

// RunPeers öffnet den Port (bei Fehler alle every neu – z. B. wenn ein
// Programm des Kindes ihn beim Start belegt hatte), nimmt Berichte an und
// schickt alle every den eigenen, bis ctx endet.
func (a *Agent) RunPeers(ctx context.Context, port int, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	var conn *net.UDPConn
	for {
		if conn == nil {
			c, err := ListenPeers(fmt.Sprintf(":%d", port))
			a.mu.Lock()
			if a.peerErr = ""; err != nil {
				a.peerErr = err.Error()
			}
			a.mu.Unlock()
			if err == nil {
				conn = c
				go a.ServePeers(ctx, conn)
			}
		}
		if conn != nil {
			a.SendPeers(conn, port, true)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ReportForTest: Bericht und Ziele (nur für Tests).
func (a *Agent) ReportForTest(port int) ([]byte, []string) { return a.report(port) }
