package networkmanager

import (
	"time"

	"github.com/mythicalltd/featherwings/firewall/allocfw
)

type Protocol string

const (
	ProtocolTCP Protocol = "tcp"
	ProtocolUDP Protocol = "udp"
)

// Reservation protects a host listener from automatic allocation or reassignment.
type Reservation struct {
	Name string `json:"name"`
	Address string `json:"address"`
	Port int `json:"port"`
	Protocol Protocol `json:"protocol"`
	Owner string `json:"owner,omitempty"`
}

// EndpointIdentity is the public connection identity and must remain stable.
type EndpointIdentity struct {
	Address string `json:"address"`
	Port int `json:"port"`
	Protocol Protocol `json:"protocol"`
}

// Endpoint maps a stable public identity to a replaceable internal target.
type Endpoint struct {
	ID string `json:"id"`
	Public EndpointIdentity `json:"public"`
	TargetAddress string `json:"target_address"`
	TargetPort int `json:"target_port"`
}

type Contract struct {
	Reservations []Reservation `json:"reservations,omitempty"`
	Endpoints []Endpoint `json:"endpoints,omitempty"`
}

type Interface struct {
	Name string `json:"name"`
	Index int `json:"index"`
	MTU int `json:"mtu"`
	Flags []string `json:"flags,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
}

type Tool struct {
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
}

// HostSnapshot is a read-only inventory of host networking capabilities.
type HostSnapshot struct {
	Hostname string `json:"hostname,omitempty"`
	OS string `json:"os"`
	Arch string `json:"arch"`
	CapturedAt time.Time `json:"captured_at"`
	Interfaces []Interface `json:"interfaces"`
	Tools []Tool `json:"tools"`
}

type Status struct {
	Ready bool `json:"ready"`
	DiscoveryReadOnly bool `json:"discovery_read_only"`
	ProtectedPorts []Reservation `json:"protected_ports"`
	Host HostSnapshot `json:"host"`
	Warnings []string `json:"warnings,omitempty"`
	AllocationConflicts []PortConflict `json:"allocation_conflicts,omitempty"`
	AllocationFirewall *allocfw.Status `json:"allocation_firewall,omitempty"`
}
