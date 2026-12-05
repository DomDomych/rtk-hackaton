package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"rtk-hackaton/forecast-api/internal/forecast"
)

const inventoryLimit = 64 << 20

type InventoryClient struct {
	BaseURL string
	HTTP    *http.Client
}

func (i InventoryClient) Read(ctx context.Context, requestID string) (forecast.Snapshot, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(i.BaseURL, "/")+"/api/inventory/state", nil)
	if err != nil {
		return forecast.Snapshot{}, err
	}
	request.Header.Set("X-Request-ID", requestID)
	response, err := i.HTTP.Do(request)
	if err != nil {
		return forecast.Snapshot{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return forecast.Snapshot{}, errors.New("inventory state unavailable")
	}
	body := &io.LimitedReader{R: response.Body, N: inventoryLimit + 1}
	decoder := json.NewDecoder(body)
	var snapshot forecast.Snapshot
	if err := decoder.Decode(&snapshot); err != nil {
		return forecast.Snapshot{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF || body.N <= 0 ||
		snapshot.Version == "" || snapshot.Warehouses == nil || snapshot.Materials == nil || snapshot.Stock == nil || snapshot.Requests == nil {
		return forecast.Snapshot{}, errors.New("invalid or oversized inventory snapshot")
	}
	return snapshot, nil
}
