package postgres_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

const (
	postgresJWTTestPostgresID = "1b4e28ba-2fa1-4d3b-a3f5-ef19b5a7633b"
	postgresJWTTestJWKSURL    = "https://auth.example.com/.well-known/jwks.json"
)

type postgresJWTProviderMockAPI struct {
	t           *testing.T
	mu          sync.Mutex
	server      *httptest.Server
	providers   map[string]*api.PostgresJWTProvider
	created     int
	patchBodies []string
}

func newPostgresJWTProviderMockAPI(t *testing.T) *postgresJWTProviderMockAPI {
	t.Helper()
	m := &postgresJWTProviderMockAPI{t: t, providers: map[string]*api.PostgresJWTProvider{}}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *postgresJWTProviderMockAPI) write(w http.ResponseWriter, status int, body any) {
	w.WriteHeader(status)
	assert.NoError(m.t, json.NewEncoder(w).Encode(body))
}

// decode answers 400 on a malformed body, since a handler must not stop the test.
func (m *postgresJWTProviderMockAPI) decode(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		m.t.Errorf("decode %s %s: %v", r.Method, r.URL.Path, err)
		m.write(w, http.StatusBadRequest, map[string]string{"error": "BAD_REQUEST: malformed body"})
		return false
	}
	return true
}

func (m *postgresJWTProviderMockAPI) duplicate(id, issuer, audience string) bool {
	for _, p := range m.providers {
		if p.ID != id && p.Issuer == issuer && p.Audience == audience {
			return true
		}
	}
	return false
}

func (m *postgresJWTProviderMockAPI) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, rest, ok := strings.Cut(r.URL.Path, "/postgres/"+postgresJWTTestPostgresID+"/jwtProviders")
	if !ok {
		m.t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	conflict := map[string]string{"error": "CONFLICT: A JWT provider with this issuer and audience already exists"}

	if rest == "" {
		switch r.Method {
		case http.MethodGet:
			items := make([]*api.PostgresJWTProvider, 0, len(m.providers))
			for _, p := range m.providers {
				items = append(items, p)
			}
			m.write(w, http.StatusOK, map[string]any{"result": items})
		case http.MethodPost:
			var body api.PostgresJWTProviderCreate
			if !m.decode(w, r, &body) {
				return
			}
			if m.duplicate("", body.Issuer, body.Audience) {
				m.write(w, http.StatusConflict, conflict)
				return
			}
			m.created++
			p := &api.PostgresJWTProvider{
				ID:     fmt.Sprintf("964f3abc-1baa-8a56-9631-%012d", m.created),
				Issuer: body.Issuer, Audience: body.Audience, JWKSURL: body.JWKSURL, Subjects: body.Subjects,
				CreatedAt: "2026-12-15T00:00:00Z",
			}
			m.providers[p.ID] = p
			m.write(w, http.StatusOK, map[string]any{"result": p})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
		return
	}

	p := m.providers[strings.TrimPrefix(rest, "/")]
	if p == nil {
		m.write(w, http.StatusNotFound, map[string]string{"error": "NOT_FOUND: JWT provider not found"})
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPatch:
		var body struct {
			Audience *string            `json:"audience"`
			JWKSURL  *string            `json:"jwksUrl"`
			Subjects *map[string]string `json:"subjects"`
		}
		var keys map[string]json.RawMessage
		var raw json.RawMessage
		if !m.decode(w, r, &raw) {
			return
		}
		if err := errors.Join(json.Unmarshal(raw, &body), json.Unmarshal(raw, &keys)); err != nil {
			m.t.Errorf("decode PATCH: %v", err)
			m.write(w, http.StatusBadRequest, map[string]string{"error": "BAD_REQUEST: malformed body"})
			return
		}
		m.patchBodies = append(m.patchBodies, string(raw))
		if body.Audience != nil {
			if m.duplicate(p.ID, p.Issuer, *body.Audience) {
				m.write(w, http.StatusConflict, conflict)
				return
			}
			p.Audience = *body.Audience
		}
		if body.JWKSURL != nil {
			p.JWKSURL = *body.JWKSURL
		}
		if _, sent := keys["subjects"]; sent {
			p.Subjects = nil
			if body.Subjects != nil {
				p.Subjects = *body.Subjects
			}
		}
	case http.MethodDelete:
		delete(m.providers, p.ID)
		m.write(w, http.StatusOK, map[string]any{})
		return
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	m.write(w, http.StatusOK, map[string]any{"result": p})
}

func (m *postgresJWTProviderMockAPI) provider() string {
	return fmt.Sprintf(`
provider "clickhouse" {
  api_url         = %q
  organization_id = "aaaaaaaa-0000-0000-0000-000000000000"
  token_key       = "mock-key"
  token_secret    = "mock-secret"
}
`, m.server.URL)
}

func (m *postgresJWTProviderMockAPI) resource(name, issuer, audience, attributes string) string {
	return fmt.Sprintf(`
resource "clickhouse_postgres_jwt_provider" %q {
  postgres_id = %q
  issuer      = %q
  audience    = %q
  jwks_url    = %q
  %s
}
`, name, postgresJWTTestPostgresID, issuer, audience, postgresJWTTestJWKSURL, attributes)
}

func (m *postgresJWTProviderMockAPI) config(issuer, audience, attributes string) string {
	return m.provider() + m.resource("test", issuer, audience, attributes)
}

func (m *postgresJWTProviderMockAPI) checkRequests(created int, patchBodies ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.created != created || !slices.Equal(m.patchBodies, patchBodies) {
			return fmt.Errorf("expected %d creates and PATCHes %q; got %d creates and %q", created, patchBodies, m.created, m.patchBodies)
		}
		return nil
	}
}

func (m *postgresJWTProviderMockAPI) checkDestroy(*terraform.State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.providers) != 0 {
		return fmt.Errorf("%d JWT providers were not deleted", len(m.providers))
	}
	return nil
}

