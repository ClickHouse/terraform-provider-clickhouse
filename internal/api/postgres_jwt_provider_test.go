package api

import (
	"io"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testPostgresJWTProviderID    = "964f3abc-1baa-8a56-9631-81503e5de265"
	testPostgresJWTProvidersPath = testPostgresInstancePath + "/jwtProviders"
	testPostgresJWTProviderPath  = testPostgresJWTProvidersPath + "/" + testPostgresJWTProviderID

	testPostgresJWTProviderResponse = `{"result":{
		"id":"964f3abc-1baa-8a56-9631-81503e5de265",
		"issuer":"https://auth.example.com",
		"audience":"pg-1",
		"jwksUrl":"https://auth.example.com/.well-known/jwks.json",
		"subjects":{"service-account-1":"app_role"},
		"createdAt":"2026-12-15T00:00:00Z"
	}}`
)

func TestPostgresJWTProvider_Requests(t *testing.T) {
	want := PostgresJWTProvider{
		ID:        testPostgresJWTProviderID,
		Issuer:    "https://auth.example.com",
		Audience:  "pg-1",
		JWKSURL:   "https://auth.example.com/.well-known/jwks.json",
		Subjects:  map[string]string{"service-account-1": "app_role"},
		CreatedAt: "2026-12-15T00:00:00Z",
	}
	audience, jwksURL := "other", "https://auth.example.com/keys"
	var noSubjects map[string]string
	subjects := map[string]string{"sub": "role"}

	for _, tc := range []struct {
		name   string
		call   func(*ClientImpl) (*PostgresJWTProvider, error)
		method string
		path   string
		body   string
	}{
		{
			name: "get",
			call: func(c *ClientImpl) (*PostgresJWTProvider, error) {
				return c.GetPostgresJWTProvider(t.Context(), testPostgresID, testPostgresJWTProviderID)
			},
			method: http.MethodGet, path: testPostgresJWTProviderPath,
		},
		{
			name: "create without subjects",
			call: func(c *ClientImpl) (*PostgresJWTProvider, error) {
				return c.CreatePostgresJWTProvider(t.Context(), testPostgresID, PostgresJWTProviderCreate{Issuer: want.Issuer, Audience: want.Audience, JWKSURL: want.JWKSURL})
			},
			method: http.MethodPost, path: testPostgresJWTProvidersPath,
			body: `{"issuer":"https://auth.example.com","audience":"pg-1","jwksUrl":"https://auth.example.com/.well-known/jwks.json"}`,
		},
		{
			name: "update sends only the audience",
			call: func(c *ClientImpl) (*PostgresJWTProvider, error) {
				return c.UpdatePostgresJWTProvider(t.Context(), testPostgresID, testPostgresJWTProviderID, PostgresJWTProviderUpdate{Audience: &audience})
			},
			method: http.MethodPatch, path: testPostgresJWTProviderPath,
			body: `{"audience":"other"}`,
		},
		{
			name: "update removes the subjects",
			call: func(c *ClientImpl) (*PostgresJWTProvider, error) {
				return c.UpdatePostgresJWTProvider(t.Context(), testPostgresID, testPostgresJWTProviderID, PostgresJWTProviderUpdate{Subjects: &noSubjects})
			},
			method: http.MethodPatch, path: testPostgresJWTProviderPath,
			body: `{"subjects":null}`,
		},
		{
			name: "update with every field",
			call: func(c *ClientImpl) (*PostgresJWTProvider, error) {
				return c.UpdatePostgresJWTProvider(t.Context(), testPostgresID, testPostgresJWTProviderID,
					PostgresJWTProviderUpdate{Audience: &audience, JWKSURL: &jwksURL, Subjects: &subjects})
			},
			method: http.MethodPatch, path: testPostgresJWTProviderPath,
			body: `{"audience":"other","jwksUrl":"https://auth.example.com/keys","subjects":{"sub":"role"}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				assertBasicAuth(t, r)
				assert.Equal(t, tc.method, r.Method)
				assert.Equal(t, tc.path, r.URL.Path)
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				if tc.body == "" {
					assert.Empty(t, body)
				} else {
					assert.JSONEq(t, tc.body, string(body))
				}
				_, err = w.Write([]byte(testPostgresJWTProviderResponse))
				assert.NoError(t, err)
			})
			got, err := tc.call(client)
			require.NoError(t, err)
			if diff := cmp.Diff(want, *got); diff != "" {
				t.Errorf("response mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestPostgresJWTProvider_RejectsResponseWithoutProvider(t *testing.T) {
	for _, body := range []string{`{}`, `{"result":null}`, `{"result":{"issuer":"https://auth.example.com"}}`} {
		t.Run(body, func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				_, err := w.Write([]byte(body))
				assert.NoError(t, err)
			})
			_, err := client.GetPostgresJWTProvider(t.Context(), testPostgresID, testPostgresJWTProviderID)
			require.ErrorContains(t, err, "without an ID")
		})
	}
}

func TestListPostgresJWTProviders(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, testPostgresJWTProvidersPath, r.URL.Path)
		_, err := w.Write([]byte(`{"result":[{"id":"a","issuer":"i","audience":"x"},{"id":"b","issuer":"i","audience":"y"}]}`))
		assert.NoError(t, err)
	})
	got, err := client.ListPostgresJWTProviders(t.Context(), testPostgresID)
	require.NoError(t, err)
	want := []PostgresJWTProvider{{ID: "a", Issuer: "i", Audience: "x"}, {ID: "b", Issuer: "i", Audience: "y"}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("mismatch (-want +got):\n%s", diff)
	}
}

func TestDeletePostgresJWTProvider(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		wantErr bool
	}{
		"deleted":         {status: http.StatusOK},
		"already deleted": {status: http.StatusNotFound},
		"request error":   {status: http.StatusBadRequest, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodDelete, r.Method)
				assert.Equal(t, testPostgresJWTProviderPath, r.URL.Path)
				w.WriteHeader(tc.status)
				_, err := w.Write([]byte(`{}`))
				assert.NoError(t, err)
			})
			err := client.DeletePostgresJWTProvider(t.Context(), testPostgresID, testPostgresJWTProviderID)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
