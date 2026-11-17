package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testAPIKey = "test-api-key"

// newTestClient returns a Client pointed at a httptest server running handler.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	c, err := New(server.URL, testAPIKey, server.Client())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestNew(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		endpoint string
		wantErr  bool
	}{
		{name: "valid http", endpoint: "http://localhost:8000", wantErr: false},
		{name: "valid https", endpoint: "https://hyperdx-api.clickhouse.cloud", wantErr: false},
		{name: "trailing slash accepted", endpoint: "http://localhost:8000/", wantErr: false},
		{name: "invalid scheme", endpoint: "ftp://example.com", wantErr: true},
		{name: "not a url", endpoint: "://nope", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := New(tt.endpoint, testAPIKey, nil)
			if (err != nil) != tt.wantErr {
				t.Errorf("New(%q) error = %v, wantErr %v", tt.endpoint, err, tt.wantErr)
			}
		})
	}
}

func TestCreateConnection(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v2/connections" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Errorf("unexpected Authorization header: %q", got)
		}

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		if body["name"] != "Test" || body["password"] != "secret" {
			t.Errorf("unexpected body: %v", body)
		}
		if body["isPrometheusEndpoint"] != true {
			t.Errorf("expected isPrometheusEndpoint true, got %v", body["isPrometheusEndpoint"])
		}
		// Omitted so the server picks the default for a new connection.
		if _, ok := body["isAgentAccessDisabled"]; ok {
			t.Errorf("expected nil isAgentAccessDisabled to be omitted from create body, got %v", body["isAgentAccessDisabled"])
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"abc123","name":"Test","host":"http://ch:8123","username":"default"}}`)
	})

	conn, _, err := c.CreateConnection(context.Background(), CreateConnectionInput{
		Name:                 "Test",
		Host:                 "http://ch:8123",
		Username:             "default",
		Password:             "secret",
		IsPrometheusEndpoint: true,
	})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
	if conn.ID != "abc123" {
		t.Errorf("expected id abc123, got %q", conn.ID)
	}
}

func TestGetConnection(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/connections/abc123" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"abc123","name":"Test","host":"http://ch:8123","username":"default","hyperdxSettingPrefix":"hdx_"}}`)
	})

	conn, err := c.GetConnection(context.Background(), "abc123")
	if err != nil {
		t.Fatalf("GetConnection: %v", err)
	}
	if conn.HyperdxSettingPrefix == nil || *conn.HyperdxSettingPrefix != "hdx_" {
		t.Errorf("expected hyperdxSettingPrefix hdx_, got %v", conn.HyperdxSettingPrefix)
	}
	if conn.IsPrometheusEndpoint != nil {
		t.Errorf("expected absent isPrometheusEndpoint to decode as nil, got %v", *conn.IsPrometheusEndpoint)
	}
	if conn.AgentClickhouseRoleName != nil {
		t.Errorf("expected absent agentClickhouseRoleName to decode as nil, got %q", *conn.AgentClickhouseRoleName)
	}
	if conn.IsAgentAccessDisabled != nil {
		t.Errorf("expected absent isAgentAccessDisabled to decode as nil, got %v", *conn.IsAgentAccessDisabled)
	}
}

func TestGetConnection_AgentAccessDisabled(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"abc123","name":"Test","host":"http://ch:8123","username":"default","isAgentAccessDisabled":true}}`)
	})

	conn, err := c.GetConnection(context.Background(), "abc123")
	if err != nil {
		t.Fatalf("GetConnection: %v", err)
	}
	if conn.IsAgentAccessDisabled == nil || !*conn.IsAgentAccessDisabled {
		t.Errorf("expected isAgentAccessDisabled true, got %v", conn.IsAgentAccessDisabled)
	}
}

// isAgentAccessDisabled is sent only when set, and then as the given value,
// including an explicit false.
func TestConnectionInput_IsAgentAccessDisabled(t *testing.T) {
	t.Parallel()

	yes, no := true, false
	for name, tc := range map[string]struct {
		in   *bool
		want string // raw JSON, "" when omitted
	}{
		"unset": {nil, ""},
		"true":  {&yes, "true"},
		"false": {&no, "false"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for method, call := range map[string]func(*Client) error{
				http.MethodPost: func(c *Client) error {
					_, _, err := c.CreateConnection(context.Background(), CreateConnectionInput{Name: "n", IsAgentAccessDisabled: tc.in})
					return err
				},
				http.MethodPut: func(c *Client) error {
					_, _, err := c.UpdateConnection(context.Background(), "abc123", UpdateConnectionInput{Name: "n", IsAgentAccessDisabled: tc.in})
					return err
				},
			} {
				c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
					if r.Method != method {
						t.Errorf("unexpected method %s, want %s", r.Method, method)
					}
					var body map[string]json.RawMessage
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatalf("decode request body: %v", err)
					}
					got, ok := body["isAgentAccessDisabled"]
					switch {
					case tc.want == "" && ok:
						t.Errorf("%s: expected isAgentAccessDisabled omitted, got %s", method, got)
					case tc.want != "" && string(got) != tc.want:
						t.Errorf("%s: expected isAgentAccessDisabled %s, got %q", method, tc.want, got)
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"data":{"id":"abc123"}}`)
				})
				if err := call(c); err != nil {
					t.Fatalf("%s: %v", method, err)
				}
			}
		})
	}
}

