package networkmanager

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

type Inspector interface {
	Inspect(context.Context) (HostSnapshot, error)
}

type hostInspector struct{}

func HostInspector() Inspector {
	return hostInspector{}
}

// Inspect performs local, read-only discovery. It never executes host commands.
func (hostInspector) Inspect(ctx context.Context) (HostSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return HostSnapshot{}, err
	}

	hostname, _ := os.Hostname()
	snapshot := HostSnapshot{
		Hostname: hostname,
		OS: runtime.GOOS,
		Arch: runtime.GOARCH,
		CapturedAt: time.Now().UTC(),
		Interfaces: []Interface{},
		Tools: []Tool{},
	}

	interfaces, err := net.Interfaces()
	if err != nil {
		return HostSnapshot{}, fmt.Errorf("list network interfaces: %w", err)
	}
	for _, item := range interfaces {
		if err := ctx.Err(); err != nil {
			return HostSnapshot{}, err
		}
		entry := Interface{
			Name: item.Name,
			Index: item.Index,
			MTU: item.MTU,
			Flags: splitFlags(item.Flags.String()),
		}
		addresses, addressErr := item.Addrs()
		if addressErr == nil {
			for _, address := range addresses {
				entry.Addresses = append(entry.Addresses, address.String())
			}
			sort.Strings(entry.Addresses)
		}
		snapshot.Interfaces = append(snapshot.Interfaces, entry)
	}
	sort.Slice(snapshot.Interfaces, func(i, j int) bool {
		return snapshot.Interfaces[i].Name < snapshot.Interfaces[j].Name
	})

	for _, name := range []string{"ip", "iptables", "ip6tables", "nft", "ufw", "firewall-cmd", "docker"} {
		tool := Tool{Name: name}
		if path, lookupErr := exec.LookPath(name); lookupErr == nil {
			tool.Path = path
		}
		snapshot.Tools = append(snapshot.Tools, tool)
	}
	if err := ctx.Err(); err != nil { return HostSnapshot{}, err }
	return snapshot, nil
}

func splitFlags(flags string) []string {
	if strings.TrimSpace(flags) == "" {
		return nil
	}
	parts := strings.Fields(flags)
	sort.Strings(parts)
	return parts
}
