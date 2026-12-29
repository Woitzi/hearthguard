package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// bringBack: TARGET PC ADDRESS ACCOUNT [BACKUP DISK]
func bringBack(ctx context.Context, h *parent.Household, a args) error {
	if len(a) != 5 && len(a) != 7 {
		return errors.New(i18n.T("TARGET, PC, ADDRESS and ACCOUNT are needed, then BACKUP and DISK"))
	}
	target, err := h.FindBackupTarget(a[1])
	if err != nil {
		return err
	}
	source, name, err := h.FindBackupSource(target, a[2])
	if err != nil {
		return err
	}
	askpass, _ := os.Executable()
	var disks []remote.LiveDisk
	connect := func(pw string) (live *parent.LiveSystem, err error) {
		if err = confirmHost(ctx, func() (err error) {
			live, err = parent.ConnectLive(ctx, a[3], a[4], pw, askpass)
			return err
		}); err != nil {
			return nil, err
		}
		if disks, err = live.Disks(ctx); err != nil {
			live.Close()
			return nil, err
		}
		return live, nil
	}
	live, err := connect("")
	var no remote.ConnectError
	if errors.Is(err, remote.ErrPassword) || errors.As(err, &no) { // for the login, or for sudo there
		pw, readErr := readHidden(fmt.Sprintf(i18n.T("Password of %s on %s: "), a[4], a[3]))
		if readErr != nil || pw == "" {
			return err
		}
		live, err = connect(pw)
	}
	if err != nil {
		return err
	}
	defer live.Close()
	list, err := h.LiveSnapshots(ctx, live, target, source)
	if err != nil {
		return err
	}
	if len(a) == 5 {
		for _, s := range list {
			fmt.Println(s.ID[:8], view.Snapshot(s, h.Loc))
		}
		for _, d := range disks {
			fmt.Println(view.LiveDisk(d))
		}
		return nil
	}
	s := slices.IndexFunc(list, func(s remote.Snapshot) bool { return len(a[5]) >= 8 && strings.HasPrefix(s.ID, a[5]) })
	d := slices.IndexFunc(disks, func(d remote.LiveDisk) bool { return d.Path == a[6] })
	if s < 0 || d < 0 {
		return errors.New(i18n.T("There is no such backup or disk."))
	}
	fmt.Println(view.BringBack(name, list[s], disks[d], h.Loc))
	fmt.Print(i18n.T("To confirm, enter the name of the PC: "))
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(line) != name {
		return errors.New(i18n.T("That is not the name. Nothing was changed."))
	}
	p := remote.NewProgress(0)
	err = h.RestoreSystem(ctx, live, target, source, list[s].ID, disks[d], func(l string) {
		if p.Line(l); p.Percent >= 0 {
			fmt.Printf("\r%3d %%", p.Percent)
		}
	})
	fmt.Println()
	if err == nil {
		fmt.Println(view.BroughtBack())
	}
	return err
}