func TestGetConnection_PrometheusEndpoint(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"abc123","name":"Prom","host":"http://prometheus:9090","username":"","isPrometheusEndpoint":true}}`)
	})

	conn, err := c.GetConnection(context.Background(), "abc123")
	if err != nil {
		t.Fatalf("GetConnection: %v", err)
	}
	if conn.IsPrometheusEndpoint == nil || !*conn.IsPrometheusEndpoint {
		t.Errorf("expected isPrometheusEndpoint true, got %v", conn.IsPrometheusEndpoint)
	}
}

func TestGetConnection_NotFound(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	_, err := c.GetConnection(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestListConnections(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/connections" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"a"},{"id":"b"}]}`)
	})

	conns, err := c.ListConnections(context.Background())
	if err != nil {
		t.Fatalf("ListConnections: %v", err)
	}
	if len(conns) != 2 {
		t.Errorf("expected 2 connections, got %d", len(conns))
	}
}

func TestUpdateConnection_NullSemantics(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v2/connections/abc123" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}

		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		var body map[string]json.RawMessage
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decode request body: %v", err)
		}

		// nil password must be omitted (keep existing); nil prefix must be
		// serialized as explicit null (clear existing); false must be sent,
		// since the API keeps the stored isPrometheusEndpoint when it is omitted.
		if _, ok := body["password"]; ok {
			t.Error("expected nil password to be omitted from update body")
		}
		if string(body["hyperdxSettingPrefix"]) != "null" {
			t.Errorf("expected hyperdxSettingPrefix null, got %s", body["hyperdxSettingPrefix"])
		}
		if string(body["isPrometheusEndpoint"]) != "false" {
			t.Errorf("expected isPrometheusEndpoint false, got %s", body["isPrometheusEndpoint"])
		}
		// nil must be omitted: the API keeps the stored value.
		if _, ok := body["isAgentAccessDisabled"]; ok {
			t.Errorf("expected nil isAgentAccessDisabled to be omitted from update body, got %s", body["isAgentAccessDisabled"])
		}
		// nil agent role must be omitted (keep existing), so servers that do
		// not know the field never see it.
		if _, ok := body["agentClickhouseRoleName"]; ok {
			t.Errorf("expected nil agentClickhouseRoleName to be omitted, got %s", body["agentClickhouseRoleName"])
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"abc123","name":"Renamed","host":"http://ch:8123","username":"default"}}`)
	})

	conn, _, err := c.UpdateConnection(context.Background(), "abc123", UpdateConnectionInput{
		Name:     "Renamed",
		Host:     "http://ch:8123",
		Username: "default",
	})
	if err != nil {
		t.Fatalf("UpdateConnection: %v", err)
	}
	if conn.Name != "Renamed" {
		t.Errorf("expected name Renamed, got %q", conn.Name)
	}
}

func TestCreateConnection_AgentRole(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		role     *string
		wantSent string // "" means the field must be omitted
	}{
		"unset is omitted": {nil, ""},
		"set is sent":      {strPtr("agent_ro"), `"agent_ro"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatalf("decode request body: %v", err)
				}
				got, ok := body["agentClickhouseRoleName"]
				if tc.wantSent == "" && ok {
					t.Errorf("expected agentClickhouseRoleName omitted, got %s", got)
				}
				if tc.wantSent != "" && string(got) != tc.wantSent {
					t.Errorf("agentClickhouseRoleName=%s, want %s", got, tc.wantSent)
				}
				_, _ = io.WriteString(w, `{"data":{"id":"abc123"}}`)
			})

			if _, _, err := c.CreateConnection(context.Background(), CreateConnectionInput{AgentClickhouseRoleName: tc.role}); err != nil {
				t.Fatalf("CreateConnection: %v", err)
			}
		})
	}
}

