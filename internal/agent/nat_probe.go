package agent

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/pion/stun/v3"

	"github.com/haoxin/boxfleet/internal/model"
)

const (
	natProbeRefreshInterval = time.Hour
	natProbePacketTimeout   = 2 * time.Second
)

// Verified public RFC 5780 STUN servers (returning public OTHER-ADDRESS with
// alternate IP/port) followed by global basic STUN fallbacks.
var (
	defaultIPv4STUNServers = []string{
		"stun.nextcloud.com:3478",
		"stun.sipgate.net:3478",
		"stun.easybell.de:3478",
		"stun.cloudflare.com:3478",
		"stun.l.google.com:19302",
	}
	defaultIPv6STUNServers = []string{
		"stun.nextcloud.com:3478",
		"stun.cloudflare.com:3478",
		"stun.l.google.com:19302",
	}
)

const (
	natMappingEndpointIndependent   = "endpoint_independent"
	natMappingAddressDependent      = "address_dependent"
	natMappingAddressPortDependent  = "address_port_dependent"
	natFilteringEndpointIndependent = "endpoint_independent"
	natFilteringAddressDependent    = "address_dependent"
	natFilteringAddressPortDependent = "address_port_dependent"
)

const (
	natTypeOpenInternet       = "open_internet"
	natTypeSymmetricFirewall  = "symmetric_firewall"
	natTypeFullCone           = "full_cone"
	natTypeRestrictedCone     = "restricted_cone"
	natTypePortRestrictedCone = "port_restricted_cone"
	natTypeConeNAT            = "cone_nat"
	natTypeSymmetric          = "symmetric"
	natTypeNAT                = "nat"
	natTypeUDPBlocked         = "udp_blocked"
	natTypeUnavailable        = "unavailable"
)

// changeRequestAttr encodes RFC 5780 CHANGE-REQUEST flags (bit 2 = change IP, bit 1 = change port).
type changeRequestAttr uint32

const (
	changeIPFlag   changeRequestAttr = 0x04
	changePortFlag changeRequestAttr = 0x02
)

func (c changeRequestAttr) AddTo(m *stun.Message) error {
	v := uint32(c)
	m.Add(stun.AttrChangeRequest, []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
	return nil
}

type natProbeCache struct {
	mu      sync.Mutex
	profile *model.NodeNATProfile
	lastRun time.Time
	running bool
}

func (c *natProbeCache) latest() *model.NodeNATProfile {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.profile == nil {
		return nil
	}
	cp := *c.profile
	if c.profile.IPv4 != nil {
		v4 := *c.profile.IPv4
		cp.IPv4 = &v4
	}
	if c.profile.IPv6 != nil {
		v6 := *c.profile.IPv6
		cp.IPv6 = &v6
	}
	return &cp
}

// maybeTriggerRefresh starts a non-blocking background RFC 5780 probe when no
// probe has run yet or the cached result is older than natProbeRefreshInterval.
func (c *natProbeCache) maybeTriggerRefresh(ctx context.Context) {
	c.mu.Lock()
	if c.running || (!c.lastRun.IsZero() && time.Since(c.lastRun) < natProbeRefreshInterval) {
		c.mu.Unlock()
		return
	}
	c.running = true
	c.mu.Unlock()

	go func() {
		probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		result := runNodeNATProbe(probeCtx)
		c.mu.Lock()
		c.profile = &result
		c.lastRun = time.Now()
		c.running = false
		c.mu.Unlock()
	}()
}

func runNodeNATProbe(ctx context.Context) model.NodeNATProfile {
	localIPs := collectLocalInterfaceIPs()
	var wg sync.WaitGroup
	var v4, v6 *model.NATFamilyProbe
	wg.Add(2)
	go func() {
		defer wg.Done()
		v4 = probeNATFamily(ctx, "udp4", defaultIPv4STUNServers, localIPs)
	}()
	go func() {
		defer wg.Done()
		v6 = probeNATFamily(ctx, "udp6", defaultIPv6STUNServers, localIPs)
	}()
	wg.Wait()
	return model.NodeNATProfile{
		ProbedAt: time.Now().UTC().Format(time.RFC3339),
		IPv4:     v4,
		IPv6:     v6,
	}
}

func collectLocalInterfaceIPs() map[netip.Addr]bool {
	out := make(map[netip.Addr]bool)
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		if addr, ok := netip.AddrFromSlice(ipNet.IP); ok {
			out[addr.Unmap()] = true
		}
	}
	return out
}

