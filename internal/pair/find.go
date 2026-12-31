package pair

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Find looks for PCs that show a code right now. It asks every address of the own private
// networks on Port: that needs neither a search service nor an open port on this PC. Large
// networks are only searched near the own address.
func Find(ctx context.Context) []string { return find(ctx, protocolV1) }

func find(ctx context.Context, protocol string) []string {
	var targets []string
	for _, p := range ownNetworks() {
		targets = append(targets, neighbours(p)...)
	}
	slices.Sort(targets)
	return ask(ctx, slices.Compact(targets), Port, protocol)
}

func ask(ctx context.Context, targets []string, port int, protocol string) []string {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var found []string
	slots := make(chan struct{}, 256)
	for _, t := range targets {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			c, err := dial(ctx, net.JoinHostPort(t, strconv.Itoa(port)), 2500*time.Millisecond, protocol)
			if err != nil {
				return
			}
			c.Close()
			mu.Lock()
			found = append(found, t)
			mu.Unlock()
		})
	}
	wg.Wait()
	slices.Sort(found)
	return found
}

// ownNetworks: private IPv4 addresses of this PC with their networks.
func ownNetworks() []netip.Prefix {
	var list []netip.Prefix
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
				list = append(list, p)
			}
		}
	}
	return list
}

// neighbours: the other addresses of a network, at most the 254 around the own one.
func neighbours(p netip.Prefix) []string {
	around := netip.PrefixFrom(p.Addr(), max(p.Bits(), 24)).Masked()
	var list []string
	for a := around.Addr(); around.Contains(a); a = a.Next() {
		if a != p.Addr() {
			list = append(list, a.String())
		}
	}
	return list
}

// ownAddresses: where the main PC finds this PC, best the one that leads to the internet.
func ownAddresses() []string {
	// UDP: this only looks up the route, nothing is sent
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		defer c.Close()
		if a := c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(); a.IsPrivate() {
			return []string{a.String()}
		}
	}
	var list []string
	for _, p := range ownNetworks() {
		list = append(list, p.Addr().String())
	}
	return list
}