func TestUpdateConnection_AgentRole(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		role     *string
		wantSent string // "" means the field must be omitted
	}{
		"nil keeps existing (omitted)": {nil, ""},
		"empty clears":                 {strPtr(""), `""`},
		"set is sent":                  {strPtr("agent_ro"), `"agent_ro"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatalf("decode request body: %v", err)
				}
				got, ok := body["agentClickhouseRoleName"]
				if tc.wantSent == "" && ok {
					t.Errorf("expected agentClickhouseRoleName omitted, got %s", got)
				}
				if tc.wantSent != "" && string(got) != tc.wantSent {
					t.Errorf("agentClickhouseRoleName=%s, want %s", got, tc.wantSent)
				}
				_, _ = io.WriteString(w, `{"data":{"id":"abc123"}}`)
			})

			if _, _, err := c.UpdateConnection(context.Background(), "abc123", UpdateConnectionInput{AgentClickhouseRoleName: tc.role}); err != nil {
				t.Fatalf("UpdateConnection: %v", err)
			}
		})
	}
}

// The API attaches a top-level warning next to data when the agent role is
// not granted to the connection user; the save still succeeds.
func TestConnectionWrite_Warning(t *testing.T) {
	t.Parallel()

	const resp = `{"data":{"id":"abc123","agentClickhouseRoleName":"agent_ro"},"warning":"role agent_ro is not granted to user default"}`
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, resp)
	})

	conn, warning, err := c.CreateConnection(context.Background(), CreateConnectionInput{})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
	if warning != "role agent_ro is not granted to user default" {
		t.Errorf("create warning=%q", warning)
	}
	if conn.AgentClickhouseRoleName == nil || *conn.AgentClickhouseRoleName != "agent_ro" {
		t.Errorf("expected agentClickhouseRoleName agent_ro, got %v", conn.AgentClickhouseRoleName)
	}

	_, warning, err = c.UpdateConnection(context.Background(), "abc123", UpdateConnectionInput{})
	if err != nil {
		t.Fatalf("UpdateConnection: %v", err)
	}
	if warning != "role agent_ro is not granted to user default" {
		t.Errorf("update warning=%q", warning)
	}
}

func TestConnectionWrite_NoWarning(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"id":"abc123"}}`)
	})

	_, warning, err := c.CreateConnection(context.Background(), CreateConnectionInput{})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
	if warning != "" {
		t.Errorf("expected no warning, got %q", warning)
	}
}

func TestUpdateConnection_NotFound(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	_, _, err := c.UpdateConnection(context.Background(), "missing", UpdateConnectionInput{})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestDeleteConnection(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v2/connections/abc123" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	})

	if err := c.DeleteConnection(context.Background(), "abc123"); err != nil {
		t.Fatalf("DeleteConnection: %v", err)
	}
}

func TestWithTeam_SetsHeader(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-hdx-team"); got != "team-123" {
			t.Errorf("expected x-hdx-team header team-123, got %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"abc123"}}`)
	})

	if _, err := c.WithTeam("team-123").GetConnection(context.Background(), "abc123"); err != nil {
		t.Fatalf("GetConnection: %v", err)
	}
}

func TestWithTeam_OmittedByDefault(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["X-Hdx-Team"]; ok {
			t.Errorf("expected x-hdx-team header to be absent, got %q", r.Header.Get("x-hdx-team"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"id":"abc123"}}`)
	})

	// Empty team must not set the header, and must reuse the same client.
	if c.WithTeam("") != c {
		t.Error("expected WithTeam(\"\") to return the receiver unchanged")
	}
	if _, err := c.GetConnection(context.Background(), "abc123"); err != nil {
		t.Fatalf("GetConnection: %v", err)
	}
}

func TestDo_APIErrorMessage(t *testing.T) {
	t.Parallel()

	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"Body validation failed: host: Required"}`)
	})

	_, _, err := c.CreateConnection(context.Background(), CreateConnectionInput{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	want := "Body validation failed: host: Required"
	if got := err.Error(); !strings.Contains(got, want) {
		t.Errorf("expected error containing %q, got %q", want, got)
	}
}

func strPtr(s string) *string { return &s }
