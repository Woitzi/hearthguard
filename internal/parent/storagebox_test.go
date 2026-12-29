package parent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Woitzi/hearthguard/internal/hetzner"
	"github.com/Woitzi/hearthguard/internal/remote"
)

func TestStorageBox(t *testing.T) {
	var log []string
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"x"}}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Method != http.MethodGet {
			b, _ := json.Marshal(body)
			log = append(log, r.Method+" "+r.URL.Path+" "+string(b))
		}
		switch {
		case r.URL.Path == "/storage_boxes" && r.URL.Query().Get("page") == "1":
			_, _ = w.Write([]byte(`{"storage_boxes":[{"id":1,"server":"u9.your-storagebox.de"}],"meta":{"pagination":{"next_page":2}}}`))
		case r.URL.Path == "/storage_boxes":
			_, _ = w.Write([]byte(`{"storage_boxes":[{"id":7,"name":"box","server":"u1.your-storagebox.de","storage_box_type":{"snapshot_limit":10,"automatic_snapshot_limit":5},"snapshot_plan":null}],"meta":{"pagination":{"next_page":null}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/storage_boxes/7/snapshots":
			_, _ = w.Write([]byte(`{"snapshots":[{"id":1,"name":"a","created":"2026-12-01T03:17:00Z","is_automatic":true,"stats":{"size":5}},{"id":2,"name":"b","description":"new","created":"2026-12-02T03:17:00Z","stats":{"size":5}}]}`))
		case r.URL.Path == "/storage_boxes/actions/3":
			polls++
			_, _ = w.Write([]byte(`{"action":{"id":3,"status":"success","error":null}}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"action":{"id":4,"status":"error","error":{"code":"x","message":"locked"}}}`))
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"action":{"id":3,"status":"running","error":null}}`))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	h, _ := Open(filepath.Join(t.TempDir(), "h.json"), time.Local, noAgent{t})
	h.hetznerURL = srv.URL
	add := func(name, address string) string {
		id, err := h.SaveBackupTarget(BackupTarget{Kind: remote.KindSFTP, Name: name, Address: address, Path: "hg", User: "u1", Password: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	box, other, foreign := add("Box", "u1-sub3.your-storagebox.de"), add("NAS", "nas"), add("Foreign", "u5.your-storagebox.de")
	if _, err := h.StorageBox(ctx, box); !errors.Is(err, ErrNoToken) {
		t.Error(err)
	}
	if err := h.SetHetznerToken(ctx, box, "bad"); !errors.Is(err, hetzner.ErrToken) {
		t.Error(err)
	}
	if err := h.SetHetznerToken(ctx, foreign, "good"); !errors.Is(err, hetzner.ErrToken) {
		t.Error(err)
	}
	if h.SetHetznerToken(ctx, other, "good") == nil {
		t.Error("not a box")
	}
	if err := h.SetHetznerToken(ctx, box, " good "); err != nil {
		t.Fatal(err)
	}
	b, err := h.StorageBox(ctx, box)
	if err != nil || b.ID != 7 || b.Plan != nil || len(b.Snapshots) != 2 || b.Snapshots[0].Description != "new" {
		t.Errorf("%+v %v", b, err)
	}
	if err := h.CreateBoxSnapshot(ctx, box, "before, the move"); err != nil || polls != 1 {
		t.Error(err, polls)
	}
	if err := h.PlanBoxSnapshots(ctx, box, true); err != nil {
		t.Error(err)
	}
	if err := h.PlanBoxSnapshots(ctx, box, false); err != nil {
		t.Error(err)
	}
	if err := h.DeleteBoxSnapshot(ctx, box, 2); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Error(err)
	}
	if got := strings.Join(log, "\n"); got != `POST /storage_boxes/7/snapshots {"description":"before the move"}
POST /storage_boxes/7/actions/enable_snapshot_plan {"day_of_month":null,"day_of_week":null,"hour":3,"max_snapshots":5,"minute":17}
POST /storage_boxes/7/actions/disable_snapshot_plan null
DELETE /storage_boxes/7/snapshots/2 null` {
		t.Error(got)
	}
	for _, x := range h.BackupTargets() { // the token must not get to the PCs
		if x.ID == box && (x.HetznerToken != "good" || strings.Contains(x.Recovery(), "good")) {
			t.Errorf("%+v", x)
		}
	}
}

func TestBoxName(t *testing.T) {
	if s := boxName("Stand 29.12. für Größe/A"); s != "Stand 29-12- fuer Groesse-A" {
		t.Error(s)
	}
}