func TestAccPostgresJWTProviderLifecycle(t *testing.T) {
	mock := newPostgresJWTProviderMockAPI(t)
	const name = "clickhouse_postgres_jwt_provider.test"
	const issuer = "https://auth.example.com"
	const subjects = `subjects = { "service-account-1" = "app_role" }`
	const otherJWKSURL = "https://auth.example.com/keys"
	patches := []string{
		`{"audience":"other-audience"}`,
		`{"subjects":null}`,
		`{"jwksUrl":"https://auth.example.com/keys"}`,
		`{"audience":"restored"}`,
	}
	withOtherJWKSURL := func(config string) string {
		return strings.Replace(config, postgresJWTTestJWKSURL, otherJWKSURL, 1)
	}
	importID := func(s *terraform.State) (string, error) {
		return postgresJWTTestPostgresID + ":" + s.RootModule().Resources[name].Primary.Attributes["id"], nil
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: postgresIPProviderFactories,
		CheckDestroy:             mock.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: mock.config(issuer, postgresJWTTestPostgresID, subjects),
				Check: resource.ComposeAggregateTestCheckFunc(
					mock.checkRequests(1),
					resource.TestCheckResourceAttr(name, "id", "964f3abc-1baa-8a56-9631-000000000001"),
					resource.TestCheckResourceAttr(name, "created_at", "2026-12-15T00:00:00Z"),
					resource.TestCheckResourceAttr(name, "subjects.%", "1"),
					resource.TestCheckResourceAttr(name, "subjects.service-account-1", "app_role"),
				),
			},
			{
				Config: mock.config(issuer, "other-audience", subjects),
				Check: resource.ComposeAggregateTestCheckFunc(
					mock.checkRequests(1, patches[:1]...),
					resource.TestCheckResourceAttr(name, "subjects.service-account-1", "app_role"),
				),
			},
			{
				Config: mock.config(issuer, "other-audience", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					mock.checkRequests(1, patches[:2]...),
					resource.TestCheckNoResourceAttr(name, "subjects.%"),
				),
			},
			{
				Config: withOtherJWKSURL(mock.config(issuer, "other-audience", "")),
				Check:  mock.checkRequests(1, patches[:3]...),
			},
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					for _, p := range mock.providers {
						p.Audience = "edited-in-console"
					}
				},
				Config: withOtherJWKSURL(mock.config(issuer, "restored", "")),
				Check: resource.ComposeAggregateTestCheckFunc(
					mock.checkRequests(1, patches...),
					resource.TestCheckResourceAttr(name, "audience", "restored"),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateIdFunc: importID, ImportStateVerify: true},
			{
				ResourceName: name, ImportState: true, ImportStateId: postgresJWTTestPostgresID,
				ExpectError: regexp.MustCompile(`Expected\s+postgres_id:id`),
			},
			{
				Config: withOtherJWKSURL(mock.config("https://other.example.com", "restored", "")),
				Check: resource.ComposeAggregateTestCheckFunc(
					mock.checkRequests(2, patches...),
					resource.TestCheckResourceAttr(name, "id", "964f3abc-1baa-8a56-9631-000000000002"),
				),
			},
		},
	})
}

func TestAccPostgresJWTProviderConflict(t *testing.T) {
	mock := newPostgresJWTProviderMockAPI(t)
	first := mock.config("https://auth.example.com", "shared", "")
	second := first + mock.resource("second", "https://auth.example.com", "free", "depends_on = [clickhouse_postgres_jwt_provider.test]")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: postgresIPProviderFactories,
		CheckDestroy:             mock.checkDestroy,
		Steps: []resource.TestStep{
			{Config: first, Check: mock.checkRequests(1)},
			{
				Config:      first + mock.resource("duplicate", "https://auth.example.com", "shared", "depends_on = [clickhouse_postgres_jwt_provider.test]"),
				ExpectError: regexp.MustCompile(`terraform\s+import\s+clickhouse_postgres_jwt_provider.<name>\s+` + postgresJWTTestPostgresID + `:964f3abc-1baa-8a56-9631-000000000001`),
			},
			{Config: second, Check: mock.checkRequests(2)},
			{
				Config:      strings.Replace(second, `"free"`, `"shared"`, 1),
				ExpectError: regexp.MustCompile(`already\s+has\s+another\s+JWT\s+provider`),
			},
		},
	})
}

func TestAccPostgresJWTProviderValidation(t *testing.T) {
	mock := newPostgresJWTProviderMockAPI(t)
	valid := mock.config("https://auth.example.com", "audience", "")
	for _, tc := range []struct {
		config string
		err    string
	}{
		{strings.Replace(valid, postgresJWTTestPostgresID, "pg-test", 1), `must\s+be\s+a\s+UUID`},
		{mock.config("has space", "audience", ""), `must\s+be\s+printable\s+ASCII\s+without\s+whitespace`},
		{strings.Replace(valid, "https://auth.example.com/.well", "http://auth.example.com/.well", 1), `Invalid\s+JWKS\s+URL`},
		{mock.config("https://auth.example.com", "audience", "subjects = {}"), `at\s+least\s+1`},
		{mock.config("https://auth.example.com", "audience", `subjects = { "sub" = "postgres" }`), `value\s+must\s+be\s+none\s+of`},
	} {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: postgresIPProviderFactories,
			Steps:                    []resource.TestStep{{Config: tc.config, ExpectError: regexp.MustCompile(tc.err)}},
		})
	}
}
