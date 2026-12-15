package networkmanager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mythicalltd/featherwings/internal/featherproxy"
)

type fakeTopologyAgent struct {
	mu sync.Mutex
	raw []byte
	puts int
	systemCalls int
	failSystemCall int
}

func (f *fakeTopologyAgent) System(context.Context) (*featherproxy.System, error) {
	f.mu.Lock(); defer f.mu.Unlock()
	f.systemCalls++
	var topology struct { Revision uint64 `json:"revision"` }
	if err := json.Unmarshal(f.raw, &topology); err != nil { return nil, err }
	revision := topology.Revision
	if f.systemCalls == f.failSystemCall { revision++ }
	return &featherproxy.System{Revision: revision, Capabilities: map[string]bool{"private_networks": true}}, nil
}

func (f *fakeTopologyAgent) Do(_ context.Context, method, path string, _ url.Values, body io.Reader) (*http.Response, error) {
	f.mu.Lock(); defer f.mu.Unlock()
	status := http.StatusOK
	responseBody := `{"success":true}`
	switch {
	case method == http.MethodGet && path == "/api/v1/topology": responseBody = string(f.raw)
	case method == http.MethodPut && path == "/api/v1/topology":
		data, err := io.ReadAll(body); if err != nil { return nil, err }
		f.raw = append([]byte(nil), data...); f.puts++
	default: status = http.StatusNotFound; responseBody = `{"error":"not found"}`
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(responseBody)), Header: http.Header{"Content-Type": []string{"application/json"}}}, nil
}

func topologyFixture(revision uint64, meshIP, publicKey, listen, target string) []byte {
	return []byte(`{"revision":` + strconv.FormatUint(revision, 10) + `,"mesh":{"subnet":"10.250.0.0/16"},"peers":[{"id":"node-a","public_key":"` + publicKey + `","mesh_ip":"` + meshIP + `","endpoint":"198.51.100.10:51820"}],"networks":[{"id":"private-a","name":"Private A","subnet":"10.20.0.0/24","slices":{"node-a":"10.20.0.0/24"},"policy":"allow","members":[{"server_uuid":"server-a","node_id":"node-a","ip":"10.20.0.10"}]}],"proxies":[{"id":"proxy-a","node_id":"node-a","protocol":"tcp","listen":"203.0.113.10:25565","target":"` + target + `"}]}`)
}

func TestFeatherProxyTopologyValidationAllowsInternalRouteChanges(t *testing.T) {
	previous, err := decodeFeatherProxyTopology(topologyFixture(1, "10.250.0.1", "node-key", "203.0.113.10:25565", "10.20.0.10:25565")); if err != nil { t.Fatal(err) }
	desired, err := decodeFeatherProxyTopology(topologyFixture(2, "10.250.0.2", "node-key", "203.0.113.10:25565", "10.20.0.11:25565")); if err != nil { t.Fatal(err) }
	if err := validateFeatherProxyTopologyTransition(previous, desired); err != nil { t.Fatalf("internal peer and proxy target changes should be allowed: %v", err) }
}

func TestFeatherProxyTopologyValidationRejectsPublicPeerAndListenerChanges(t *testing.T) {
	previous, err := decodeFeatherProxyTopology(topologyFixture(1, "10.250.0.1", "node-key", "203.0.113.10:25565", "10.20.0.10:25565")); if err != nil { t.Fatal(err) }
	desired, err := decodeFeatherProxyTopology(topologyFixture(2, "10.250.0.2", "different-key", "203.0.113.10:25565", "10.20.0.11:25565")); if err != nil { t.Fatal(err) }
	if err := validateFeatherProxyTopologyTransition(previous, desired); err == nil { t.Fatal("expected peer public-key change to be rejected") }
	desired, err = decodeFeatherProxyTopology(topologyFixture(2, "10.250.0.2", "node-key", "203.0.113.11:25565", "10.20.0.11:25565")); if err != nil { t.Fatal(err) }
	if err := validateFeatherProxyTopologyTransition(previous, desired); err == nil { t.Fatal("expected public proxy listener change to be rejected") }
}

