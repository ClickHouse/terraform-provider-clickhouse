package main

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

// The Cloud API client must keep Go's default TLS settings, which offer the
// hybrid post-quantum key exchange first. A custom Transport with
// CurvePreferences, a `godebug tlsmlkem=0` line in go.mod, a `go` line below
// 1.24 or a `//go:debug tlsmlkem=0` directive in this package drops it. The
// tests live in package main because Go applies that package's `//go:debug`
// directives only to the provider binary and to this package's tests.

// clientHelloRecorder starts a TLS server that records the curves offered in
// the first ClientHello it receives and calls onHello right after. Clients
// reject its self-signed certificate, but only once the server has read the
// ClientHello, so no CA setup is needed.
func clientHelloRecorder(t *testing.T, onHello func()) (string, <-chan []tls.CurveID) {
	t.Helper()
	supportedCurves := make(chan []tls.CurveID, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.TLS = &tls.Config{
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			select {
			case supportedCurves <- slices.Clone(hello.SupportedCurves):
			default:
			}
			if onHello != nil {
				onHello()
			}
			return nil, nil
		},
	}
	// Keep the server's handshake error out of the test output.
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	return server.URL, supportedCurves
}

func newTestClient(t *testing.T, apiURL string) *api.ClientImpl {
	t.Helper()
	client, err := api.NewClient(api.ClientConfig{
		ApiURL:         apiURL,
		OrganizationID: "test-organization",
		TokenKey:       "test-key",
		TokenSecret:    "test-secret",
	})
	if err != nil {
		t.Fatalf("new client err: %v", err)
	}
	return client
}

func assertX25519MLKEM768First(t *testing.T, supportedCurves <-chan []tls.CurveID, requestErr error) {
	t.Helper()
	select {
	case curves := <-supportedCurves:
		if len(curves) == 0 || curves[0] != tls.X25519MLKEM768 {
			t.Errorf("ClientHello supported curves = %v, want %v first", curves, tls.X25519MLKEM768)
		}
	default:
		t.Fatalf("server recorded no ClientHello, request err: %v", requestErr)
	}
}

func TestClientOffersX25519MLKEM768First(t *testing.T) {
	serverURL, supportedCurves := clientHelloRecorder(t, nil)
	client := newTestClient(t, serverURL)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, serverURL, nil)
	if err != nil {
		t.Fatalf("new request err: %v", err)
	}
	res, err := client.HttpClient.Do(req)
	if err == nil {
		res.Body.Close()
	}

	assertX25519MLKEM768First(t, supportedCurves, err)
}

// API methods send their requests through doRequest, not through HttpClient
// directly, so a client built inside doRequest would bypass the test above.
func TestAPIRequestsOfferX25519MLKEM768First(t *testing.T) {
	// doRequest retries failed requests for up to 61s. Cancelling the context as
	// soon as the ClientHello is recorded stops the retries after one attempt;
	// the timeout bounds the test if no ClientHello ever arrives.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	serverURL, supportedCurves := clientHelloRecorder(t, cancel)
	client := newTestClient(t, serverURL)

	_, err := client.GetOrganization(ctx)
	if err == nil {
		t.Fatal("GetOrganization err = nil, want a TLS or context error")
	}

	assertX25519MLKEM768First(t, supportedCurves, err)
}
