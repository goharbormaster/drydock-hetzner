package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

// HetznerClient is a Hetzner Cloud (api.hetzner.cloud/v1) drydock.
type HetznerClient struct {
	baseURL            string
	token              string
	httpClient         *http.Client
	additional         map[string]string
	operationTimeout   time.Duration
	ipLookupTimeout    time.Duration
	ipPollInterval     time.Duration
	serverPollInterval time.Duration
}

func (c *HetznerClient) Init(config model.PluginConfig) error {
	token := strings.TrimSpace(config.Conn["apiToken"])
	if token == "" {
		return fmt.Errorf("missing 'apiToken' in connection config")
	}
	baseURL := strings.TrimSpace(config.Conn["baseURL"])
	if baseURL == "" {
		baseURL = defaultAPIBaseURL
	}
	parsed, err := url.ParseRequestURI(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("invalid 'baseURL' %q: must be a valid http or https URL", baseURL)
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if !strings.HasSuffix(baseURL, "/v1") {
		baseURL += "/v1"
	}
	c.baseURL = baseURL
	c.token = token
	c.additional = config.Additional
	c.operationTimeout = secondsSetting(config.Settings, "operationTimeoutSeconds", defaultOperationTimeout)
	c.ipLookupTimeout = secondsSetting(config.Settings, "ipLookupTimeoutSeconds", defaultIPLookupTimeout)
	c.ipPollInterval = secondsSetting(config.Settings, "ipPollIntervalSeconds", defaultIPPollInterval)
	c.serverPollInterval = defaultServerPollInterval
	c.httpClient = &http.Client{Timeout: c.operationTimeout}
	return nil
}

// secondsSetting parses an integer-seconds plugin setting, falling
// back (with a warning) when unset, non-numeric, or non-positive.
func secondsSetting(settings map[string]string, key string, fallback time.Duration) time.Duration {
	raw, ok := settings[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	secs, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || secs <= 0 {
		slog.Warn("ignoring invalid plugin setting value, using default",
			"key", key, "value", raw, "default", fallback.String())
		return fallback
	}
	return time.Duration(secs) * time.Second
}

func (c *HetznerClient) opTimeout() time.Duration {
	if c.operationTimeout > 0 {
		return c.operationTimeout
	}
	return defaultOperationTimeout
}

func (c *HetznerClient) ipTimeout() time.Duration {
	if c.ipLookupTimeout > 0 {
		return c.ipLookupTimeout
	}
	return defaultIPLookupTimeout
}

func (c *HetznerClient) pollInterval() time.Duration {
	if c.ipPollInterval > 0 {
		return c.ipPollInterval
	}
	return defaultIPPollInterval
}

type apiErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// doJSON performs one authenticated API call and decodes the JSON
// response envelope's data into out (out may be nil).
func (c *HetznerClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr apiErrorBody
		msg := strings.TrimSpace(string(respBody))
		if json.Unmarshal(respBody, &apiErr) == nil && apiErr.Error.Message != "" {
			msg = fmt.Sprintf("%s: %s", apiErr.Error.Code, apiErr.Error.Message)
		}
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	if out != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("decode %s %s response: %w", method, path, err)
		}
	}
	return nil
}
