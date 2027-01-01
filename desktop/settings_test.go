package main

import (
	"testing"

	"github.com/Woitzi/hearthguard/internal/parent"
)

// The overview of the settings must not claim that everything is fine while root does
// not know the key somewhere.
func TestAccessState(t *testing.T) {
	open, missing, blocked, awaited := parent.DeviceView{}, parent.DeviceView{}, parent.DeviceView{}, parent.DeviceView{}
	open.Root, blocked.RootBlocked = true, true
	awaited.Root, awaited.AwaitKey = true, true
	for _, x := range []struct {
		pcs        []parent.DeviceView
		ready, all int
	}{
		{nil, 0, 0},
		{[]parent.DeviceView{open, open}, 2, 2},
		{[]parent.DeviceView{open, missing, blocked, awaited}, 1, 4},
	} {
		if ready, all := accessState(x.pcs); ready != x.ready || all != x.all {
			t.Errorf("accessState = %d of %d, want %d of %d", ready, all, x.ready, x.all)
		}
	}
}
