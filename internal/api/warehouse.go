package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Warehouse is the subset of the OpenAPI WarehouseV1 shape the provider reads.
type Warehouse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// WarehouseUpdate is the PATCH /warehouses/{id} request body. The API accepts only `name` for now.
type WarehouseUpdate struct {
	Name *string `json:"name,omitempty"`
}

func (c *ClientImpl) getWarehousePath(warehouseID string) string {
	return c.getOrgPath("/warehouses/" + url.PathEscape(warehouseID))
}

func (c *ClientImpl) GetWarehouse(ctx context.Context, warehouseID string) (*Warehouse, error) {
	req, err := http.NewRequest(http.MethodGet, c.getWarehousePath(warehouseID), nil)
	if err != nil {
		return nil, err
	}

	return c.doWarehouseRequest(ctx, req, warehouseID)
}

func (c *ClientImpl) UpdateWarehouse(ctx context.Context, warehouseID string, u WarehouseUpdate) (*Warehouse, error) {
	rb, err := json.Marshal(u)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPatch, c.getWarehousePath(warehouseID), bytes.NewReader(rb))
	if err != nil {
		return nil, err
	}

	return c.doWarehouseRequest(ctx, req, warehouseID)
}

func (c *ClientImpl) doWarehouseRequest(ctx context.Context, req *http.Request, warehouseID string) (*Warehouse, error) {
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	response := ResponseWithResult[Warehouse]{}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode warehouse %q: %w", warehouseID, err)
	}

	return &response.Result, nil
}
