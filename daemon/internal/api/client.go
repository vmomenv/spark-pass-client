package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	BaseURL     string
	AccessToken string
	DeviceToken string
	HTTP        *http.Client
}

type Record struct {
	Module    string          `json:"module"`
	Revision  int64           `json:"revision"`
	UpdatedAt time.Time       `json:"updatedAt"`
	Data      json.RawMessage `json:"data"`
}

type Status struct {
	Module    string    `json:"module"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type DeviceCredentials struct {
	DeviceID     string `json:"deviceId"`
	DeviceToken  string `json:"deviceToken"`
	RecoveryCode string `json:"recoveryCode,omitempty"`
}

type Device struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Platform   string     `json:"platform"`
	LastSeenAt *time.Time `json:"lastSeenAt"`
	RevokedAt  *time.Time `json:"revokedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

type APIError struct {
	Status  int
	Code    string
	Current *Record
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("sync api returned %d: %s", e.Status, e.Code)
	}
	return fmt.Sprintf("sync api returned %d", e.Status)
}

var (
	ErrUnauthorized           = errors.New("sync api unauthorized")
	ErrDeviceApprovalRequired = errors.New("device approval required")
)

func New(baseURL, accessToken, deviceToken string) *Client {
	return &Client{
		BaseURL:     strings.TrimSuffix(baseURL, "/"),
		AccessToken: accessToken,
		DeviceToken: deviceToken,
		HTTP:        &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *Client) RegisterDevice(ctx context.Context, name, platform, recoveryCode, approverToken string) (*DeviceCredentials, error) {
	body := map[string]string{"name": name, "platform": platform}
	var credentials DeviceCredentials
	err := c.do(ctx, http.MethodPost, "/v1/devices", body, &credentials, func(request *http.Request) {
		if recoveryCode != "" {
			request.Header.Set("X-Recovery-Code", recoveryCode)
		}
		if approverToken != "" {
			request.Header.Set("X-Device-Token", approverToken)
		}
	})
	if err != nil {
		return nil, err
	}
	return &credentials, nil
}

func (c *Client) Get(ctx context.Context, module string) (*Record, error) {
	var record Record
	err := c.do(ctx, http.MethodGet, "/v1/sync/"+url.PathEscape(module), nil, &record, c.withDevice)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &record, nil
}

func (c *Client) Put(ctx context.Context, module string, baseRevision int64, data json.RawMessage) (*Record, error) {
	body := struct {
		BaseRevision int64           `json:"baseRevision"`
		Data         json.RawMessage `json:"data"`
	}{BaseRevision: baseRevision, Data: data}

	var record Record
	err := c.do(ctx, http.MethodPut, "/v1/sync/"+url.PathEscape(module), body, &record, c.withDevice)
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (c *Client) Status(ctx context.Context) ([]Status, error) {
	var response struct {
		Modules []Status `json:"modules"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/sync/status", nil, &response, c.withDevice); err != nil {
		return nil, err
	}
	return response.Modules, nil
}

func (c *Client) ListDevices(ctx context.Context) ([]Device, error) {
	var response struct {
		Devices []Device `json:"devices"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/devices", nil, &response, c.withDevice); err != nil {
		return nil, err
	}
	return response.Devices, nil
}

func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(id), nil, nil, c.withDevice)
}

func (c *Client) DeleteAccount(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/v1/sync", nil, nil, c.withDevice)
}

func (c *Client) withDevice(request *http.Request) {
	if c.DeviceToken != "" {
		request.Header.Set("X-Device-Token", c.DeviceToken)
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any, result any, decorate func(*http.Request)) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}

	request, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.AccessToken != "" {
		request.Header.Set("Authorization", "Bearer "+c.AccessToken)
	}
	if decorate != nil {
		decorate(request)
	}

	response, err := c.HTTP.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024))
	if err != nil {
		return err
	}

	if response.StatusCode >= 400 {
		apiErr := &APIError{Status: response.StatusCode}
		var payload struct {
			Error   string  `json:"error"`
			Current *Record `json:"current"`
		}
		if json.Unmarshal(data, &payload) == nil {
			apiErr.Code = payload.Error
			apiErr.Current = payload.Current
		}
		switch response.StatusCode {
		case http.StatusUnauthorized:
			return errors.Join(ErrUnauthorized, apiErr)
		case http.StatusForbidden:
			if apiErr.Code == "forbidden" || apiErr.Code == "device_approval_required" {
				return errors.Join(ErrDeviceApprovalRequired, apiErr)
			}
		}
		return apiErr
	}

	if result != nil && len(data) > 0 {
		if err := json.Unmarshal(data, result); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