func TestFeatherProxyTopologyDriverAppliesAndVerifiesRevision(t *testing.T) {
	initial := topologyFixture(1, "10.250.0.1", "node-key", "203.0.113.10:25565", "10.20.0.10:25565")
	desiredRaw := topologyFixture(2, "10.250.0.2", "node-key", "203.0.113.10:25565", "10.20.0.11:25565")
	agent := &fakeTopologyAgent{raw: initial}
	driver := NewFeatherProxyTopologyDriver(agent)
	previous := Contract{}
	desired := Contract{FeatherProxyTopology: desiredRaw}
	coordinator, err := NewCoordinator(driver); if err != nil { t.Fatal(err) }
	prepared, err := coordinator.Prepare(context.Background(), previous, desired, nil); if err != nil { t.Fatal(err) }
	result, err := coordinator.Execute(context.Background(), prepared); if err != nil { t.Fatal(err) }
	if !result.Committed || agent.puts != 1 { t.Fatalf("expected one committed topology update, result=%+v puts=%d", result, agent.puts) }
	if !equalJSON(agent.raw, desiredRaw) { t.Fatalf("agent topology does not match desired document: %s", agent.raw) }
}

func TestFeatherProxyTopologyDriverRejectsOutOfBandRevision(t *testing.T) {
	agent := &fakeTopologyAgent{raw: topologyFixture(1, "10.250.0.1", "node-key", "203.0.113.10:25565", "10.20.0.10:25565")}
	driver := NewFeatherProxyTopologyDriver(agent)
	desired := Contract{FeatherProxyTopology: topologyFixture(2, "10.250.0.2", "node-key", "203.0.113.10:25565", "10.20.0.11:25565")}
	plan, err := driver.Plan(context.Background(), Contract{}, desired); if err != nil { t.Fatal(err) }
	agent.raw = topologyFixture(2, "10.250.0.1", "node-key", "203.0.113.10:25565", "10.20.0.10:25565")
	if err := driver.Preflight(context.Background(), plan); err == nil { t.Fatal("expected stale preflight to be rejected") }
}

func TestFeatherProxyTopologyDriverRollbackUsesNewRevisionAndRecoversContract(t *testing.T) {
	initial := topologyFixture(1, "10.250.0.1", "node-key", "203.0.113.10:25565", "10.20.0.10:25565")
	desiredRaw := topologyFixture(2, "10.250.0.2", "node-key", "203.0.113.10:25565", "10.20.0.11:25565")
	agent := &fakeTopologyAgent{raw: initial, failSystemCall: 3}
	driver := NewFeatherProxyTopologyDriver(agent)
	store, err := NewFileContractStore(filepath.Join(t.TempDir(), "contract.json")); if err != nil { t.Fatal(err) }
	manager, err := New(Options{Store: store, Drivers: []Driver{driver}}); if err != nil { t.Fatal(err) }
	_, err = manager.ApplyFeatherProxyTopology(context.Background(), desiredRaw)
	if err == nil { t.Fatal("expected injected post-apply health check failure") }
	current, err := decodeFeatherProxyTopology(agent.raw); if err != nil { t.Fatal(err) }
	if current.Revision != 3 { t.Fatalf("rollback must use a monotonic revision 3, got %d", current.Revision) }
	previous, err := decodeFeatherProxyTopology(initial); if err != nil { t.Fatal(err) }
	if !sameFeatherProxyTopologyContent(previous, current) { t.Fatal("rollback did not restore previous topology content") }
	recovered := manager.CurrentContract()
	stored, err := store.Load(context.Background()); if err != nil { t.Fatal(err) }
	recoveredTopology, err := decodeFeatherProxyTopology(recovered.FeatherProxyTopology); if err != nil { t.Fatal(err) }
	storedTopology, err := decodeFeatherProxyTopology(stored.FeatherProxyTopology); if err != nil { t.Fatal(err) }
	if recoveredTopology.Revision != 3 || storedTopology.Revision != 3 { t.Fatalf("manager and store must track rollback revision 3: manager=%d store=%d", recoveredTopology.Revision, storedTopology.Revision) }
}

func TestFeatherProxyTopologyDriverPreservesRollbackError(t *testing.T) {
	initial := topologyFixture(1, "10.250.0.1", "node-key", "203.0.113.10:25565", "10.20.0.10:25565")
	agent := &fakeTopologyAgent{raw: initial}
	driver := NewFeatherProxyTopologyDriver(agent)
	if _, err := driver.Plan(context.Background(), Contract{}, Contract{FeatherProxyTopology: topologyFixture(2, "10.250.0.2", "node-key", "203.0.113.10:25565", "10.20.0.11:25565")}); err != nil { t.Fatal(err) }
}
