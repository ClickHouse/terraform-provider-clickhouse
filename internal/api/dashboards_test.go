package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestDashboardCRUD(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	request := DashboardRequest{
		Name:   "Service health",
		Config: json.RawMessage(`{"panels":[{"id":"summary","type":"text","text":"Overview","position":{"x":0,"y":0,"w":12,"h":4}}],"filters":{"env":{"defaultValue":"prod","filterType":"string"}},"settings":{"rowLimit":100}}`),
	}
	want := Dashboard{DashboardRequest: request, ID: "dash-1"}
	const basePath = "/organizations/" + testOrgID + "/services/service-1/dashboards"

	var requests []string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			var got DashboardRequest
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if diff := cmp.Diff(request, got); diff != "" {
				t.Errorf("request mismatch (-want +got):\n%s", diff)
			}
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		if r.Method != http.MethodDelete {
			_ = json.NewEncoder(w).Encode(ResponseWithResult[Dashboard]{Result: want})
		}
	})

	for _, tc := range []struct {
		name string
		call func() (*Dashboard, error)
	}{
		{"create", func() (*Dashboard, error) { return client.CreateDashboard(ctx, "service-1", request) }},
		{"get", func() (*Dashboard, error) { return client.GetDashboard(ctx, "service-1", "dash-1") }},
		{"update", func() (*Dashboard, error) { return client.UpdateDashboard(ctx, "service-1", "dash-1", request) }},
	} {
		got, err := tc.call()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if diff := cmp.Diff(&want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", tc.name, diff)
		}
	}
	if err := client.DeleteDashboard(ctx, "service-1", "dash-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}

	wantReqs := []string{"POST " + basePath, "GET " + basePath + "/dash-1", "PUT " + basePath + "/dash-1", "DELETE " + basePath + "/dash-1"}
	if diff := cmp.Diff(wantReqs, requests); diff != "" {
		t.Errorf("requests mismatch (-want +got):\n%s", diff)
	}
}

func TestListDashboards_WalksEveryPage(t *testing.T) {
	t.Parallel()
	var queries []url.Values
	pages := cursorPages(t, map[string]string{
		"":   `{"result":[{"id":"d1","name":"One"}],"limit":1,"totalCount":2,"nextCursor":"c1"}`,
		"c1": `{"result":[{"id":"d2","name":"Two"}],"limit":1,"totalCount":2,"nextCursor":null}`,
	}, &queries)
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if want := "/organizations/" + testOrgID + "/services/service-1/dashboards"; r.URL.Path != want {
			t.Errorf("path = %q, want %q", r.URL.Path, want)
		}
		pages(w, r)
	})

	got, err := client.ListDashboards(context.Background(), "service-1")
	if err != nil {
		t.Fatalf("ListDashboards: %v", err)
	}
	if diff := cmp.Diff([]DashboardListItem{{ID: "d1", Name: "One"}, {ID: "d2", Name: "Two"}}, got); diff != "" {
		t.Errorf("dashboards mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]url.Values{{}, {"cursor": {"c1"}}}, queries); diff != "" {
		t.Errorf("queries mismatch (-want +got):\n%s", diff)
	}
}

func TestDashboardEdgeCases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.Header.Get("Content-Type") != "":
			var raw map[string]any
			_ = json.NewDecoder(r.Body).Decode(&raw)
			if raw["name"] == "Minimal" {
				if _, ok := raw["config"]; ok {
					t.Errorf("expected config omitted, got %v", raw)
				}
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(ResponseWithResult[Dashboard]{Result: Dashboard{ID: "d1", DashboardRequest: DashboardRequest{Name: "Minimal"}}})
				return
			}
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/organizations/"+testOrgID+"/services/service-1/dashboards/bad-json":
			_, _ = w.Write([]byte("{bad"))
		case r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusConflict)
		}
	})

	if _, err := client.CreateDashboard(ctx, "service-1", DashboardRequest{Name: "Minimal"}); err != nil {
		t.Fatalf("CreateDashboard minimal: %v", err)
	}
	if _, err := client.CreateDashboard(ctx, "service-1", DashboardRequest{Name: "Bad", Config: json.RawMessage("{bad")}); err == nil {
		t.Error("CreateDashboard should fail on invalid JSON config")
	}
	if _, err := client.CreateDashboard(ctx, "service-1", DashboardRequest{Name: "WrongStatus"}); err == nil {
		t.Error("CreateDashboard should reject 200")
	}
	if _, err := client.GetDashboard(ctx, "service-1", "missing"); !IsNotFound(err) {
		t.Errorf("GetDashboard err = %v; want 404", err)
	}
	if _, err := client.GetDashboard(ctx, "service-1", "bad-json"); err == nil {
		t.Error("GetDashboard should fail on invalid JSON")
	}
	if _, err := client.UpdateDashboard(ctx, "service-1", "user-owned", DashboardRequest{Name: "X"}); !IsConflict(err) {
		t.Errorf("UpdateDashboard err = %v; want 409", err)
	}
	if err := client.DeleteDashboard(ctx, "service-1", "user-owned"); !IsConflict(err) {
		t.Errorf("DeleteDashboard err = %v; want 409", err)
	}
}
