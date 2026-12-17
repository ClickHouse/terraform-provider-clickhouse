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

func TestGetWarehouse(t *testing.T) {
	want := Warehouse{Id: "wh-1", Name: "analytics"}

	client, _ := newUpgradeWindowTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %q; want GET", r.Method)
		}
		if r.URL.Path != "/organizations/org-1/warehouses/wh-1" {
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
	client, _ := newUpgradeWindowTestClient(t, func(w http.ResponseWriter, r *http.Request) {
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
	client, _ := newUpgradeWindowTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("method = %q; want PATCH", r.Method)
		}
		if r.URL.Path != "/organizations/org-1/warehouses/wh-1" {
			t.Errorf("path = %q", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		var got map[string]any
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("unmarshal body: %v", err)
		}
		if diff := cmp.Diff(map[string]any{"name": "analytics"}, got); diff != "" {
			t.Errorf("body mismatch (-want +got):\n%s", diff)
		}
		_ = json.NewEncoder(w).Encode(ResponseWithResult[Warehouse]{Result: Warehouse{Id: "wh-1", Name: name}})
	})

	got, err := client.UpdateWarehouse(context.Background(), "wh-1", WarehouseUpdate{Name: &name})
	if err != nil {
		t.Fatalf("UpdateWarehouse: %v", err)
	}
	if got.Name != name {
		t.Errorf("Name = %q; want %q", got.Name, name)
	}
}

func TestGetWarehouse_DecodeErrorHasContext(t *testing.T) {
	client, _ := newUpgradeWindowTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	})

	_, err := client.GetWarehouse(context.Background(), "wh-1")
	if err == nil || !strings.Contains(err.Error(), `decode warehouse "wh-1"`) {
		t.Errorf("err = %v; want it wrapped with the warehouse id", err)
	}
}
