package view

import (
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
)

// VPNState says how a PC is doing in the VPN.
func VPNState(s parent.VPNState, loc *time.Location) string {
	switch {
	case s.Now:
		return i18n.T("connected")
	case s.Seen.IsZero():
		return i18n.T("not connected yet")
	}
	return i18n.T("last connected: ") + s.Seen.In(loc).Format(i18n.T("Jan 2 15:04"))
}
