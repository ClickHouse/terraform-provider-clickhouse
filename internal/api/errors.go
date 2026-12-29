package api

import (
	"errors"
	"strings"
)

// ErrServiceDeletionProtected is returned by DeleteService when the service has deletion protection turned on.
var ErrServiceDeletionProtected = errors.New("deletion protection is enabled for this service, turn it off before deleting the service")

// ErrPostgresDeletionProtected is returned by DeletePostgres when the Postgres service has deletion protection turned on.
var ErrPostgresDeletionProtected = errors.New("deletion protection is enabled for this Postgres service, turn it off before deleting the service")

// ErrDeleteRefusedAfterStop is wrapped with ErrServiceDeletionProtected only when DeleteService sent the stop before the API refused the DELETE.
var ErrDeleteRefusedAfterStop = errors.New("the service is stopped, start it again if you still need it")

// CreateErrorDetail returns the message of a failed create, with a warning unless the API rejected the request (4xx).
func CreateErrorDetail(err error) string {
	detail := err.Error()
	if strings.HasPrefix(detail, "status: 4") {
		return detail
	}
	return detail + "\n\nThe service may have been created anyway. Check the ClickHouse Cloud console before applying again, or you may end up with two services."
}

func IsNotFound(err error) bool {
	if err == nil {
		return false
	}

	return strings.HasPrefix(err.Error(), "status: 404")
}

func IsConflict(err error) bool {
	if err == nil {
		return false
	}

	return strings.HasPrefix(err.Error(), "status: 409")
}

// IsDeletionProtected returns true when err is the 409 the API returns for a
// DELETE on a service that has deletion protection turned on.
func IsDeletionProtected(err error) bool {
	return IsConflict(err) && strings.Contains(strings.ToLower(err.Error()), "deletion protection is enabled")
}

func IsForbidden(err error) bool {
	if err == nil {
		return false
	}

	return strings.HasPrefix(err.Error(), "status: 403")
}

// IsBadRequestWith returns true when err is a 400 whose body contains needle.
// Use to specialize diagnostics for documented client errors (e.g. the OpenAPI
// "cannot set upgrade window on a secondary service" 400).
func IsBadRequestWith(err error, needle string) bool {
	if err == nil {
		return false
	}

	msg := err.Error()
	return strings.HasPrefix(msg, "status: 400") && strings.Contains(msg, needle)
}

// IsServiceIdle returns true when err is the 424 FAILED_DEPENDENCY the
// ClickPipes API returns because the target ClickHouse service is idle.
// A 424 for a stopped service does NOT match: stopping is an explicit user
// action the provider must not override by waking the service.
func IsServiceIdle(err error) bool {
	return isServiceStateDependencyError(err, StateIdle)
}

// IsServiceAwaking returns true when err is the 424 FAILED_DEPENDENCY the
// ClickPipes API returns because the target ClickHouse service is already
// waking up, e.g. after another concurrent request woke it.
func IsServiceAwaking(err error) bool {
	return isServiceStateDependencyError(err, StateAwaking)
}

func isServiceStateDependencyError(err error, state string) bool {
	if err == nil {
		return false
	}

	msg := err.Error()
	return strings.HasPrefix(msg, "status: 424") && strings.Contains(msg, "Current state: "+state)
}

func is5xx(err error) bool {
	if err == nil {
		return false
	}

	return strings.HasPrefix(err.Error(), "status: 5")
}

// Is4xxPermanent reports whether err is a 4xx client error that will never
// resolve by retrying (bad request, unauthorized, forbidden, not found,
// etc.). Callers polling for a resource to reach some state should treat
// this as terminal, not as "not there yet".
//
// 429 (rate limited) is excluded: it is transient by definition, and it is
// the one 4xx doRequest itself retries rather than wrapping in
// backoff.Permanent (honoring X-RateLimit-Reset, within its own bounded
// backoff.WithMaxElapsedTime(61*time.Second) budget in
// doRequestWithStatus). If that budget is exhausted and a bare
// "status: 429" surfaces here, the caller's own backoff should keep
// retrying it rather than failing outright.
//
// Every other 4xx — 408 included — is wrapped in backoff.Permanent by
// doRequest's dispatch, so treating them as permanent here keeps both
// layers agreeing about the same status.
func Is4xxPermanent(err error) bool {
	if err == nil || !strings.HasPrefix(err.Error(), "status: 4") {
		return false
	}

	return !strings.HasPrefix(err.Error(), "status: 429")
}
