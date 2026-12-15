package networkmanager

import (
	"context"
	"fmt"
	"sync/atomic"
)

type Options struct {
	Inspector Inspector
	ProtectedPorts []Reservation
}

// Manager coordinates host discovery and immutable infrastructure reservations.
// Host mutation is deliberately not available until transactional drivers are implemented.
type Manager struct {
	inspector Inspector
	protected []Reservation
}

func New(options Options) (*Manager, error) {
	inspector := options.Inspector
	if inspector == nil { inspector = HostInspector() }
	protected := append([]Reservation(nil), options.ProtectedPorts...)
	if err := ValidateContract(Contract{Reservations: protected}); err != nil {
		return nil, fmt.Errorf("invalid protected port configuration: %w", err)
	}
	return &Manager{inspector: inspector, protected: protected}, nil
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	if m == nil || m.inspector == nil { return Status{}, fmt.Errorf("network manager is not initialized") }
	host, err := m.inspector.Inspect(ctx)
	if err != nil { return Status{}, err }
	protected := append([]Reservation(nil), m.protected...)
	status := Status{Ready: true, ReadOnly: true, ProtectedPorts: protected, Host: host, Warnings: []string{}}
	if len(host.Interfaces) == 0 { status.Warnings = append(status.Warnings, "no network interfaces were discovered") }
	return status, nil
}

var defaultManager atomic.Pointer[Manager]

func SetDefault(manager *Manager) { defaultManager.Store(manager) }
func Default() *Manager { return defaultManager.Load() }
