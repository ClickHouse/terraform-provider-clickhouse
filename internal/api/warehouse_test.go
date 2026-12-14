package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestGetWarehouse(t *testing.T) {
	expectedPath := "/organizations/org-1/warehouses/wh-1"
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %q; want GET", r.Method)
		}
		if r.URL.Path != expectedPath {
			t.Errorf("path = %q; want %q", r.URL.Path, expectedPath)
		}
		// Fields the provider does not model must not break decoding.
		_, _ = w.Write([]byte(`{"result":{"id":"wh-1","name":"analytics","provider":"aws","region":"us-east-1","settings":{"releaseChannel":"default"},"services":[{"id":"svc-1","name":"primary","isPrimary":true,"isReadonly":false,"state":"running"}]}}`))
	})

	got, err := client.GetWarehouse(context.Background(), "wh-1")
	if err != nil {
		t.Fatalf("GetWarehouse: %v", err)
	}
	if diff := cmp.Diff(&Warehouse{Id: "wh-1", Name: "analytics"}, got); diff != "" {
		t.Errorf("GetWarehouse mismatch (-want +got):\n%s", diff)
	}
}

func TestGetWarehouse_NotFound(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found","status":404}`))
	})

	_, err := client.GetWarehouse(context.Background(), "wh-1")
	if !IsNotFound(err) {
		t.Errorf("IsNotFound(err) = false; want true (err = %v)", err)
	}
}

func TestServiceJSON_DataWarehouseName(t *testing.T) {
	name := "analytics"
	for _, tc := range []struct {
		desc    string
		service Service
		want    any
	}{
		{desc: "set", service: Service{DataWarehouseName: &name}, want: "analytics"},
		{desc: "unset", service: Service{}, want: nil},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			rb, err := json.Marshal(tc.service)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var m map[string]any
			if err := json.Unmarshal(rb, &m); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if got := m["dataWarehouseName"]; got != tc.want {
				t.Errorf("dataWarehouseName = %v; want %v", got, tc.want)
			}
		})
	}
}
