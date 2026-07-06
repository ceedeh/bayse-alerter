package bayseclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrEventNotFound = errors.New("event not found")

type Market struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Status        string  `json:"status"`
	Outcome1Label string  `json:"outcome1Label"`
	Outcome1Price float64 `json:"outcome1Price"`
	Outcome2Label string  `json:"outcome2Label"`
	Outcome2Price float64 `json:"outcome2Price"`
}

type Event struct {
	ID      string   `json:"id"`
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Status  string   `json:"status"`
	Markets []Market `json:"markets"`
}

// FindOutcome resolves an outcome label (case-insensitively) within a market and
// returns its canonical form as the API spells it (e.g. "Yes").
func (e Event) FindOutcome(marketID, outcome string) (string, bool) {
	for _, m := range e.Markets {
		if m.ID != marketID {
			continue
		}
		if strings.EqualFold(m.Outcome1Label, outcome) {
			return m.Outcome1Label, true
		}
		if strings.EqualFold(m.Outcome2Label, outcome) {
			return m.Outcome2Label, true
		}
	}
	return "", false
}

type Client struct {
	baseURL   string
	publicKey string
	http      *http.Client
}

func New(baseURL, publicKey string) *Client {
	return &Client{
		baseURL:   baseURL,
		publicKey: publicKey,
		http:      &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("X-Public-Key", c.publicKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("request %s: %w", path, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}
		return nil
	case http.StatusNotFound:
		return ErrEventNotFound
	default:
		return fmt.Errorf("unexpected status %d from %s", resp.StatusCode, path)
	}
}

func (c *Client) ResolveEvent(ctx context.Context, slug string) (Event, error) {
	var ev Event
	if err := c.do(ctx, "/pm/events/slug/"+url.PathEscape(slug)+"?currency=USD", &ev); err != nil {
		return Event{}, err
	}
	if ev.Slug == "" {
		ev.Slug = slug
	}
	return ev, nil
}

// EventPrices fetches the event and returns current prices in cents [0,100],
// keyed by marketID then outcome label.
func (c *Client) EventPrices(ctx context.Context, slug string) (map[string]map[string]float64, error) {
	ev, err := c.ResolveEvent(ctx, slug)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]float64, len(ev.Markets))
	for _, m := range ev.Markets {
		prices := make(map[string]float64, 2)
		if m.Outcome1Label != "" {
			prices[m.Outcome1Label] = toCents(m.Outcome1Price)
		}
		if m.Outcome2Label != "" {
			prices[m.Outcome2Label] = toCents(m.Outcome2Price)
		}
		out[m.ID] = prices
	}
	return out, nil
}

// toCents scales Bayse probabilities in [0,1] up to cents; values already in
// cents pass through.
func toCents(p float64) float64 {
	if p <= 1 {
		return p * 100
	}
	return p
}
