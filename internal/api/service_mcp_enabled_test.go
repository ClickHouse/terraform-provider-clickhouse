package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestUpdateService_SendsMCPEnabled(t *testing.T) {
	var captured map[string]any
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &captured); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(ResponseWithResult[Service]{Result: Service{Id: testServiceID, MCPEnabled: boolPtr(true)}})
	})
	got, err := client.UpdateService(context.Background(), testServiceID, ServiceUpdate{MCPEnabled: boolPtr(true)})
	if err != nil {
		t.Fatalf("UpdateService: %v", err)
	}
	if captured["mcpEnabled"] != true {
		t.Errorf("mcpEnabled = %v; want true", captured["mcpEnabled"])
	}
	if got.MCPEnabled == nil || !*got.MCPEnabled {
		t.Errorf("response mcpEnabled = %v; want true", got.MCPEnabled)
	}
}

func TestUpdateService_OmitsUnsetMCPEnabled(t *testing.T) {
	var captured map[string]any
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &captured)
		_ = json.NewEncoder(w).Encode(ResponseWithResult[Service]{Result: Service{Id: testServiceID}})
	})
	if _, err := client.UpdateService(context.Background(), testServiceID, ServiceUpdate{Name: "renamed"}); err != nil {
		t.Fatalf("UpdateService: %v", err)
	}
	if _, ok := captured["mcpEnabled"]; ok {
		t.Errorf("PATCH body must omit mcpEnabled when unset; got %v", captured)
	}
}

func TestService_DecodesMCPEnabled(t *testing.T) {
	var services []Service
	if err := json.Unmarshal([]byte(`[{"id":"a","mcpEnabled":true},{"id":"b","mcpEnabled":false},{"id":"c"}]`), &services); err != nil {
		t.Fatal(err)
	}
	if services[0].MCPEnabled == nil || !*services[0].MCPEnabled {
		t.Errorf("service a: want true, got %v", services[0].MCPEnabled)
	}
	if services[1].MCPEnabled == nil || *services[1].MCPEnabled {
		t.Errorf("service b: want false, got %v", services[1].MCPEnabled)
	}
	if services[2].MCPEnabled != nil {
		t.Errorf("service c: want nil when omitted, got %v", *services[2].MCPEnabled)
	}
}
