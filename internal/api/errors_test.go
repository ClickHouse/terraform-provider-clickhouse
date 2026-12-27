package api

import (
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
)

func TestCreateErrorDetail(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantHint bool
	}{
		{name: "500", err: errors.New("status: 500, body: internal error"), wantHint: true},
		{name: "lost connection", err: &url.Error{Op: "Post", URL: "https://api.clickhouse.cloud", Err: io.EOF}, wantHint: true},
		{name: "400", err: errors.New("status: 400, body: bad request")},
		{name: "429", err: errors.New("status: 429, body: too many requests")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CreateErrorDetail(tc.err)
			if !strings.HasPrefix(got, tc.err.Error()) {
				t.Errorf("CreateErrorDetail() = %q; want it to start with %q", got, tc.err)
			}
			if hint := strings.Contains(got, "may have been created anyway"); hint != tc.wantHint {
				t.Errorf("CreateErrorDetail() = %q; hint = %v, want %v", got, hint, tc.wantHint)
			}
		})
	}
}

func TestIsForbidden(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "403", err: errors.New("status: 403, body: forbidden"), want: true},
		{name: "404 is not forbidden", err: errors.New("status: 404, body: not found"), want: false},
		{name: "non-status error", err: errors.New("connection refused"), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsForbidden(tc.err); got != tc.want {
				t.Errorf("IsForbidden(%v) = %v; want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestIsDeletionProtected(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{
			name: "409 for a protected service",
			err:  errors.New(`status: 409, body: {"error":"CONFLICT: Deletion protection is enabled for this service. Turn it off before deleting the service.","status":409}`),
			want: true,
		},
		{
			name: "409 for a protected service with different casing",
			err:  errors.New(`status: 409, body: {"error":"CONFLICT: deletion protection is enabled for this service.","status":409}`),
			want: true,
		},
		{
			name: "409 for a service still transitioning",
			err:  errors.New(`status: 409, body: {"error":"CONFLICT: Service is not stopped","status":409}`),
			want: false,
		},
		{
			name: "non-409 mentioning deletion protection",
			err:  errors.New("status: 400, body: Deletion protection is enabled"),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsDeletionProtected(tc.err); got != tc.want {
				t.Errorf("IsDeletionProtected(%v) = %v; want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestIsServiceIdle(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{
			name: "424 for idle service",
			err:  errors.New(`status: 424, body: {"requestId":"x","error":"FAILED_DEPENDENCY: ClickPipe creation is allowed only when the ClickHouse service is running. Current state: idle","status":424}`),
			want: true,
		},
		{
			name: "424 for stopped service must not trigger a wake",
			err:  errors.New(`status: 424, body: {"requestId":"x","error":"FAILED_DEPENDENCY: ClickPipe creation is allowed only when the ClickHouse service is running. Current state: stopped","status":424}`),
			want: false,
		},
		{
			name: "non-424 mentioning idle",
			err:  errors.New("status: 400, body: Current state: idle"),
			want: false,
		},
		{name: "non-status error", err: errors.New("connection refused"), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsServiceIdle(tc.err); got != tc.want {
				t.Errorf("IsServiceIdle(%v) = %v; want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestIsServiceAwaking(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{
			name: "424 for awaking service",
			err:  errors.New(`status: 424, body: {"requestId":"x","error":"FAILED_DEPENDENCY: ClickPipe creation is allowed only when the ClickHouse service is running. Current state: awaking","status":424}`),
			want: true,
		},
		{
			name: "424 for idle service",
			err:  errors.New(`status: 424, body: {"requestId":"x","error":"FAILED_DEPENDENCY: ClickPipe creation is allowed only when the ClickHouse service is running. Current state: idle","status":424}`),
			want: false,
		},
		{
			name: "non-424 mentioning awaking",
			err:  errors.New("status: 400, body: Current state: awaking"),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsServiceAwaking(tc.err); got != tc.want {
				t.Errorf("IsServiceAwaking(%v) = %v; want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestIsBadRequestWith(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		needle string
		want   bool
	}{
		{
			name:   "400 with matching needle",
			err:    errors.New("status: 400, body: cannot set upgrade window on a secondary service"),
			needle: "secondary service",
			want:   true,
		},
		{
			name:   "400 without matching needle",
			err:    errors.New("status: 400, body: malformed request"),
			needle: "secondary service",
			want:   false,
		},
		{
			name:   "403 even with matching body",
			err:    errors.New("status: 403, body: secondary service"),
			needle: "secondary service",
			want:   false,
		},
		{name: "nil", err: nil, needle: "anything", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsBadRequestWith(tc.err, tc.needle); got != tc.want {
				t.Errorf("IsBadRequestWith(%v, %q) = %v; want %v", tc.err, tc.needle, got, tc.want)
			}
		})
	}
}

func TestIs4xxPermanent(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "403 is permanent", err: errors.New("status: 403, body: forbidden"), want: true},
		{name: "400 is permanent", err: errors.New("status: 400, body: bad request"), want: true},
		{name: "404 is permanent", err: errors.New("status: 404, body: not found"), want: true},
		{name: "429 is NOT permanent - rate limiting is transient and doRequest retries it", err: errors.New("status: 429, body: too many requests"), want: false},
		{name: "408 is permanent - doRequest wraps it in backoff.Permanent, so both layers agree", err: errors.New("status: 408, body: request timeout"), want: true},
		{name: "5xx is not a 4xx at all", err: errors.New("status: 503, body: unavailable"), want: false},
		{name: "non-status error", err: errors.New("connection refused"), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Is4xxPermanent(tc.err); got != tc.want {
				t.Errorf("Is4xxPermanent(%v) = %v; want %v", tc.err, got, tc.want)
			}
		})
	}
}
