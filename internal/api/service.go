package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

type ServiceStateUpdate struct {
	Command string `json:"command"`
}

type ServiceResponseResult struct {
	Service  Service `json:"service"`
	Password string  `json:"password"`
}

type ServiceBody struct {
	Service Service `json:"service"`
}

// GetService - Returns service by ID
// GetServiceBase fetches only the core service object (GET /services/{id}). It
// does not make the additional sub-resource calls GetService makes (private
// endpoint config, backup configuration, query endpoints). Use it when those
// enriched fields are not needed.
func (c *ClientImpl) GetServiceBase(ctx context.Context, serviceId string) (*Service, error) {
	req, err := http.NewRequest(http.MethodGet, c.getServicePath(serviceId, ""), nil)
	if err != nil {
		return nil, err
	}
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	serviceResponse := ResponseWithResult[Service]{}
	err = json.Unmarshal(body, &serviceResponse)
	if err != nil {
		return nil, err
	}

	service := serviceResponse.Result
	return &service, nil
}

func (c *ClientImpl) GetService(ctx context.Context, serviceId string) (*Service, error) {
	service, err := c.GetServiceBase(ctx, serviceId)
	if err != nil {
		return nil, err
	}

	endpointConfigResponse, err := c.GetServicePrivateEndpointConfig(ctx, serviceId)
	if err != nil {
		return nil, err
	}

	service.PrivateEndpointConfig = endpointConfigResponse

	// Only primary services have backup settings.
	if service.IsPrimary != nil && *service.IsPrimary {
		backupConfiguration, err := c.GetBackupConfiguration(ctx, service.Id)
		if err != nil {
			return nil, err
		}

		service.BackupConfiguration = backupConfiguration

		// Snapshots are a beta feature gated behind an org flag; the endpoint 403s for orgs not enrolled. Treat
		// forbidden as "no snapshot config" so the read still succeeds — note that if an org loses the flag after
		// setting a config, this clears snapshot_configuration from state on the next refresh (a diff, not a failure).
		snapshotConfiguration, err := c.GetSnapshotConfiguration(ctx, service.Id)
		if err != nil {
			if !IsForbidden(err) {
				return nil, err
			}
		} else {
			service.SnapshotConfiguration = snapshotConfiguration
		}
	}

	queryEndpoints, err := c.GetQueryEndpoint(ctx, service.Id)
	if err != nil {
		return nil, err
	}

	service.QueryAPIEndpoints = queryEndpoints

	return service, nil
}

