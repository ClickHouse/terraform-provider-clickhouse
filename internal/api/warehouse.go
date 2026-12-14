package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// Warehouse is the subset of the warehouse returned by
// GET /organizations/{organizationId}/warehouses/{warehouseId} that the
// provider reads.
type Warehouse struct {
	Id   string `json:"id"`
	Name string `json:"name"`
}

// GetWarehouse returns the warehouse by ID. The API answers 404 when the
// warehouse is missing, belongs to another organization, or has no service the
// caller can view; check with IsNotFound.
func (c *ClientImpl) GetWarehouse(ctx context.Context, warehouseId string) (*Warehouse, error) {
	req, err := http.NewRequest(http.MethodGet, c.getOrgPath(fmt.Sprintf("/warehouses/%s", warehouseId)), nil)
	if err != nil {
		return nil, err
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	response := ResponseWithResult[Warehouse]{}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("unmarshal warehouse: %w", err)
	}

	return &response.Result, nil
}
