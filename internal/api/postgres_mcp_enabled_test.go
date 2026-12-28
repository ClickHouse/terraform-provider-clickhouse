package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestUpdatePostgres_SendsMCPEnabled(t *testing.T) {
	var captured map[string]any
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &captured); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(ResponseWithResult[Postgres]{Result: Postgres{Id: "pg-1", MCPEnabled: boolPtr(true)}})
	})
	got, err := client.UpdatePostgres(context.Background(), testPostgresID, PostgresUpdate{MCPEnabled: boolPtr(true)})
	if err != nil {
		t.Fatalf("UpdatePostgres: %v", err)
	}
	if captured["mcpEnabled"] != true {
		t.Errorf("mcpEnabled = %v; want true", captured["mcpEnabled"])
	}
	if got.MCPEnabled == nil || !*got.MCPEnabled {
		t.Errorf("response mcpEnabled = %v; want true", got.MCPEnabled)
	}
}

func TestUpdatePostgres_OmitsUnsetMCPEnabled(t *testing.T) {
	var captured map[string]any
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &captured)
		_ = json.NewEncoder(w).Encode(ResponseWithResult[Postgres]{Result: Postgres{Id: "pg-1"}})
	})
	if _, err := client.UpdatePostgres(context.Background(), testPostgresID, PostgresUpdate{Size: testPostgresSizeXLarge}); err != nil {
		t.Fatalf("UpdatePostgres: %v", err)
	}
	if _, ok := captured["mcpEnabled"]; ok {
		t.Errorf("PATCH body must omit mcpEnabled when unset; got %v", captured)
	}
}

func TestPostgresListItem_DecodesMCPEnabled(t *testing.T) {
	var items []PostgresListItem
	if err := json.Unmarshal([]byte(`[{"id":"a","mcpEnabled":true},{"id":"b"}]`), &items); err != nil {
		t.Fatal(err)
	}
	if items[0].MCPEnabled == nil || !*items[0].MCPEnabled {
		t.Errorf("item a: want true, got %v", items[0].MCPEnabled)
	}
	if items[1].MCPEnabled != nil {
		t.Errorf("item b: want nil when omitted, got %v", *items[1].MCPEnabled)
	}
}
