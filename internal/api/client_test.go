package api

import (
	"crypto/tls"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestNewClient(t *testing.T) {
	testClient := &ClientImpl{
		BaseUrl: "https://api.clickhouse.cloud/v1",
		HttpClient: &http.Client{
			Timeout: time.Minute * 5,
		},
		OrganizationId: "10ead720-7ca1-48c9-aaf7-7230f42b56c0",
		TokenKey:       "dE8jvpSRVurZCLcLZllb",
		TokenSecret:    "4b1dZbh9bFV9uHQ7Aay4vHHbsTL1HkD2CyZyFBlOLc",
	}

	client, err := NewClient(ClientConfig{
		ApiURL:         testClient.BaseUrl,
		OrganizationID: testClient.OrganizationId,
		TokenKey:       testClient.TokenKey,
		TokenSecret:    testClient.TokenSecret,
	})
	if err != nil {
		t.Fatalf("new client err: %v", err)
	}
	if diff := cmp.Diff(testClient, client, cmpopts.IgnoreUnexported(ClientImpl{})); diff != "" {
		t.Errorf("NewClient() mismatch (-want +got):\n%s", diff)
	}
	orgPath := "https://api.clickhouse.cloud/v1/organizations/10ead720-7ca1-48c9-aaf7-7230f42b56c0"
	if diff := cmp.Diff(client.getOrgPath(""), orgPath); diff != "" {
		t.Errorf("getOrgPath() mismatch (-want +got):\n%s", diff)
	}
	servicePath := "https://api.clickhouse.cloud/v1/organizations/10ead720-7ca1-48c9-aaf7-7230f42b56c0/services"
	if diff := cmp.Diff(client.getServicePath("", ""), servicePath); diff != "" {
		t.Errorf("getServicePath() mismatch (-want +got):\n%s", diff)
	}
	servicePath = "https://api.clickhouse.cloud/v1/organizations/10ead720-7ca1-48c9-aaf7-7230f42b56c0/services/1234"
	if diff := cmp.Diff(client.getServicePath("1234", ""), servicePath); diff != "" {
		t.Errorf("getServicePath() mismatch (-want +got):\n%s", diff)
	}
}

// The client must keep Go's default TLS settings, which offer the hybrid
// post-quantum key exchange first. A custom Transport with CurvePreferences,
// a `godebug tlsmlkem=0` line in go.mod or a `go` line below 1.24 drops it.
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

	client, err := NewClient(ClientConfig{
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
