package alerting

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

	"github.com/kamil-koziol/pingo/internal/contextx"
)

type AppriseAlerter struct {
	serverURL string
	key       string
	urls      []string
	client    *http.Client
}

func NewAppriseAlerter(serverURL, key string, urls []string) (*AppriseAlerter, error) {
	if serverURL == "" {
		return nil, errors.New("apprise: server_url is required")
	}
	if key == "" && len(urls) == 0 {
		return nil, errors.New("apprise: either key or urls is required")
	}
	if key != "" && len(urls) > 0 {
		return nil, errors.New("apprise: key and urls are mutually exclusive")
	}

	return &AppriseAlerter{
		serverURL: strings.TrimRight(serverURL, "/"),
		key:       key,
		urls:      urls,
		client:    &http.Client{Timeout: 10 * time.Second},
	}, nil
}

func (a *AppriseAlerter) getTextForEvent(event Event) (title, bodyText, alertType string, err error) {
	switch e := event.(type) {
	case *ServiceDownEvent:
		return "Service Down",
			fmt.Sprintf("%s: is down! received %d, expected %d", e.ServiceName, e.StatusCode, e.ExpectedStatus),
			"failure", nil
	case *ServiceRecoveredEvent:
		return "Service Recovered",
			fmt.Sprintf("%s: recovered", e.ServiceName),
			"success", nil
	default:
		return "", "", "", ErrUnsupported
	}
}

func (a *AppriseAlerter) endpoint() (string, error) {
	if a.key != "" {
		return url.JoinPath(a.serverURL, "notify", a.key)
	}
	return url.JoinPath(a.serverURL, "notify")
}

func (a *AppriseAlerter) Publish(ctx context.Context, event Event) error {
	title, bodyText, alertType, err := a.getTextForEvent(event)
	if err != nil {
		return fmt.Errorf("unable to get message for event: %w", err)
	}

	endpoint, err := a.endpoint()
	if err != nil {
		return fmt.Errorf("apprise: build url: %w", err)
	}

	payload := map[string]any{
		"title": title,
		"body":  bodyText,
		"type":  alertType,
	}
	if a.key == "" {
		payload["urls"] = a.urls
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("apprise: marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("apprise: new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("apprise: request: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		if err := resp.Body.Close(); err != nil {
			contextx.Logger(ctx).ErrorContext(ctx, "close body", "error", err)
		}
	}()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("apprise error: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}

	return nil
}
