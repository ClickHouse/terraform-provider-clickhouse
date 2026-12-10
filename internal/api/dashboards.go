package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

type DashboardRequest struct {
	Name   string          `json:"name"`
	Config json.RawMessage `json:"config,omitempty"`
}

type Dashboard struct {
	DashboardRequest
	ID string `json:"id"`
}

type DashboardListItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *ClientImpl) dashboardsPath(serviceID, dashboardID string) string {
	path := c.getServicePath(serviceID, "/dashboards")
	if dashboardID != "" {
		path += "/" + url.PathEscape(dashboardID)
	}
	return path
}

func (c *ClientImpl) doDashboardRequest(ctx context.Context, method, path string, payload *DashboardRequest, status int, op string) (*Dashboard, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode %s request: %w", op, err)
		}
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, path, body)
	if err != nil {
		return nil, fmt.Errorf("create %s request: %w", op, err)
	}

	respBody, err := c.doRequestWithAcceptedStatus(ctx, req, status)
	if err != nil {
		return nil, err
	}

	var response ResponseWithResult[Dashboard]
	if err := json.Unmarshal(respBody, &response); err != nil {
		return nil, fmt.Errorf("decode %s response: %w", op, err)
	}
	return &response.Result, nil
}

func (c *ClientImpl) ListDashboards(ctx context.Context, serviceID string) ([]DashboardListItem, error) {
	return listAll[DashboardListItem](ctx, c, c.dashboardsPath(serviceID, ""), nil)
}

func (c *ClientImpl) CreateDashboard(ctx context.Context, serviceID string, dashboard DashboardRequest) (*Dashboard, error) {
	return c.doDashboardRequest(ctx, http.MethodPost, c.dashboardsPath(serviceID, ""), &dashboard, http.StatusCreated, "create dashboard")
}

func (c *ClientImpl) GetDashboard(ctx context.Context, serviceID, dashboardID string) (*Dashboard, error) {
	return c.doDashboardRequest(ctx, http.MethodGet, c.dashboardsPath(serviceID, dashboardID), nil, http.StatusOK, "get dashboard")
}

func (c *ClientImpl) UpdateDashboard(ctx context.Context, serviceID, dashboardID string, dashboard DashboardRequest) (*Dashboard, error) {
	return c.doDashboardRequest(ctx, http.MethodPut, c.dashboardsPath(serviceID, dashboardID), &dashboard, http.StatusOK, "update dashboard")
}

func (c *ClientImpl) DeleteDashboard(ctx context.Context, serviceID, dashboardID string) error {
	req, err := http.NewRequest(http.MethodDelete, c.dashboardsPath(serviceID, dashboardID), nil)
	if err != nil {
		return fmt.Errorf("create delete dashboard request: %w", err)
	}
	_, err = c.doRequest(ctx, req)
	return err
}
