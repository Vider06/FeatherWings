package networkmanager

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/mythicalltd/featherwings/firewall/allocfw
)

type Options struct {
	Inspector Inspector
	ProtectedPorts []Reservation
	AllocationFirewall *allocfw.Reconciler
	Allocations func() []AllocationBinding
}

// Manager coordinates host discovery and immutable infrastructure reservations.
// Host mutation is deliberately not available until transactional drivers are implemented.
type Manager struct {
	inspector Inspector
	protected []Reservation
	allocationFirewall *allocfw.Reconciler
	allocations func() []AllocationBinding
}

func New(options Options) (*Manager, error) {
	inspector := options.Inspector
	if inspector == nil {
		inspector = HostInspector()
	}

	protected := append([]Reservation(nil), options.ProtectedPorts...)
	if err := ValidateContract(Contract{Reservations: protected}); err != nil {
		return nil, fmt.Errorf("invalid protected port configuration: %w", err)
	}

	return &Manager{
		inspector: inspector,
		protected: protected,
		allocationFirewall: options.AllocationFirewall,
		allocations: options.Allocations,
	}, nil
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	if m == nil || m.inspector == nil {
		return Status{}, fmt.Errorf("network manager is not initialized")
	}

	host, err := m.inspector.Inspect(ctx)
	if err != nil {
		return Status{}, err
	}

	protected := append([]Reservation(nil), m.protected...)
	status := Status{
		Ready: true,
		DiscoveryReadOnly: true,
		ProtectedPorts: protected,
		Host: host,
		Warnings: []string{},
	}
	if len(host.Interfaces) == 0 {
		status.Warnings = append(status.Warnings, "no network interfaces were discovered")
	}
	status.AllocationConflicts = m.CheckAllocationConflicts()
	if len(status.AllocationConflicts) > 0 {
		status.Warnings = append(status.Warnings, fmt.Sprintf("%d server allocation(s) conflict with protected infrastructure ports", len(status.AllocationConflicts)))
	}
	if m.allocationFirewall != nil {
		firewallStatus := m.allocationFirewall.Status(ctx)
		status.AllocationFirewall = &firewallStatus
	}
	return status, nil
}

// CheckAllocationConflicts compares current server host bindings with protected listeners.
func (m *Manager) CheckAllocationConflicts() []PortConflict {
	if m == nil || m.allocations == nil { return []PortConflict{} }
	return FindAllocationConflicts(m.protected, m.allocations())
}

// ReconcileAllocationFirewall delegates to the existing allocation firewall reconciler.
// The Network Manager does not maintain a second firewall implementation.
func (m *Manager) ReconcileAllocationFirewall(ctx context.Context, dryRun bool) (allocfw.Plan, error) {
	if m == nil || m.allocationFirewall == nil {
		return allocfw.Plan{}, fmt.Errorf("allocation firewall is not initialized")
	}
	return m.allocationFirewall.Reconcile(ctx, dryRun)
}

var defaultManager atomic.Pointer[Manager]

func SetDefault(manager *Manager) {
	defaultManager.Store(manager)
}

func Default() *Manager {
	return defaultManager.Load()
}
