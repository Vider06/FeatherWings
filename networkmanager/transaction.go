package networkmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

// Change describes a planned host-network mutation. It is descriptive only; drivers own execution.
type Change struct {
	Resource string `json:"resource"`
	Action string `json:"action"`
	Before string `json:"before,omitempty"`
	After string `json:"after,omitempty"`
	Risk string `json:"risk,omitempty"`
}

type DriverPlan struct {
	Driver string `json:"driver"`
	Changes []Change `json:"changes"`
	Warnings []string `json:"warnings,omitempty"`
	Opaque json.RawMessage `json:"opaque,omitempty"`
}

type RollbackToken []byte

// Driver must implement every safety phase before it can participate in a transaction.
type Driver interface {
	Name() string
	Plan(context.Context, Contract, Contract) (DriverPlan, error)
	Preflight(context.Context, DriverPlan) error
	Apply(context.Context, DriverPlan) (RollbackToken, error)
	HealthCheck(context.Context, Contract) error
	Rollback(context.Context, DriverPlan, RollbackToken) error
}

type PreparedTransaction struct {
	ID string `json:"id"`
	Previous Contract `json:"previous"`
	Desired Contract `json:"desired"`
	DriverPlans []DriverPlan `json:"drivers"`
	Changes []Change `json:"changes"`
	Warnings []string `json:"warnings,omitempty"`
}

type TransactionResult struct {
	TransactionID string `json:"transaction_id"`
	AppliedDrivers []string `json:"applied_drivers"`
	RolledBackDrivers []string `json:"rolled_back_drivers"`
	RollbackErrors []string `json:"rollback_errors,omitempty"`
	Committed bool `json:"committed"`
}

type Coordinator struct { drivers []Driver }

func NewCoordinator(drivers ...Driver) (*Coordinator, error) {
	seen := make(map[string]struct{}, len(drivers))
	copyDrivers := append([]Driver(nil), drivers...)
	for _, driver := range copyDrivers {
		if driver == nil { return nil, fmt.Errorf("network driver cannot be nil") }
		name := driver.Name()
		if name == "" { return nil, fmt.Errorf("network driver name cannot be empty") }
		if _, exists := seen[name]; exists { return nil, fmt.Errorf("duplicate network driver %q", name) }
		seen[name] = struct{}{}
	}
	sort.Slice(copyDrivers, func(i, j int) bool { return copyDrivers[i].Name() < copyDrivers[j].Name() })
	return &Coordinator{drivers: copyDrivers}, nil
}

// Prepare validates endpoint invariants and asks every driver for a plan. It never mutates the host.
func (c *Coordinator) Prepare(ctx context.Context, previous, desired Contract, allowedRemovals []string) (PreparedTransaction, error) {
	if c == nil { return PreparedTransaction{}, fmt.Errorf("network transaction coordinator is not initialized") }
	if err := ValidateTransition(previous, desired, allowedRemovals); err != nil { return PreparedTransaction{}, err }
	transaction := PreparedTransaction{Previous: previous, Desired: desired, DriverPlans: []DriverPlan{}, Changes: []Change{}, Warnings: []string{}}
	for _, driver := range c.drivers {
		if err := ctx.Err(); err != nil { return PreparedTransaction{}, err }
		plan, err := driver.Plan(ctx, previous, desired)
		if err != nil { return PreparedTransaction{}, fmt.Errorf("plan %s: %w", driver.Name(), err) }
		if plan.Driver != "" && plan.Driver != driver.Name() { return PreparedTransaction{}, fmt.Errorf("driver %s returned plan for %s", driver.Name(), plan.Driver) }
		plan.Driver = driver.Name()
		transaction.DriverPlans = append(transaction.DriverPlans, plan)
		transaction.Changes = append(transaction.Changes, plan.Changes...)
		transaction.Warnings = append(transaction.Warnings, plan.Warnings...)
	}
	return transaction, nil
}

// Execute applies a prepared transaction. All preflight steps complete before any mutation begins.
func (c *Coordinator) Execute(ctx context.Context, transaction PreparedTransaction) (TransactionResult, error) {
	result := TransactionResult{TransactionID: transaction.ID, AppliedDrivers: []string{}, RolledBackDrivers: []string{}, RollbackErrors: []string{}}
	if c == nil { return result, fmt.Errorf("network transaction coordinator is not initialized") }
	if len(transaction.DriverPlans) != len(c.drivers) { return result, fmt.Errorf("prepared transaction driver set does not match coordinator") }
	for i, driver := range c.drivers {
		if transaction.DriverPlans[i].Driver != driver.Name() { return result, fmt.Errorf("prepared transaction driver order mismatch at %d", i) }
		if err := ctx.Err(); err != nil { return result, err }
		if err := driver.Preflight(ctx, transaction.DriverPlans[i]); err != nil { return result, fmt.Errorf("preflight %s: %w", driver.Name(), err) }
	}

	type applied struct { driver Driver; plan DriverPlan; token RollbackToken }
	completed := make([]applied, 0, len(c.drivers))
	rollback := func(cause error) error {
		for i := len(completed)-1; i >= 0; i-- {
			item := completed[i]
			rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			err := item.driver.Rollback(rollbackCtx, item.plan, item.token)
			cancel()
			if err != nil { result.RollbackErrors = append(result.RollbackErrors, item.driver.Name()+": "+err.Error()) } else { result.RolledBackDrivers = append(result.RolledBackDrivers, item.driver.Name()) }
		}
		if len(result.RollbackErrors) > 0 { return errors.Join(cause, fmt.Errorf("rollback failures: %v", result.RollbackErrors)) }
		return cause
	}

	for i, driver := range c.drivers {
		if err := ctx.Err(); err != nil { return result, rollback(err) }
		token, err := driver.Apply(ctx, transaction.DriverPlans[i])
		if len(token) > 0 || err == nil { completed = append(completed, applied{driver: driver, plan: transaction.DriverPlans[i], token: token}) }
		if err != nil { result.AppliedDrivers = append(result.AppliedDrivers, driver.Name()); return result, rollback(fmt.Errorf("apply %s: %w", driver.Name(), err)) }
		result.AppliedDrivers = append(result.AppliedDrivers, driver.Name())
	}
	for _, driver := range c.drivers {
		if err := ctx.Err(); err != nil { return result, rollback(err) }
		if err := driver.HealthCheck(ctx, transaction.Desired); err != nil { return result, rollback(fmt.Errorf("health check %s: %w", driver.Name(), err)) }
	}
	result.Committed = true
	return result, nil
}
