package api

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestServiceCreates_DoNotReplayFailedRequests(t *testing.T) {
	ctx := context.Background()
	creates := []struct {
		name string
		call func(*ClientImpl) error
	}{
		{name: "service", call: func(c *ClientImpl) error {
			_, _, err := c.CreateService(ctx, Service{Name: "s"})
			return err
		}},
		{name: "postgres", call: func(c *ClientImpl) error {
			_, _, err := c.CreatePostgres(ctx, PostgresCreate{Name: "s"})
			return err
		}},
		{name: "postgres restore", call: func(c *ClientImpl) error {
			_, err := c.RestorePostgres(ctx, "source", PostgresRestoreRequest{Name: "s"})
			return err
		}},
		{name: "postgres read replica", call: func(c *ClientImpl) error {
			_, err := c.CreatePostgresReadReplica(ctx, "source", PostgresReadReplicaRequest{Name: "s"})
			return err
		}},
	}
	failures := []struct {
		name    string
		fail    func(http.ResponseWriter)
		wantErr string
	}{
		{name: "500", fail: func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) }, wantErr: "status: 500"},
		{name: "lost connection", fail: func(http.ResponseWriter) { panic(http.ErrAbortHandler) }, wantErr: "EOF"},
	}

	for _, create := range creates {
		for _, failure := range failures {
			t.Run(create.name+"/"+failure.name, func(t *testing.T) {
				t.Parallel()
				var calls atomic.Int32
				client, _ := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
					if calls.Add(1) == 1 {
						failure.fail(w)
						return
					}
					_, _ = w.Write([]byte(`{"result":{}}`))
				})

				err := create.call(client)
				if err == nil || !strings.Contains(err.Error(), failure.wantErr) {
					t.Errorf("err = %v; want %q", err, failure.wantErr)
				}
				if got := calls.Load(); got != 1 {
					t.Errorf("calls = %d; want 1", got)
				}
			})
		}
	}
}
