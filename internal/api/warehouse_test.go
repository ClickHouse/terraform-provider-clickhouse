package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const warehouseTestPath = "/organizations/" + testOrgID + "/warehouses/wh-1"

func TestGetWarehouse(t *testing.T) {
	want := Warehouse{ID: "wh-1", Name: "analytics"}

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %q; want GET", r.Method)
		}
		if r.URL.Path != warehouseTestPath {
			t.Errorf("path = %q", r.URL.Path)
		}
		// Extra fields from WarehouseV1 must be ignored.
		_, _ = w.Write([]byte(`{"result":{"id":"wh-1","name":"analytics","provider":"aws","region":"us-east-1","services":[{"id":"svc-1","isPrimary":true}]}}`))
	})

	got, err := client.GetWarehouse(context.Background(), "wh-1")
	if err != nil {
		t.Fatalf("GetWarehouse: %v", err)
	}
	if diff := cmp.Diff(&want, got); diff != "" {
		t.Errorf("GetWarehouse mismatch (-want +got):\n%s", diff)
	}
}

func TestGetWarehouse_NotFound(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	})

	_, err := client.GetWarehouse(context.Background(), "wh-1")
	if !IsNotFound(err) {
		t.Errorf("IsNotFound(%v) = false; want true", err)
	}
}

func TestUpdateWarehouse(t *testing.T) {
	name := "analytics"
	// The handler only records the request: assertions that stop the test must run in the test goroutine.
	var method, reqPath string
	var body []byte
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, reqPath = r.Method, r.URL.Path
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			t.Errorf("read body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(ResponseWithResult[Warehouse]{Result: Warehouse{ID: "wh-1", Name: name}})
	})

	got, err := client.UpdateWarehouse(context.Background(), "wh-1", WarehouseUpdate{Name: &name})
	if err != nil {
		t.Fatalf("UpdateWarehouse: %v", err)
	}
	if method != http.MethodPatch {
		t.Errorf("method = %q; want PATCH", method)
	}
	if reqPath != warehouseTestPath {
		t.Errorf("path = %q; want %q", reqPath, warehouseTestPath)
	}
	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatalf("unmarshal body %q: %v", body, err)
	}
	if diff := cmp.Diff(map[string]any{"name": "analytics"}, sent); diff != "" {
		t.Errorf("body mismatch (-want +got):\n%s", diff)
	}
	if got.Name != name {
		t.Errorf("Name = %q; want %q", got.Name, name)
	}
}

func TestGetWarehouse_DecodeErrorHasContext(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	})

	_, err := client.GetWarehouse(context.Background(), "wh-1")
	if err == nil || !strings.Contains(err.Error(), `decode warehouse "wh-1"`) {
		t.Errorf("err = %v; want it wrapped with the warehouse id", err)
	}
}
