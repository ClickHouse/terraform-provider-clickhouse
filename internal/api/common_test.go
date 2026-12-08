package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func intPtr(v int) *int       { return &v }
func int32Ptr(v int32) *int32 { return &v }
func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }

// newTestClient spins up an httptest.Server with the given handler and
// returns a *ClientImpl pointed at it. Shared across the API test suites.
func newTestClient(t *testing.T, handler http.HandlerFunc) (*ClientImpl, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(ClientConfig{
		ApiURL:         server.URL,
		OrganizationID: testOrgID,
		TokenKey:       "key",
		TokenSecret:    "secret",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, server
}

func TestRedactSensitiveBody(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "empty body unchanged",
			input: "",
			want:  "",
		},
		{
			name:  "non-sensitive payload unchanged",
			input: `{"name":"foo","region":"us-east-1"}`,
			want:  `{"name":"foo","region":"us-east-1"}`,
		},
		{
			name:  "top-level password redacted",
			input: `{"password":"plaintext-secret"}`,
			want:  `{"password":"REDACTED"}`,
		},
		{
			name:  "top-level newPassword redacted",
			input: `{"newPassword":"plaintext-secret"}`,
			want:  `{"newPassword":"REDACTED"}`,
		},
		{
			name:  "top-level newPasswordHash redacted",
			input: `{"newPasswordHash":"deadbeef"}`,
			want:  `{"newPasswordHash":"REDACTED"}`,
		},
		{
			name:  "top-level newDoubleSha1Hash redacted",
			input: `{"newDoubleSha1Hash":"deadbeef"}`,
			want:  `{"newDoubleSha1Hash":"REDACTED"}`,
		},
		{
			name:  "nested BYOC enrollment token redacted",
			input: `{"result":{"token":"enroll-secret","expiresAt":"2026-01-01T00:00:00Z"}}`,
			want:  `{"result":{"expiresAt":"2026-01-01T00:00:00Z","token":"REDACTED"}}`,
		},
		{
			name:  "top-level password_wo redacted",
			input: `{"password_wo":"plaintext-secret"}`,
			want:  `{"password_wo":"REDACTED"}`,
		},
		{
			name:  "top-level tokenSecret redacted",
			input: `{"tokenSecret":"plaintext-secret"}`,
			want:  `{"tokenSecret":"REDACTED"}`,
		},
		{
			name:  "uploaded Protobuf schema redacted",
			input: `{"source":{"kafka":{"protobufSchema":"c2Vuc2l0aXZlLXByb3RvYnVmLXNjaGVtYQ=="}}}`,
			want:  `{"source":{"kafka":{"protobufSchema":"REDACTED"}}}`,
		},
		{
			name:  "presigned UDF upload URL redacted",
			input: `{"uploadId":"id","uploadUrl":"https://object.example/archive?X-Amz-Signature=secret"}`,
			want:  `{"uploadId":"id","uploadUrl":"REDACTED"}`,
		},
		{
			name:  "presigned URL acronym casing redacted",
			input: `{"uploadURL":"https://object.example/archive?X-Amz-Signature=secret"}`,
			want:  `{"uploadURL":"REDACTED"}`,
		},
		{
			name:  "top-level connectionString redacted (URI with embedded password)",
			input: `{"connectionString":"postgresql://default:Secret123@host:5432/db?channel_binding=require"}`,
			want:  `{"connectionString":"REDACTED"}`,
		},
		{
			name:  "snake_case connection_string redacted",
			input: `{"connection_string":"postgresql://u:p@h/d"}`,
			want:  `{"connection_string":"REDACTED"}`,
		},
		{
			name:  "Postgres create response: password and connectionString both redacted",
			input: `{"result":{"id":"pg-1","password":"Secret123","connectionString":"postgresql://default:Secret123@host:5432/db"}}`,
			want:  `{"result":{"id":"pg-1","password":"REDACTED","connectionString":"REDACTED"}}`,
		},
		{
			name:  "secrets container redacted to scalar",
			input: `{"secrets":{"username":"u","password":"p"}}`,
			want:  `{"secrets":"REDACTED"}`,
		},
		{
			name:  "credentials container redacted to scalar",
			input: `{"credentials":{"accessKeyId":"AKIA","accessKeySecret":"shh"}}`,
			want:  `{"credentials":"REDACTED"}`,
		},
		{
			name:  "backupEncryptionConfig container redacted to scalar",
			input: `{"backupId":"b","backupEncryptionConfig":{"schema_version":1,"restore_key_pairs":[{"wrapped_dek":"x"}]}}`,
			want:  `{"backupEncryptionConfig":"REDACTED","backupId":"b"}`,
		},
		{
			name:  "sensitive key nested under result envelope",
			input: `{"result":{"id":"abc","password":"plaintext"}}`,
			want:  `{"result":{"id":"abc","password":"REDACTED"}}`,
		},
		{
			name:  "array of objects: each element's sensitive key redacted",
			input: `{"items":[{"id":"a","password":"p1"},{"id":"b","password":"p2"}]}`,
			want:  `{"items":[{"id":"a","password":"REDACTED"},{"id":"b","password":"REDACTED"}]}`,
		},
		{
			name:  "mixed sensitive and non-sensitive at same level",
			input: `{"name":"foo","password":"p","region":"us-east-1"}`,
			want:  `{"name":"foo","password":"REDACTED","region":"us-east-1"}`,
		},
		{
			name:  "non-string sensitive value still redacted",
			input: `{"password":null}`,
			want:  `{"password":"REDACTED"}`,
		},
		{
			name:  "non-sensitive bool passes through",
			input: `{"enabled":true,"disabled":false}`,
			want:  `{"enabled":true,"disabled":false}`,
		},
		{
			name:  "non-sensitive number passes through",
			input: `{"count":42,"ratio":1.5}`,
			want:  `{"count":42,"ratio":1.5}`,
		},
		{
			name:  "non-sensitive null passes through",
			input: `{"optional":null}`,
			want:  `{"optional":null}`,
		},
		{
			name:  "malformed JSON returns placeholder",
			input: `{"password":`,
			want:  `"<unparseable, redacted>"`,
		},
		{
			name:  "non-object JSON returned as-is when no sensitive content",
			input: `["a","b","c"]`,
			want:  `["a","b","c"]`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactSensitiveBody([]byte(tc.input))

			if tc.input == "" {
				if string(got) != "" {
					t.Errorf("expected empty output for empty input; got %q", string(got))
				}
				return
			}

			// Compare as decoded JSON to be robust against map key ordering.
			var gotAny, wantAny interface{}
			if err := json.Unmarshal(got, &gotAny); err != nil {
				t.Fatalf("redacted output not valid JSON: %v (got=%q)", err, string(got))
			}
			if err := json.Unmarshal([]byte(tc.want), &wantAny); err != nil {
				t.Fatalf("want literal not valid JSON: %v (want=%q)", err, tc.want)
			}
			if diff := cmp.Diff(wantAny, gotAny); diff != "" {
				t.Errorf("redactSensitiveBody() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFormatLogBody(t *testing.T) {
	t.Run("empty body produces empty string", func(t *testing.T) {
		if got := formatLogBody(context.Background(), nil); got != "" {
			t.Errorf("expected empty string for nil input; got %q", got)
		}
		if got := formatLogBody(context.Background(), []byte{}); got != "" {
			t.Errorf("expected empty string for empty input; got %q", got)
		}
	})

	t.Run("sensitive value is redacted before formatting", func(t *testing.T) {
		got := formatLogBody(context.Background(), []byte(`{"password":"super-secret"}`))
		if got == "" {
			t.Fatal("expected non-empty formatted output")
		}
		if !jsonContainsPath(t, got, "password", "REDACTED") {
			t.Errorf("expected redacted password in formatted output; got: %s", got)
		}
		if strings.Contains(got, "super-secret") {
			t.Errorf("plaintext password leaked into log output: %s", got)
		}
	})

	t.Run("malformed JSON yields placeholder, not raw bytes", func(t *testing.T) {
		raw := `{"password":"super-secret"`
		got := formatLogBody(context.Background(), []byte(raw))
		if got == "" {
			t.Fatal("expected non-empty output for malformed JSON")
		}
		if strings.Contains(got, "super-secret") {
			t.Errorf("plaintext password leaked through malformed-JSON path: %s", got)
		}
	})

	t.Run("nested response envelope is redacted and pretty-printed", func(t *testing.T) {
		input := `{"result":{"id":"abc","password":"plain"}}`
		got := formatLogBody(context.Background(), []byte(input))
		if strings.Contains(got, "plain") {
			t.Errorf("plaintext password leaked: %s", got)
		}
		// Pretty-printing inserts newlines and indentation.
		if got == input {
			t.Errorf("expected pretty-printed output; got original: %s", got)
		}
	})

	t.Run("connection string with embedded password does not leak", func(t *testing.T) {
		// Realistic Postgres create response shape. Synthetic test secret;
		// the whole point of this test is to verify it gets REDACTED before
		// it can reach a log sink.
		secret := "Hunter2-Aa1!"
		input := `{"result":{"id":"pg-1","password":"` + secret + `","connectionString":"postgresql://default:` + secret + `@host:5432/db?channel_binding=require"}}` //nolint:gosec // synthetic test fixture
		got := formatLogBody(context.Background(), []byte(input))
		if strings.Contains(got, secret) {
			t.Errorf("plaintext secret leaked through connectionString: %s", got)
		}
	})
}

// jsonContainsPath returns true if the JSON document contains the (key, value)
// pair anywhere in its tree.
func jsonContainsPath(t *testing.T, doc string, key, value string) bool {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		t.Fatalf("doc not valid JSON: %v", err)
	}
	return walkFind(v, func(k string, val interface{}) bool {
		s, ok := val.(string)
		return ok && k == key && s == value
	})
}

func walkFind(v interface{}, predicate func(k string, val interface{}) bool) bool {
	switch t := v.(type) {
	case map[string]interface{}:
		for k, child := range t {
			if predicate(k, child) {
				return true
			}
			if walkFind(child, predicate) {
				return true
			}
		}
	case []interface{}:
		for _, child := range t {
			if walkFind(child, predicate) {
				return true
			}
		}
	}
	return false
}

func TestDoRequest_429WithOnlyRetryAfterWaitsBeforeRetrying(t *testing.T) {
	var mu sync.Mutex
	var arrivals []time.Time
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		arrivals = append(arrivals, time.Now())
		n := len(arrivals)
		mu.Unlock()
		if n == 1 {
			w.Header().Set("Retry-After", "2")
			http.Error(w, `{"error":"Too many requests"}`, http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(ResponseWithResult[Service]{Result: Service{Id: "svc-1"}})
	})

	if _, err := client.GetServiceBase(context.Background(), "svc-1"); err != nil {
		t.Fatalf("GetServiceBase should retry past 429; got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(arrivals) != 2 {
		t.Fatalf("expected 2 requests (429 then 200); got %d", len(arrivals))
	}
	if gap := arrivals[1].Sub(arrivals[0]); gap < 2*time.Second {
		t.Errorf("expected retry at least 2s after the 429 (Retry-After: 2); got %v", gap)
	}
}

func TestDoRequest_RetryWaitStopsWhenContextEnds(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			name: "429 with Retry-After",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "120")
				http.Error(w, `{"error":"Too many requests"}`, http.StatusTooManyRequests)
			},
		},
		{
			// The first 5xx backoff is 4s.
			name: "5xx backoff",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, `{"error":"Internal error"}`, http.StatusInternalServerError)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, tt.handler)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()

			start := time.Now()
			_, err := client.GetServiceBase(ctx, "svc-1")
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("err = %v; want context.DeadlineExceeded", err)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Errorf("GetServiceBase took %v; want it to stop soon after the 200ms deadline", elapsed)
			}
		})
	}
}