func isPublicSTUNAddr(ip net.IP, port int) bool {
	if ip == nil || port <= 0 || port > 65535 {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	return addr.IsGlobalUnicast() && !addr.IsPrivate() && !addr.IsLoopback() && !addr.IsLinkLocalUnicast()
}

func classifyNATType(direct bool, mapping, filtering string) string {
	if direct {
		if filtering == natFilteringAddressDependent || filtering == natFilteringAddressPortDependent {
			return natTypeSymmetricFirewall
		}
		return natTypeOpenInternet
	}
	switch mapping {
	case natMappingEndpointIndependent:
		switch filtering {
		case natFilteringEndpointIndependent:
			return natTypeFullCone
		case natFilteringAddressDependent:
			return natTypeRestrictedCone
		case natFilteringAddressPortDependent:
			return natTypePortRestrictedCone
		default:
			return natTypeConeNAT
		}
	case natMappingAddressDependent, natMappingAddressPortDependent:
		return natTypeSymmetric
	default:
		return natTypeNAT
	}
}

func extractMappedAddr(resp *stun.Message) (net.IP, int, bool) {
	var xm stun.XORMappedAddress
	if err := xm.GetFrom(resp); err == nil && xm.IP != nil && xm.Port > 0 {
		return xm.IP, xm.Port, true
	}
	var ma stun.MappedAddress
	if err := ma.GetFrom(resp); err == nil && ma.IP != nil && ma.Port > 0 {
		return ma.IP, ma.Port, true
	}
	return nil, 0, false
}

func extractOtherAddr(resp *stun.Message) (net.IP, int, bool) {
	var oa stun.OtherAddress
	if err := oa.GetFrom(resp); err == nil && isPublicSTUNAddr(oa.IP, oa.Port) {
		return oa.IP, oa.Port, true
	}
	var ca stun.MappedAddress
	if err := ca.GetFromAs(resp, stun.AttrChangedAddress); err == nil && isPublicSTUNAddr(ca.IP, ca.Port) {
		return ca.IP, ca.Port, true
	}
	return nil, 0, false
}

func stunRoundTrip(ctx context.Context, conn net.PacketConn, dst *net.UDPAddr, req *stun.Message, timeout time.Duration) (*stun.Message, error) {
	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if _, err := conn.WriteTo(req.Raw, dst); err != nil {
		return nil, err
	}
	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return nil, err
		}
		var resp stun.Message
		resp.Raw = append([]byte(nil), buf[:n]...)
		if err := resp.Decode(); err != nil {
			continue
		}
		if resp.TransactionID != req.TransactionID {
			continue
		}
		return &resp, nil
	}
}

func hasLocalFamily(localIPs map[netip.Addr]bool, wantV6 bool) bool {
	for addr := range localIPs {
		if !addr.IsGlobalUnicast() {
			continue
		}
		if wantV6 && addr.Is6() {
			return true
		}
		if !wantV6 && addr.Is4() {
			return true
		}
	}
	return false
}

