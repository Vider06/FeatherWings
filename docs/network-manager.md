# FeatherWings Network Manager

The Network Manager coordinates node-level network discovery, protected infrastructure ports, public endpoint contracts, and future routing and firewall backends.

## Invariants

- A public address, hostname, protocol, and port form an endpoint's external identity.
- Internal target addresses and ports may change during an approved routing migration.
- Existing endpoints cannot be silently removed; removal requires explicit approval.
- Protected infrastructure ports cannot be removed or reassigned during reconciliation.
- Reservations are checked for collisions, including wildcard bind addresses.
- Discovery is read-only and does not execute host commands or mutate firewall state.

## Protected listeners

The daemon will register its configured API, SFTP, and enabled FastDL listeners as protected ports. These values come from the active daemon configuration, rather than assumptions about default port numbers.

## Implementation boundary

The initial core provides host inventory, a protected-port registry, and public-contract validation. The existing allocation firewall remains responsible for allocation rules and its FEATHER-ALLOC chains under Docker's DOCKER-USER chain.

No routing, NAT, tunnel, or firewall backend is applied by this initial read-only manager. Host-mutating drivers must provide plan, preflight, apply, health-check, and rollback operations before they can be enabled.
