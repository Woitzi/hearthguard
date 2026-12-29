package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/parent"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// germanActions are the German names of what services and containers can do.
var germanActions = map[string]string{"neustart": "restart", "beenden": "stop", "starten": "start", "an": "enable", "aus": "disable", "aktualisieren": "update", "protokoll": "log"}

func action(s string) string {
	if en, ok := germanActions[s]; ok {
		return en
	}
	return s
}

func line(parts ...string) {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	fmt.Println("  " + strings.Join(out, " – "))
}

func services(ctx context.Context, h *parent.Household, id, cmd string, a args) error {
	if cmd == "services" {
		list, err := h.Services(ctx, id)
		all, _ := a.at(2)
		for _, s := range list {
			if !s.System || all == "all" || all == "alle" {
				line(view.Service(s))
			}
		}
		return err
	}
	what, err := a.at(2)
	if err != nil {
		return err
	}
	name, err := a.at(3)
	if err != nil {
		return err
	}
	name = strings.TrimSuffix(name, ".service")
	switch what = action(what); what {
	case "log":
		text, err := h.ServiceLog(ctx, id, name)
		fmt.Print(text)
		return err
	case remote.ServiceStart, remote.ServiceStop, remote.ServiceRestart, remote.ServiceOn, remote.ServiceOff:
		return h.ChangeService(ctx, id, name, what)
	}
	return unknownAction(what)
}

func unknownAction(what string) error { return fmt.Errorf(i18n.T("unknown action %q"), what) }

func containers(ctx context.Context, h *parent.Household, id string, a args) error {
	what, _ := a.at(2)
	what = action(what)
	search := what == "updates"
	list, unknown, err := h.Containers(ctx, id, search)
	if err != nil {
		return err
	}
	if what == "" || search {
		names, groups := view.Projects(list)
		for _, p := range names {
			if p == "" {
				fmt.Println(i18n.T("Started on their own"))
			} else {
				fmt.Println(p)
			}
			for _, c := range groups[p] {
				name, sub, state, _ := view.Container(c, time.Now())
				newer := ""
				if c.Newer {
					newer = i18n.T("newer version available")
				}
				line(name, sub, state, newer)
			}
		}
		if len(unknown) > 0 {
			fmt.Println(i18n.T("Could not be checked: ") + strings.Join(unknown, ", "))
		}
		return nil
	}
	name, err := a.at(3)
	if err != nil {
		return err
	}
	var ids []string
	one := slices.ContainsFunc(list, func(c remote.Container) bool { return c.Name == name }) // a project may have the same name
	for _, c := range list {
		if one && c.Name != name || !one && (c.Project == "" || c.Project != name) && name != "all" && name != "alle" {
			continue
		}
		// a whole group: only those it makes sense for
		if c.Name == name || c.Running() != (what == remote.ContainerStart) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return fmt.Errorf(i18n.T("no container for %q"), name)
	}
	switch what {
	case "log":
		text, err := h.ContainerLog(ctx, id, ids[0])
		fmt.Print(text)
		return err
	case "update":
		word, _ := a.at(4)
		force := word == "anyway" || word == "trotzdem"
		if names := view.NoStorage(list, ids); names != "" && !force && word != "yes" && word != "ja" {
			return errors.New(parent.NoStorage + names + "\n" + i18n.T("If that does not matter, please add \"yes\"."))
		}
		changed, err := h.UpdateContainers(ctx, id, ids, force)
		for _, c := range changed {
			err = errors.Join(err, fmt.Errorf("%s: %w", c.Name, remote.ErrComposeChanged))
		}
		if len(changed) > 0 {
			err = errors.Join(err, errors.New(i18n.T("It might start with empty folders. If the file is right, please add \"anyway\".")))
		}
		return err
	case remote.ContainerStart, remote.ContainerStop, remote.ContainerRestart:
		return h.ChangeContainers(ctx, id, what, ids)
	}
	return unknownAction(what)
}