func probeNATFamily(ctx context.Context, network string, servers []string, localIPs map[netip.Addr]bool) *model.NATFamilyProbe {
	wantV6 := network == "udp6"
	conn, err := net.ListenPacket(network, ":0")
	if err != nil {
		return &model.NATFamilyProbe{
			Available: false,
			NATType:   natTypeUnavailable,
			Error:     err.Error(),
		}
	}
	defer conn.Close()

	var (
		primaryAddr *net.UDPAddr
		primaryName string
		mappedIP    net.IP
		mappedPort  int
		otherIP     net.IP
		otherPort   int
		hasOther    bool
		anyResolved bool
		lastErr     error
	)

	// Try servers in order; stop at the first server returning a valid mapped
	// address AND public OTHER-ADDRESS, keeping a basic-STUN fallback if none
	// of the RFC 5780 servers respond.
	for _, server := range servers {
		if ctx.Err() != nil {
			break
		}
		udpAddr, err := net.ResolveUDPAddr(network, server)
		if err != nil {
			lastErr = err
			continue
		}
		anyResolved = true
		req, err := stun.Build(stun.TransactionID, stun.BindingRequest)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := stunRoundTrip(ctx, conn, udpAddr, req, natProbePacketTimeout)
		if err != nil {
			lastErr = err
			continue
		}
		ip, port, ok := extractMappedAddr(resp)
		if !ok {
			lastErr = errors.New("stun response missing mapped address")
			continue
		}
		oIP, oPort, oOK := extractOtherAddr(resp)
		if mappedIP == nil || oOK {
			primaryAddr = udpAddr
			primaryName = server
			mappedIP = ip
			mappedPort = port
			otherIP = oIP
			otherPort = oPort
			hasOther = oOK
		}
		if oOK {
			break
		}
	}

	if mappedIP == nil {
		if !anyResolved || !hasLocalFamily(localIPs, wantV6) {
			return &model.NATFamilyProbe{
				Available: false,
				NATType:   natTypeUnavailable,
			}
		}
		errMsg := ""
		if lastErr != nil {
			errMsg = lastErr.Error()
		}
		return &model.NATFamilyProbe{
			Available: false,
			NATType:   natTypeUDPBlocked,
			Error:     errMsg,
		}
	}

	mappedAddr, _ := netip.AddrFromSlice(mappedIP)
	mappedAddr = mappedAddr.Unmap()
	localPort := 0
	if laddr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		localPort = laddr.Port
	}
	direct := mappedAddr.IsValid() && localIPs[mappedAddr] && (localPort == 0 || localPort == mappedPort)

	var mapping, filtering string
	if hasOther && primaryAddr != nil {
		// Mapping behavior (RFC 5780 §4.3)
		if direct {
			mapping = natMappingEndpointIndependent
		} else {
			altIPSamePort := &net.UDPAddr{IP: otherIP, Port: primaryAddr.Port}
			if req2, err := stun.Build(stun.TransactionID, stun.BindingRequest); err == nil {
				if resp2, err := stunRoundTrip(ctx, conn, altIPSamePort, req2, natProbePacketTimeout); err == nil {
					if ip2, port2, ok := extractMappedAddr(resp2); ok {
						if ip2.Equal(mappedIP) && port2 == mappedPort {
							mapping = natMappingEndpointIndependent
						} else {
							altIPAltPort := &net.UDPAddr{IP: otherIP, Port: otherPort}
							if req3, err := stun.Build(stun.TransactionID, stun.BindingRequest); err == nil {
								if resp3, err := stunRoundTrip(ctx, conn, altIPAltPort, req3, natProbePacketTimeout); err == nil {
									if ip3, port3, ok := extractMappedAddr(resp3); ok {
										if ip3.Equal(ip2) && port3 == port2 {
											mapping = natMappingAddressDependent
										} else {
											mapping = natMappingAddressPortDependent
										}
									}
								}
							}
						}
					}
				}
			}
		}

		// Filtering behavior (RFC 5780 §4.4)
		if reqF2, err := stun.Build(stun.TransactionID, stun.BindingRequest, changeIPFlag|changePortFlag); err == nil {
			if _, err := stunRoundTrip(ctx, conn, primaryAddr, reqF2, natProbePacketTimeout); err == nil {
				filtering = natFilteringEndpointIndependent
			} else if reqF3, err := stun.Build(stun.TransactionID, stun.BindingRequest, changePortFlag); err == nil {
				if _, err := stunRoundTrip(ctx, conn, primaryAddr, reqF3, natProbePacketTimeout); err == nil {
					filtering = natFilteringAddressDependent
				} else {
					filtering = natFilteringAddressPortDependent
				}
			}
		}
	}

	return &model.NATFamilyProbe{
		Available:  true,
		Direct:     direct,
		NATType:    classifyNATType(direct, mapping, filtering),
		Mapping:    mapping,
		Filtering:  filtering,
		PublicIP:   mappedAddr.String(),
		PublicPort: mappedPort,
		STUNServer: primaryName,
	}
}
