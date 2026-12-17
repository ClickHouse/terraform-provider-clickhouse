package main

import (
	"crypto/tls"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

// The Cloud API client must keep Go's default TLS settings, which offer the
// hybrid post-quantum key exchange first. A custom Transport with
// CurvePreferences, a `godebug tlsmlkem=0` line in go.mod, a `go` line below
// 1.24 or a `//go:debug tlsmlkem=0` directive in this package drops it. The test
// lives in package main because Go applies that package's `//go:debug`
// directives only to the provider binary and to this package's tests.
func TestClientOffersX25519MLKEM768First(t *testing.T) {
	supportedCurves := make(chan []tls.CurveID, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.TLS = &tls.Config{
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			select {
			case supportedCurves <- slices.Clone(hello.SupportedCurves):
			default:
			}
			return nil, nil
		},
	}
	// The client rejects the self-signed certificate; keep the server's handshake error out of the test output.
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()

	client, err := api.NewClient(api.ClientConfig{
		ApiURL:         server.URL,
		OrganizationID: "test-organization",
		TokenKey:       "test-key",
		TokenSecret:    "test-secret",
	})
	if err != nil {
		t.Fatalf("new client err: %v", err)
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("new request err: %v", err)
	}
	res, err := client.HttpClient.Do(req)
	if err == nil {
		res.Body.Close()
	}

	select {
	case curves := <-supportedCurves:
		if len(curves) == 0 || curves[0] != tls.X25519MLKEM768 {
			t.Errorf("ClientHello supported curves = %v, want %v first", curves, tls.X25519MLKEM768)
		}
	default:
		t.Fatalf("server recorded no ClientHello, request err: %v", err)
	}
}
