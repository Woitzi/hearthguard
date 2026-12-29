package remote

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseSystemSnapshots(t *testing.T) {
	list := parseSystemSnapshots("id 20261201-101500\n=auto\n=before an update\nid lost+found\n=x\nid 20261202-101500\n=\n=id 5\nid 20261130-000000\n")
	if len(list) != 3 || list[0].Name != "id 5" || list[0].Kind != "" || list[1].Kind != SnapshotAuto || list[1].Name != "before an update" || list[1].Time.Hour() != 10 || list[2].Name != "" {
		t.Errorf("%+v", list)
	}
}

func TestSystemSnapshotRefuses(t *testing.T) {
	pc, log := local(t, "", nil)
	for _, id := range []string{"", "../x", "20261201-101500; id"} {
		if pc.RollBack(context.Background(), "", id, "") == nil || pc.DeleteSystemSnapshot(context.Background(), "", id) == nil {
			t.Error(id)
		}
	}
	if log() != "" {
		t.Error(log())
	}
	if err := snapshotError(errors.New("x\n@snap-kernel")); strings.Contains(err.Error(), "@") {
		t.Error(err)
	}
}
