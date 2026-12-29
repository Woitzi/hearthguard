// Package hetzner makes snapshots of a Hetzner Storage Box. They protect the backups there:
// the PCs can delete files on the box, but not its snapshots.
package hetzner

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// ErrToken: another token is needed.
var ErrToken = errors.New(i18n.T("Hetzner refused the API token"))

const api = "https://api.hetzner.com/v1"

// Client uses an API token of the project the box belongs to.
type Client struct {
	Token string
	URL   string // for tests, "" = Hetzner
}

type Box struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Server string `json:"server"`
	Type   struct {
		Limit     *int `json:"snapshot_limit"` // of those made by hand, nil = none
		Automatic *int `json:"automatic_snapshot_limit"`
	} `json:"storage_box_type"`
	Plan *Plan `json:"snapshot_plan"` // nil = none are made automatically
}

// Plan: Hetzner makes a snapshot at this time (UTC) and keeps the last Max.
type Plan struct {
	Max        int  `json:"max_snapshots"`
	Minute     int  `json:"minute"`
	Hour       int  `json:"hour"`
	DayOfWeek  *int `json:"day_of_week"`
	DayOfMonth *int `json:"day_of_month"`
}

type Snapshot struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Automatic   bool      `json:"is_automatic"`
	Created     time.Time `json:"created"`
	Stats       struct {
		Size uint64 `json:"size"`
	} `json:"stats"`
}

type action struct {
	ID     int64  `json:"id"`
	Status string `json:"status"` // running, success, error
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, cmp.Or(c.URL, api)+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return ErrToken
		case http.StatusForbidden:
			return errors.New(i18n.T("Hetzner does not allow that. The API token needs the permission \"Read & Write\"."))
		}
		return fmt.Errorf("Hetzner: %s", cmp.Or(e.Error.Message, resp.Status))
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}

// change does something that Hetzner finishes later, and waits for it.
func (c Client) change(ctx context.Context, method, path string, in any) error {
	var r struct {
		Action action `json:"action"`
	}
	if err := c.do(ctx, method, path, in, &r); err != nil {
		return err
	}
	for r.Action.Status == "running" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/storage_boxes/actions/%d", r.Action.ID), nil, &r); err != nil {
			return err
		}
	}
	if r.Action.Status == "error" {
		if r.Action.Error != nil {
			return fmt.Errorf("Hetzner: %s", r.Action.Error.Message)
		}
		return errors.New("Hetzner: error")
	}
	return nil
}

var pause = 2 * time.Second

var subAccount = regexp.MustCompile(`-sub[0-9]+\.`)

// IsBox: the host belongs to a Storage Box.
func IsBox(host string) bool { return strings.HasSuffix(host, ".your-storagebox.de") }

// FindBox finds the box by the name of its server, also by that of a sub-account.
func (c Client) FindBox(ctx context.Context, host string) (Box, error) {
	host = subAccount.ReplaceAllString(host, ".")
	for page := 1; page > 0; {
		var r struct {
			Boxes []Box `json:"storage_boxes"`
			Meta  struct {
				Pagination struct {
					Next int `json:"next_page"` // null = 0
				} `json:"pagination"`
			} `json:"meta"`
		}
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/storage_boxes?per_page=50&page=%d", page), nil, &r); err != nil {
			return Box{}, err
		}
		if i := slices.IndexFunc(r.Boxes, func(b Box) bool { return strings.EqualFold(b.Server, host) }); i >= 0 {
			return r.Boxes[i], nil
		}
		page = r.Meta.Pagination.Next
	}
	return Box{}, fmt.Errorf("%w: "+i18n.T("it does not belong to the project with the Storage Box %s"), ErrToken, host)
}

// Snapshots returns the newest first.
func (c Client) Snapshots(ctx context.Context, box int64) ([]Snapshot, error) {
	var r struct {
		Snapshots []Snapshot `json:"snapshots"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/storage_boxes/%d/snapshots", box), nil, &r)
	slices.SortFunc(r.Snapshots, func(a, b Snapshot) int { return b.Created.Compare(a.Created) })
	return r.Snapshots, err
}

func (c Client) Create(ctx context.Context, box int64, description string) error {
	return c.change(ctx, http.MethodPost, fmt.Sprintf("/storage_boxes/%d/snapshots", box), map[string]string{"description": description})
}

func (c Client) Delete(ctx context.Context, box, snapshot int64) error {
	return c.change(ctx, http.MethodDelete, fmt.Sprintf("/storage_boxes/%d/snapshots/%d", box, snapshot), nil)
}

// SetPlan makes Hetzner take a snapshot every day, nil = no longer.
func (c Client) SetPlan(ctx context.Context, box int64, p *Plan) error {
	if p == nil {
		return c.change(ctx, http.MethodPost, fmt.Sprintf("/storage_boxes/%d/actions/disable_snapshot_plan", box), nil)
	}
	return c.change(ctx, http.MethodPost, fmt.Sprintf("/storage_boxes/%d/actions/enable_snapshot_plan", box), p)
}
