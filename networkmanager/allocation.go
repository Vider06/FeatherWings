package networkmanager

import (
	"sort"
	"strconv"
)

// AllocationBinding describes one host-published server port.
type AllocationBinding struct {
	ServerID string
	Address string
	Port int
	Protocol Protocol
}

// PortConflict identifies an allocation that collides with protected infrastructure.
type PortConflict struct {
	ServerID string `json:"server_id,omitempty"`
	Address string `json:"address"`
	Port int `json:"port"`
	Protocol Protocol `json:"protocol"`
	ProtectedPort string `json:"protected_port"`
	Owner string `json:"owner,omitempty"`
}

// FindAllocationConflicts checks published allocation bindings against protected listeners.
func FindAllocationConflicts(reservations []Reservation, allocations []AllocationBinding) []PortConflict {
	conflicts := make([]PortConflict, 0)
	seen := make(map[string]struct{})
	for _, allocation := range allocations {
		if allocation.Port < 1 || allocation.Port > 65535 { continue }
		address := allocation.Address
		if address == "" { address = "0.0.0.0" }
		protocol := allocation.Protocol
		if protocol != ProtocolTCP && protocol != ProtocolUDP { continue }
		for _, reservation := range reservations {
			if !portsOverlap(reservation.Address, reservation.Port, reservation.Protocol, address, allocation.Port, protocol) { continue }
			key := allocation.ServerID + "|" + normalizeAddress(address) + "|" + string(protocol) + "|" + strconv.Itoa(allocation.Port) + "|" + reservation.Name
			if _, ok := seen[key]; ok { continue }
			seen[key] = struct{}{}
			conflicts = append(conflicts, PortConflict{ServerID: allocation.ServerID, Address: address, Port: allocation.Port, Protocol: protocol, ProtectedPort: reservation.Name, Owner: reservation.Owner})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].ServerID != conflicts[j].ServerID { return conflicts[i].ServerID < conflicts[j].ServerID }
		if conflicts[i].Port != conflicts[j].Port { return conflicts[i].Port < conflicts[j].Port }
		if conflicts[i].Protocol != conflicts[j].Protocol { return conflicts[i].Protocol < conflicts[j].Protocol }
		return conflicts[i].ProtectedPort < conflicts[j].ProtectedPort
	})
	return conflicts
}
