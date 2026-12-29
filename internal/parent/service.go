package parent

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// The services and the Docker containers of a PC, see remote/service.go and remote/docker.go.

func (h *Household) Services(ctx context.Context, id string) (list []remote.Service, err error) {
	err = h.on(id, func(pc remote.PC, _ string) (err error) {
		list, err = pc.Services(ctx)
		return err
	})
	return list, err
}

// ChangeService: what is one of the constants remote.ServiceStart …
func (h *Household) ChangeService(ctx context.Context, id, name, what string) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.ChangeService(ctx, pw, name, what) })
}

func (h *Household) ServiceLog(ctx context.Context, id, name string) (text string, err error) {
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		text, err = pc.ServiceLog(ctx, pw, name)
		return err
	})
	return text, err
}

// Containers lists the Docker containers. newer: also find out for which of them there is a
// newer image; unknown names the images nobody could tell about.
func (h *Household) Containers(ctx context.Context, id string, newer bool) (list []remote.Container, unknown []string, err error) {
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		list, err = pc.Containers(ctx, pw)
		return err
	})
	if err == nil && newer {
		unknown = remote.FindNewer(ctx, list)
	}
	return list, unknown, err
}

func (h *Household) ContainerLog(ctx context.Context, id, container string) (text string, err error) {
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		text, err = pc.ContainerLog(ctx, pw, container)
		return err
	})
	return text, err
}

// chosen returns those of the containers that are still there.
func chosen(all []remote.Container, ids []string) (list []remote.Container) {
	for _, c := range all {
		if slices.Contains(ids, c.ID) {
			list = append(list, c)
		}
	}
	return list
}

// NoStorage is followed by the names of the containers.
var NoStorage = i18n.T("These have no storage of their own. If they have saved something, it is lost: ")

var errNoContainer = errors.New(i18n.T("This container does not exist on the PC any more."))

// ChangeContainers: what is one of the constants remote.ContainerStart …
func (h *Household) ChangeContainers(ctx context.Context, id, what string, containers []string) error {
	return h.on(id, func(pc remote.PC, pw string) error {
		all, err := pc.Containers(ctx, pw)
		if err != nil {
			return err
		}
		list := chosen(all, containers)
		if len(list) == 0 {
			return errNoContainer
		}
		list = remote.InOrder(list)
		if what == remote.ContainerStop {
			slices.Reverse(list)
			return pc.ChangeContainers(ctx, pw, what, list)
		}
		followers := slices.DeleteFunc(remote.Sharing(all, list), func(c remote.Container) bool { return !c.Running() })
		if what == remote.ContainerRestart {
			return pc.ChangeContainers(ctx, pw, what, append(list, followers...))
		}
		if err := pc.ChangeContainers(ctx, pw, what, list); err != nil {
			return err
		}
		return pc.ChangeContainers(ctx, pw, remote.ContainerRestart, followers)
	})
}

// UpdateContainers fetches new images and makes the containers again. changed: these were left
// alone because their Compose file says something else than what is running; force takes the
// file as it is.
func (h *Household) UpdateContainers(ctx context.Context, id string, containers []string, force bool) (changed []remote.Container, err error) {
	err = h.on(id, func(pc remote.PC, pw string) error {
		changed = nil
		all, err := pc.Containers(ctx, pw)
		if err != nil {
			return err
		}
		projects := map[string][]remote.Container{}
		var order []string
		for _, c := range chosen(all, containers) {
			if !c.Renewable {
				continue
			}
			key := c.Project + "\n" + c.Dir + "\n" + c.Files
			if projects[key] == nil {
				order = append(order, key)
			}
			projects[key] = append(projects[key], c)
		}
		if len(order) == 0 {
			return errNoContainer
		}
		var errs []error
		for _, key := range order {
			list := projects[key]
			sharing := remote.Sharing(all, list)
			if i := slices.IndexFunc(sharing, func(c remote.Container) bool { return c.Project != list[0].Project || !c.Compose }); i >= 0 {
				err = fmt.Errorf(i18n.T("The container \"%s\" uses the network of one of these and would lose it. Please update them by hand."), sharing[i].Name)
			} else {
				err = pc.UpdateContainers(ctx, pw, list, sharing, force)
			}
			switch {
			case errors.Is(err, remote.ErrComposeChanged):
				changed = append(changed, list...)
			case isPasswordError(err):
				return err
			case err != nil:
				errs = append(errs, fmt.Errorf("%s: %w", list[0].Project, err))
			}
		}
		return errors.Join(errs...)
	})
	return changed, err
}
