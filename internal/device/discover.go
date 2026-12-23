package device

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

// Kind is the firmware on a clock.
type Kind string

const (
	KindStock  Kind = "stock"
	KindAwtrix Kind = "awtrix3"
	KindNG     Kind = "awtrixng"
)

// Info describes a clock found on the network. Locked means that the web login
// is on and Unlock must run first.
type Info struct {
	Host    string
	Kind    Kind
	Version string
	Name    string
	Locked  bool
	Login   Login
}

// lockedVersion is the Version of a locked clock, which does not tell its version.
const lockedVersion = "(login)"

// ErrNotClock means that the host answered, but it is not a TC001 clock.
var ErrNotClock = errors.New("not a TC001 clock")

// Identify asks host which firmware it runs. It sends no login, because Scan
// asks every host on the network.
func Identify(ctx context.Context, host string) (Info, error) {
	n := NewNG(host)
	n.HTTP.Timeout = 3 * time.Second
	st, err := n.State(ctx)
	if err == nil && st.BoardType == ngBoard {
		return Info{Host: host, Kind: KindNG, Version: st.Version, Name: st.Hostname}, nil
	}
	if login, ok := errors.AsType[LoginError](err); ok && login.Challenge == ngChallenge {
		return Info{Host: host, Kind: KindNG, Version: lockedVersion, Locked: true}, nil
	}
	a := NewAwtrix(host)
	a.HTTP.Timeout = 3 * time.Second
	if st, err := a.Stats(ctx); err == nil && st.Version != "" {
		return Info{Host: host, Kind: KindAwtrix, Version: st.Version, Name: st.UID}, nil
	}
	s := NewStock(host)
	s.HTTP.Timeout = 3 * time.Second
	page, err := s.get(ctx, "/")
	if err != nil {
		return Info{}, err
	}
	if !strings.Contains(page, "<title>Ulanzi Clock</title>") {
		return Info{}, ErrNotClock
	}
	about, err := s.About(ctx)
	if err != nil {
		return Info{}, err
	}
	return Info{Host: host, Kind: KindStock, Version: about.Version}, nil
}

// skippedInterfaces are name prefixes of virtual interfaces that Discover does not scan.
var skippedInterfaces = []string{"docker", "br-", "veth", "virbr", "tailscale", "lo", "vboxnet"}

// LocalSubnets returns the /24 networks of the IPv4 addresses on the physical interfaces.
func LocalSubnets() ([]netip.Prefix, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	seen := map[netip.Prefix]bool{}
	var out []netip.Prefix
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		skip := false
		for _, p := range skippedInterfaces {
			skip = skip || strings.HasPrefix(ifc.Name, p)
		}
		if skip {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil {
				continue
			}
			addr, _ := netip.AddrFromSlice(ipnet.IP.To4())
			p, _ := addr.Prefix(24)
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// SubnetHosts returns every host address of the subnets, without the network and broadcast addresses.
func SubnetHosts(subnets []netip.Prefix) []string {
	var hosts []string
	for _, p := range subnets {
		for a := p.Masked().Addr().Next(); p.Contains(a.Next()); a = a.Next() {
			hosts = append(hosts, a.String())
		}
	}
	return hosts
}

// Discover asks every host in parallel and returns the clocks that answer.
func Discover(ctx context.Context, hosts []string) []Info {
	work := make(chan string)
	var (
		mu    sync.Mutex
		found []Info
		wg    sync.WaitGroup
	)
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for h := range work {
				hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
				info, err := Identify(hctx, h)
				cancel()
				if err == nil {
					mu.Lock()
					found = append(found, info)
					mu.Unlock()
				}
			}
		}()
	}
	for _, h := range hosts {
		select {
		case work <- h:
		case <-ctx.Done():
		}
	}
	close(work)
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return found[i].Host < found[j].Host })
	return found
}

// Scan searches the /24 networks of this computer and returns every clock that answers.
func Scan(ctx context.Context) ([]Info, error) {
	subnets, err := LocalSubnets()
	if err != nil {
		return nil, err
	}
	return Discover(ctx, SubnetHosts(subnets)), nil
}