// ListServices - Returns all services in the organization, optionally
// narrowed by repeated `filter` query params (e.g. tag filters).
func (c *ClientImpl) ListServices(ctx context.Context, filters []string) ([]Service, error) {
	req, err := http.NewRequest(http.MethodGet, c.getOrgPath("/services"), nil)
	if err != nil {
		return nil, err
	}
	if len(filters) > 0 {
		q := req.URL.Query()
		for _, f := range filters {
			q.Add("filter", f)
		}
		req.URL.RawQuery = q.Encode()
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	resp := ResponseWithResult[[]Service]{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal services list: %w", err)
	}
	return resp.Result, nil
}

func (c *ClientImpl) CreateService(ctx context.Context, s Service) (*Service, string, error) {
	// Needed until we have alignment between service creation and replicaScaling calls.
	s.FixMemoryBounds()
	rb, err := json.Marshal(s)
	if err != nil {
		return nil, "", err
	}

	req, err := http.NewRequest(http.MethodPost, c.getServicePath("", ""), strings.NewReader(string(rb)))
	if err != nil {
		return nil, "", err
	}

	// No retries after a 5xx or a lost connection: the API has no idempotency key, so a replay could create a second billed service.
	body, err := c.doRequestWithStatus(ctx, req, false)
	if err != nil {
		return nil, "", err
	}

	serviceResponse := ResponseWithResult[ServiceResponseResult]{}
	err = json.Unmarshal(body, &serviceResponse)
	if err != nil {
		return nil, "", err
	}
	// Always rewrite the backup ID as we need to make Terraform state to work by API does not return it backup ID
	serviceResponse.Result.Service.BackupID = s.BackupID

	return &serviceResponse.Result.Service, serviceResponse.Result.Password, nil
}

func (c *ClientImpl) WaitForServiceState(ctx context.Context, serviceId string, stateChecker func(string) bool, maxWaitSeconds int) error {
	// Wait until service is in desired state
	checkState := func() error {
		// Only the state field is needed here, so poll the lightweight
		// getServiceState instead of the full GetService — this also
		// avoids requiring permissions on the private endpoint config,
		// backup configuration, and query endpoints sub-resources just to
		// wait for a state transition (e.g. right after creating a
		// service with a token scoped to only that one instance).
		state, err := c.getServiceState(ctx, serviceId)
		if is5xx(err) || Is4xxPermanent(err) {
			// 500s are automatically retried in `doRequest`. A 4xx other
			// than 429/408 (e.g. a missing permission) will never resolve
			// by retrying, and would otherwise be indistinguishable from
			// "still provisioning" for the full duration of
			// maxWaitSeconds. Either way, fail immediately instead.
			return backoff.Permanent(err)
		} else if err != nil {
			return err
		}

		if stateChecker(state) {
			return nil
		}

		return fmt.Errorf("service %s is in state %s", serviceId, state)
	}

	if maxWaitSeconds < 5 {
		maxWaitSeconds = 5
	}

	return backoff.Retry(checkState, backoff.WithContext(backoff.WithMaxRetries(backoff.NewConstantBackOff(5*time.Second), uint64(maxWaitSeconds/5)), ctx)) //nolint:gosec
}

// getServiceState returns just the service state. Unlike GetService it does
// not fan out to the private endpoint config, backup configuration and query
// endpoints sub-resources, so it is cheap enough to poll.
func (c *ClientImpl) getServiceState(ctx context.Context, serviceId string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, c.getServicePath(serviceId, ""), nil)
	if err != nil {
		return "", err
	}
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return "", err
	}

	serviceResponse := ResponseWithResult[Service]{}
	if err := json.Unmarshal(body, &serviceResponse); err != nil {
		return "", err
	}

	return serviceResponse.Result.State, nil
}

