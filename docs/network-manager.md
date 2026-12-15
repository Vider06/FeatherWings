# FeatherWings Network Manager

The Network Manager is the node-level coordinator for network discovery, protected infrastructure listeners, allocation conflict detection, public endpoint identity, and future transactional routing/firewall drivers.

## Invariants

- Public address, hostname, protocol, and port are an endpoint's external identity.
- Internal target addresses and ports may change only through an approved transaction.
- Existing endpoints cannot be silently removed or have their public identity changed.
- Protected infrastructure ports cannot be removed or reassigned by normal reconciliation.
- Reservations are checked for collisions, including wildcard bind addresses.
- Discovery never writes routes, links, tunnels, firewall rules, Docker configuration, or DNS records.

## Protected listeners

Wings registers its active API listener, SFTP listener, and enabled FastDL listener from the loaded configuration. Additional host listeners can be reserved in `system.network_manager.protected_ports`:

```yaml
system:
  network_manager:
    protected_ports:
      - name: metrics-exporter
        address: 127.0.0.1
        port: 9100
        protocol: tcp
        owner: node-monitoring
```

Previously persisted reservations are retained when removed from the YAML file. Changing or removing one requires an explicit migration rather than silently making the port available to game-server allocations.

## Allocation conflicts

The manager compares current server allocation bindings (TCP and UDP) with protected listeners. Conflicts are returned by the node status API and logged when the allocation set changes. This detection does not automatically rewrite existing allocations or stop servers; a panel-side preflight and remediation workflow is required before enforcement can safely become mandatory.

## Host inventory

On Linux, the read-only inspector gathers interface metadata, IPv4/IPv6 addresses, routes, policy-routing rules, available firewall tools, iptables compatibility mode, active UFW/firewalld state, and Docker network/subnet metadata. Docker network inspection is batched. Host inventory is cached for five seconds and concurrent readers share the same in-flight scan.

## Transaction model

Host-mutating backends must implement `Driver` with `Plan`, `Preflight`, `Apply`, `HealthCheck`, and `Rollback`. The coordinator preflights every driver before the first mutation, applies changes in deterministic order, verifies health, then commits the endpoint contract. If a driver or contract commit fails, completed operations (including a partially applied failing driver that supplies a rollback token) are rolled back in reverse order.

The current implementation provides the coordinator and contract store, but does not yet register an automatic route, NAT, tunnel, nftables, UFW, or firewalld mutation driver. The existing allocation firewall remains the active firewall reconciler and owns its `FEATHER-ALLOC` chains under Docker's `DOCKER-USER` chain when iptables is available.

## API

- `GET /api/network/manager/status` returns host inventory, protected listeners, current endpoint contract, allocation conflicts, and allocation-firewall status.
- `POST /api/network/manager/reconcile?dry_run=1` previews the existing allocation firewall reconciliation.
- `POST /api/network/manager/reconcile` applies that existing allocation firewall reconciliation.

All endpoints are protected by the Wings node authorization middleware.

## Contract persistence

The endpoint contract is stored in `system.root_directory/network-contract.json`, written through a temporary file and atomic rename with mode `0600`. The file is schema-versioned and rejects symlinks, unknown fields, oversized content, and invalid contracts.