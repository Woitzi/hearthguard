package agent

import (
	"net"
	"os"
)

// Watchdog meldet systemd „lebe noch“ (WatchdogSec in der Dienstdatei).
// Bleibt die Meldung aus – etwa weil der Agent hängt –, startet systemd ihn
// neu; dabei gibt der Kernel auch alle angehaltenen Programmstarts frei.
func Watchdog() {
	addr := os.Getenv("NOTIFY_SOCKET")
	if addr == "" {
		return
	}
	if addr[0] == '@' {
		addr = "\x00" + addr[1:] // abstrakter Socket
	}
	c, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: addr, Net: "unixgram"})
	if err != nil {
		return
	}
	defer c.Close()
	c.Write([]byte("WATCHDOG=1"))
}
