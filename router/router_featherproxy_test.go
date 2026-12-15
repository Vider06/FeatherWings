package router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/mythicalltd/featherwings/config"
	"github.com/mythicalltd/featherwings/internal/featherproxy"
	"github.com/mythicalltd/featherwings/networkmanager"
)

func TestFeatherProxyAllowed(t *testing.T) {
	allowed := [][2]string{{"GET", "/system"}, {"GET", "/topology"}, {"PUT", "/topology"}, {"GET", "/peers"}, {"GET", "/networks"}, {"GET", "/proxies"}, {"GET", "/servers/0b3c-11"}, {"POST", "/servers/0b3c-11/attach"}, {"DELETE", "/servers/0b3c-11"}}
	for _, a := range allowed { if !featherProxyAllowed(a[0], a[1]) { t.Errorf("%s %s should be allowed", a[0], a[1]) } }
	denied := [][2]string{{"PUT", "/system"}, {"DELETE", "/topology"}, {"GET", "/servers/../system"}, {"GET", "/servers/a/b"}, {"POST", "/servers/a"}, {"GET", "/metrics"}, {"GET", "/../healthz"}}
	for _, d := range denied { if featherProxyAllowed(d[0], d[1]) { t.Errorf("%s %s should be denied", d[0], d[1]) } }
}

func featherProxyTestRouter(t *testing.T, fp config.FeatherProxyConfiguration) *gin.Engine {
	t.Helper()
	cfg, err := config.NewAtPath(filepath.Join(t.TempDir(), "config.yml")); if err != nil { t.Fatal(err) }
	t.Setenv("WINGS_TOKEN_ID", ""); t.Setenv("WINGS_TOKEN", "")
	cfg.AuthenticationTokenId = "id"; cfg.AuthenticationToken = "token"
	if err := cfg.ResolveToken(false); err != nil { t.Fatal(err) }
	cfg.FeatherProxy = fp; config.Set(cfg)
	r := gin.New(); r.Any("/api/featherproxy/*path", proxyFeatherProxy)
	return r
}

func TestProxyFeatherProxyDisabled(t *testing.T) {
	previous := networkmanager.Default(); networkmanager.SetDefault(nil); defer networkmanager.SetDefault(previous)
	r := featherProxyTestRouter(t, config.FeatherProxyConfiguration{})
	w := httptest.NewRecorder(); r.ServeHTTP(w, httptest.NewRequest("GET", "/api/featherproxy/system", nil))
	if w.Code != http.StatusServiceUnavailable { t.Fatalf("expected 503, got %d", w.Code) }
}

type fakeFeatherProxyClient struct {
	mu sync.Mutex
	topology []byte
	puts int
	putStatus int
}

func (f *fakeFeatherProxyClient) System(context.Context) (*featherproxy.System, error) {
	f.mu.Lock(); defer f.mu.Unlock()
	var topology struct { Revision uint64 `json:"revision"` }
	if err := json.Unmarshal(f.topology, &topology); err != nil { return nil, err }
	return &featherproxy.System{Revision: topology.Revision, Capabilities: map[string]bool{"private_networks": true}}, nil
}

func (f *fakeFeatherProxyClient) Do(_ context.Context, method, path string, _ url.Values, body io.Reader) (*http.Response, error) {
	f.mu.Lock(); defer f.mu.Unlock()
	status := http.StatusOK
	var responseBody string
	switch {
	case method == http.MethodGet && path == "/api/v1/topology": responseBody = string(f.topology)
	case method == http.MethodPut && path == "/api/v1/topology":
		data, err := io.ReadAll(body); if err != nil { return nil, err }
		if f.putStatus != 0 && f.putStatus != http.StatusOK { status = f.putStatus; responseBody = `{"error":"rejected"}` } else { f.topology = append([]byte(nil), data...); f.puts++; responseBody = `{"success":true}` }
	default: status = http.StatusNotFound; responseBody = `{"error":"not found"}`
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(responseBody))}, nil
}

func featherProxyTopology(revision uint64, publicKey string) []byte {
	return []byte(`{"revision":` + jsonNumber(revision) + `,"mesh":{"subnet":"10.250.0.0/16"},"peers":[{"id":"node-a","public_key":"` + publicKey + `","mesh_ip":"10.250.0.1"}],"networks":[],"proxies":[]}`)
}

func jsonNumber(value uint64) string { return strings.TrimSpace(strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(strings.TrimSpace(strings.ReplaceAll(strings.TrimSpace(strings.TrimSpace(strings.TrimSpace("")), " ", "")), " ", "")), " ", ""), " ", "")) }
