package signaling

import (
	"net"
	"strings"
	"sync"
)

const maxDirectIPs = 8

var (
	directIPsProviderMu sync.RWMutex
	directIPsProvider   func() []DirectIP
)

func SetDirectIPsProvider(fn func() []DirectIP) {
	directIPsProviderMu.Lock()
	directIPsProvider = fn
	directIPsProviderMu.Unlock()
}

type DirectIPKind int

const (
	DirectIPLAN DirectIPKind = iota
	DirectIPOverlayV4
	DirectIPOverlayV6
	DirectIPP2P
	NetP2P = DirectIPP2P
)

type DirectIP struct {
	IP        net.IP
	Kind      DirectIPKind
	Interface string
}

var virtualBridgePrefixes = []string{
	"docker",
	"br-",
	"veth",
	"virbr",
	"vmnet",
	"vboxnet",
	"cni",
	"flannel",
	"podman",
	"kube-ipvs",
	"lxcbr",
	"lxdbr",
	"wsl",
}

var overlayInterfacePrefixes = []string{
	"tailscale",
	"wg",
	"zt",
	"nebula",
	"headscale",
}

func isVirtualBridge(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, p := range virtualBridgePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func isOverlayInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, p := range overlayInterfacePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

var p2pInterfacePrefixes = []string{
	"p2p-",
	"p2p0",
	"microsoft wi-fi direct",
	"wi-fi direct",
	"wfd",
}

func isP2PInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, p := range p2pInterfacePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func IsP2PIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	return ip4[0] == 192 && ip4[1] == 168 && ip4[2] == 49
}

func IsOverlayIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127
	}
	ip16 := ip.To16()
	if ip16 == nil {
		return false
	}
	return ip16[0]&0xfe == 0xfc
}

func classifyInterfaceIP(ip net.IP, ifaceName string) (DirectIPKind, bool) {
	if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return 0, false
	}
	if ip4 := ip.To4(); ip4 != nil {
		if IsP2PIP(ip4) || isP2PInterface(ifaceName) {
			return DirectIPP2P, true
		}
		if IsOverlayIP(ip4) || isOverlayInterface(ifaceName) {
			return DirectIPOverlayV4, true
		}
		return DirectIPLAN, true
	}
	if IsOverlayIP(ip) || isOverlayInterface(ifaceName) {
		return DirectIPOverlayV6, true
	}
	return 0, false
}

func rankDirectIPs(entries []DirectIP, limit int) []DirectIP {
	var p2p, lan, ov4, ov6 []DirectIP
	seen := make(map[string]bool)
	for _, e := range entries {
		if e.IP == nil {
			continue
		}
		key := e.IP.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		switch e.Kind {
		case DirectIPP2P:
			p2p = append(p2p, e)
		case DirectIPLAN:
			lan = append(lan, e)
		case DirectIPOverlayV4:
			ov4 = append(ov4, e)
		case DirectIPOverlayV6:
			ov6 = append(ov6, e)
		}
	}
	out := make([]DirectIP, 0, len(p2p)+len(lan)+len(ov4)+len(ov6))
	for _, group := range [][]DirectIP{p2p, lan, ov4, ov6} {
		for _, e := range group {
			if limit > 0 && len(out) >= limit {
				return out
			}
			out = append(out, e)
		}
	}
	return out
}

func DirectIPs() []DirectIP {
	directIPsProviderMu.RLock()
	provider := directIPsProvider
	directIPsProviderMu.RUnlock()
	if provider != nil {
		return rankDirectIPs(provider(), maxDirectIPs)
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var primary, fallback []DirectIP
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		bridge := isVirtualBridge(iface.Name)
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			kind, ok := classifyInterfaceIP(ipNet.IP, iface.Name)
			if !ok {
				continue
			}
			ip := ipNet.IP
			if ip4 := ip.To4(); ip4 != nil {
				ip = ip4
			}
			entry := DirectIP{IP: ip, Kind: kind, Interface: iface.Name}
			if bridge {
				fallback = append(fallback, entry)
			} else {
				primary = append(primary, entry)
			}
		}
	}
	if len(primary) == 0 {
		primary = fallback
	}
	return rankDirectIPs(primary, maxDirectIPs)
}

func DirectIPsForRelay() []DirectIP {
	all := DirectIPs()
	out := make([]DirectIP, 0, len(all))
	for _, e := range all {
		if e.IP == nil || e.IP.IsLinkLocalUnicast() || e.IP.IsLinkLocalMulticast() {
			continue
		}
		if e.Kind == DirectIPP2P || IsP2PIP(e.IP) {
			continue
		}
		out = append(out, e)
	}
	return out
}
