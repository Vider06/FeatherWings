# FeatherWings Network Manager

The Network Manager is the node-level coordinator for host discovery, protected infrastructure listeners, allocation preflight, public endpoint identity, and transactional integrations with the existing FeatherProxy agent.

## Invariants

- Public address, hostname, protocol, and port form an endpoint's external identity.
- Internal targets, routes, relay choices, and overlay addresses may change only through an approved transaction.
- Existing public endpoint identities cannot be changed or removed implicitly.
- Protected infrastructure ports cannot be removed or reassigned by normal reconciliation.
- Reservations are checked for collisions, including wildcard bind addresses and IPv4/IPv6 family behavior.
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

Previously persisted reservations are retained when removed from YAML. Changing or removing one requires an explicit migration rather than silently making the port available to game-server allocations.

## Allocation conflicts

The manager converts each server host mapping into TCP and UDP bindings and compares them with protected listeners. Wings API, SFTP, FastDL, configured infrastructure ports, and every active FeatherProxy L4 listener are protected. New server creation and remote server-configuration synchronization are rejected with HTTP 409 when they introduce a protected-port conflict. New FeatherProxy listeners are also checked against existing server allocations before topology apply. Existing legacy conflicts are reported in node status and logs but do not prevent unrelated configuration updates.

## Host inventory

On Linux, the read-only inspector gathers interface metadata, IPv4/IPv6 addresses, routes, policy-routing rules, available firewall tools, iptables compatibility mode, active UFW/firewalld state, and Docker network/subnet metadata. Docker network inspection is batched. Host inventory is cached for five seconds and concurrent readers share the same in-flight scan.

FeatherProxy status is included when the agent is configured. The snapshot reports version, node identity, WireGuard mode, revision, capabilities, networks, and peers. It does not duplicate or directly mutate the agent's WireGuard interfaces.

## Transaction model

Host-mutating backends implement `Driver` with `Plan`, `Preflight`, `Apply`, `HealthCheck`, and `Rollback`. Every preflight completes before the first mutation. Drivers are applied in deterministic order; health checks run before the endpoint contract is committed. On failure, completed operations (including a partially applied failing driver that supplies a rollback token) are rolled back in reverse order.

The FeatherProxy topology driver is registered at Wings startup. The existing Panel request `PUT /api/featherproxy/topology` is intercepted and routed through the Network Manager. It verifies the live revision before applying, preserves peer public keys and public endpoints, network subnets and assigned server IPs, and public L4 listener identities. Internal mesh addresses, relay selection, keepalive, private proxy targets, and routing policy may change within those invariants.

FeatherProxy rollback restores the previous topology contents under a new monotonically increasing revision, then updates the persisted contract to the revision confirmed by the agent. If the agent cannot confirm rollback, the manager reports the error and does not claim that the node is synchronized.

The existing allocation firewall remains the active firewall reconciler and owns its `FEATHER-ALLOC` chains under Docker's `DOCKER-USER` chain when iptables is available. Native nftables, UFW, firewalld, standalone route/NAT mutation, and other tunnel drivers are not registered yet. The manager detects those host capabilities but does not write speculative rules into Docker-owned tables.

## API

- `GET /api/network/manager/status` returns host inventory, protected listeners, current endpoint contract, allocation conflicts, FeatherProxy status, and allocation-firewall status.
- `POST /api/network/manager/reconcile?dry_run=1` previews the existing allocation-firewall reconciliation.
- `POST /api/network/manager/reconcile` applies that existing allocation-firewall reconciliation.
- `PUT /api/featherproxy/topology` remains the Panel-facing topology endpoint, but is validated and applied transactionally by the Network Manager.

All endpoints are protected by the Wings node authorization middleware.

## Contract persistence

The endpoint contract is stored in `system.root_directory/network-contract.json`, written through a temporary file and atomic rename with mode `0600`. The file is schema-versioned and rejects symlinks, unknown fields, oversized content, trailing data, and invalid contracts.