// wakeService asks the API to un-idle the service. The API rejects the "awake"
// command with a 400 when the service is not idle (e.g. already awaking).
func (c *ClientImpl) wakeService(ctx context.Context, serviceId string) error {
	rb, err := json.Marshal(ServiceStateUpdate{
		Command: serviceStateCommandAwake,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPatch, c.getServicePath(serviceId, "/state"), strings.NewReader(string(rb)))
	if err != nil {
		return err
	}

	_, err = c.doRequest(ctx, req)
	return err
}

// wakeIdleService wakes an idle service and tolerates losing a wake race:
// when several requests for the same service wake it concurrently, only the
// first awake command succeeds. The rest are fine as long as the service is
// already awaking or running.
func (c *ClientImpl) wakeIdleService(ctx context.Context, serviceId string) error {
	wakeErr := c.wakeService(ctx, serviceId)
	if wakeErr == nil {
		return nil
	}

	state, stateErr := c.getServiceState(ctx, serviceId)
	if stateErr != nil || !isServiceAwakingOrRunning(state) {
		return wakeErr
	}

	tflog.Info(ctx, "ClickHouse service was already woken up by another request; continuing", map[string]any{
		logFieldServiceID: serviceId,
	})
	return nil
}

func isServiceAwakingOrRunning(state string) bool {
	return state == StateAwaking || state == StateRunning
}

// waitForServiceRunning polls the service state until it is running — the
// only state in which the ClickPipes API accepts creations and updates
// (partially_running is NOT sufficient). It is a thin wrapper around
// WaitForServiceState for internal use (e.g. after wakeService).
func (c *ClientImpl) waitForServiceRunning(ctx context.Context, serviceId string, maxWaitSeconds int) error {
	return c.WaitForServiceState(ctx, serviceId, func(state string) bool { return state == StateRunning }, maxWaitSeconds)
}

func (c *ClientImpl) UpdateService(ctx context.Context, serviceId string, s ServiceUpdate) (*Service, error) {
	rb, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPatch, c.getServicePath(serviceId, ""), strings.NewReader(string(rb)))
	if err != nil {
		return nil, err
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	serviceResponse := ResponseWithResult[Service]{}
	err = json.Unmarshal(body, &serviceResponse)
	if err != nil {
		return nil, err
	}

	return &serviceResponse.Result, nil
}

func (c *ClientImpl) DeleteService(ctx context.Context, serviceId string) (*Service, error) {
	service, err := c.GetService(ctx, serviceId)
	if IsNotFound(err) {
		// That is what we want
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	// Stopping a protected service would take it offline for a delete the API is going to refuse.
	if service.DeletionProtection != nil && *service.DeletionProtection {
		return nil, ErrServiceDeletionProtected
	}

	stopSent := false
	if service.State != StateStopped && service.State != StateStopping {
		stopSent = true
		rb, _ := json.Marshal(ServiceStateUpdate{
			Command: "stop",
		})
		req, err := http.NewRequest(http.MethodPatch, c.getServicePath(serviceId, "/state"), strings.NewReader(string(rb)))
		if err != nil {
			return nil, err
		}

		_, err = c.doRequest(ctx, req)
		if IsNotFound(err) {
			// That is what we want
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	}

	err = c.WaitForServiceState(ctx, serviceId, func(state string) bool { return state == StateStopped }, 10*60)
	if IsNotFound(err) {
		// That is what we want
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	// The API may return 409 Conflict if the service is still transitioning
	// on the backend despite reporting as stopped. Retry the DELETE in that case.
	var body []byte
	deleteService := func() error {
		req, err := http.NewRequest(http.MethodDelete, c.getServicePath(serviceId, ""), nil)
		if err != nil {
			return backoff.Permanent(err)
		}
		body, err = c.doRequest(ctx, req)
		if IsNotFound(err) {
			// That is what we want; signal success so the caller can return nil.
			return nil
		}
		if IsDeletionProtected(err) && stopSent {
			return backoff.Permanent(fmt.Errorf("%w: %w: %w", ErrServiceDeletionProtected, ErrDeleteRefusedAfterStop, err))
		}
		if IsDeletionProtected(err) {
			return backoff.Permanent(fmt.Errorf("%w: %w", ErrServiceDeletionProtected, err))
		}
		if IsConflict(err) {
			// Service is still transitioning; retry.
			return err
		}
		if err != nil {
			return backoff.Permanent(err)
		}
		return nil
	}

	err = backoff.Retry(deleteService, backoff.WithMaxRetries(backoff.NewConstantBackOff(10*time.Second), 90))
	if IsNotFound(err) {
		// That is what we want
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if body == nil {
		// Deleted before we could read a response body (404 path above exited early).
		return nil, nil
	}

	serviceResponse := ResponseWithResult[ServiceResponseResult]{}
	err = json.Unmarshal(body, &serviceResponse)
	if err != nil {
		return nil, err
	}

	// Wait until service is deleted
	checkDeleted := func() error {
		_, err := c.GetService(ctx, serviceId)
		if IsNotFound(err) {
			// That is what we want
			return nil
		} else if err != nil {
			return err
		}

		return fmt.Errorf("service %s is not deleted yet", serviceId)
	}

	// Wait for up to 5 minutes for the service to be deleted
	err = backoff.Retry(checkDeleted, backoff.WithMaxRetries(backoff.NewConstantBackOff(5*time.Second), 60))
	if err != nil {
		return nil, fmt.Errorf("service %s was not deleted in the allocated time", serviceId)
	}

	return &serviceResponse.Result.Service, nil
}

func (c *ClientImpl) RotateTDEKey(ctx context.Context, serviceId string, keyId string) error {
	rb, err := json.Marshal(ServiceKeyRotation{TransparentDataEncryptionKeyId: keyId})
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPatch, c.getServicePath(serviceId, ""), strings.NewReader(string(rb)))
	if err != nil {
		return err
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return err
	}

	serviceResponse := ResponseWithResult[Service]{}
	err = json.Unmarshal(body, &serviceResponse)
	if err != nil {
		return err
	}

	return nil
}
