//go:build android

package tsnetbridge

import (
	"encoding/json"
	"net"
	"sync"

	"tailscale.com/net/netmon"
)

type androidInterface struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	Up        bool     `json:"up"`
	MTU       int      `json:"mtu"`
}

var androidNetworkState struct {
	sync.RWMutex
	interfaces string
}

func init() {
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
		androidNetworkState.RLock()
		raw := androidNetworkState.interfaces
		androidNetworkState.RUnlock()
		if raw == "" {
			return []netmon.Interface{}, nil
		}
		var injected []androidInterface
		if err := json.Unmarshal([]byte(raw), &injected); err != nil {
			return []netmon.Interface{}, nil
		}
		result := make([]netmon.Interface, 0, len(injected))
		for _, item := range injected {
			if !item.Up || item.Name == "" {
				continue
			}
			value := netmon.Interface{Interface: &net.Interface{Name: item.Name, MTU: item.MTU, Flags: net.FlagUp}}
			for _, address := range item.Addresses {
				_, network, err := net.ParseCIDR(address)
				if err == nil {
					value.AltAddrs = append(value.AltAddrs, network)
				}
			}
			if len(value.AltAddrs) > 0 {
				result = append(result, value)
			}
		}
		return result, nil
	})
}

func setAndroidNetwork(interfaces, interfaceName string) {
	androidNetworkState.Lock()
	androidNetworkState.interfaces = interfaces
	androidNetworkState.Unlock()
	netmon.UpdateLastKnownDefaultRouteInterface(interfaceName)
}

func (n *Node) networkChanged(interfaceName, interfaces string) {
	setAndroidNetwork(interfaces, interfaceName)
	n.mu.Lock()
	server := n.server
	n.mu.Unlock()
	if server != nil && server.Sys() != nil {
		if monitor := server.Sys().NetMon.Get(); monitor != nil {
			monitor.InjectEvent()
		}
	}
}
