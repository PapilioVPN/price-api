package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// CheckHealth checks the public application contract, including dependency health.
func CheckHealth(ctx context.Context, url string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if response.StatusCode != http.StatusOK {
		return errors.New("health endpoint did not return HTTP 200")
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&body); err != nil {
		return errors.New("health endpoint returned invalid JSON")
	}
	if !body.Success || body.Data.Status != "ok" {
		return errors.New("application or dependencies are unhealthy")
	}
	return nil
}
