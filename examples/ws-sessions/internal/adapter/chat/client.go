package chat

import (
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

var (
	ErrUnauthorized = errors.New("chat: invalid session")
	ErrUpstream     = errors.New("chat: upstream unavailable")
)

type meResponse struct {
	UserID string `json:"user_id"`
}

type Client struct {
	base       *url.URL
	cookieName string
	http       *http.Client
}

func New(baseURL, cookieName string) (*Client, error) {
	if cookieName == "" {
		cookieName = "session"
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("chat: parse base url: %w", err)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return nil, errors.New("chat: base url scheme must be http or https")
	}
	if base.Host == "" {
		return nil, errors.New("chat: base url has no host")
	}
	return &Client{
		base:       base,
		cookieName: cookieName,
		http: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) Authenticate(ctx context.Context, req *http.Request) (string, error) {
	cookie, err := req.Cookie(c.cookieName)
	if err != nil || cookie.Value == "" {
		return "", ErrUnauthorized
	}
	return c.Me(ctx, cookie.Value)
}

func (c *Client) Me(ctx context.Context, token string) (string, error) {
	u := c.base.JoinPath("me")

	out, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", fmt.Errorf("chat: build request: %w", err)
	}
	out.AddCookie(&http.Cookie{Name: c.cookieName, Value: token})

	resp, err := c.http.Do(out)
	if err != nil {
		return "", fmt.Errorf("chat: %w: %v", ErrUpstream, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		if resp.StatusCode == http.StatusUnauthorized {
			return "", ErrUnauthorized
		}
		return "", fmt.Errorf("chat: %w: status %d", ErrUpstream, resp.StatusCode)
	}

	var body meResponse
	dec := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if err := dec.Decode(&body); err != nil {
		return "", fmt.Errorf("chat: %w: %v", ErrUpstream, err)
	}
	if strings.TrimSpace(body.UserID) == "" {
		return "", fmt.Errorf("chat: %w", ErrUnauthorized)
	}
	return body.UserID, nil
}
