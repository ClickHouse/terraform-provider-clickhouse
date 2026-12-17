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
	Id   string `json:"id"`
	Name string `json:"name"`
}

// WarehouseUpdate is the PATCH /warehouses/{id} request body. The API accepts only `name` for now.
type WarehouseUpdate struct {
	Name *string `json:"name,omitempty"`
}

func (c *ClientImpl) getWarehousePath(warehouseId string) string {
	return c.getOrgPath("/warehouses/" + url.PathEscape(warehouseId))
}

func (c *ClientImpl) GetWarehouse(ctx context.Context, warehouseId string) (*Warehouse, error) {
	req, err := http.NewRequest(http.MethodGet, c.getWarehousePath(warehouseId), nil)
	if err != nil {
		return nil, err
	}

	return c.doWarehouseRequest(ctx, req, warehouseId)
}

func (c *ClientImpl) UpdateWarehouse(ctx context.Context, warehouseId string, u WarehouseUpdate) (*Warehouse, error) {
	rb, err := json.Marshal(u)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPatch, c.getWarehousePath(warehouseId), bytes.NewReader(rb))
	if err != nil {
		return nil, err
	}

	return c.doWarehouseRequest(ctx, req, warehouseId)
}

func (c *ClientImpl) doWarehouseRequest(ctx context.Context, req *http.Request, warehouseId string) (*Warehouse, error) {
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	response := ResponseWithResult[Warehouse]{}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode warehouse %q: %w", warehouseId, err)
	}

	return &response.Result, nil
}
