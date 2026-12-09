// Package api is a small client for the public Hyperbolic API.
package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the production API.
const DefaultBaseURL = "https://api.hyperbolic.ai"

// Cloudflare in front of the API refuses some default client User-Agents, so always send our own.
const userAgent = "hyperbolic-cli"

const requestTimeout = 15 * time.Second

// Client calls the Hyperbolic API. APIKey is optional: the endpoints used
// here are public, and a key only adds what the account is entitled to see.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New returns a Client for the API at baseURL.
func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: baseURL,
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: requestTimeout},
	}
}

// StatusError is a response with a status other than 200.
type StatusError struct {
	Host string
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s returned HTTP %d", e.Host, e.Code)
}

// Unauthorized reports whether the API refused the caller.
func (e *StatusError) Unauthorized() bool {
	return e.Code == http.StatusUnauthorized || e.Code == http.StatusForbidden
}

// RentalOption is one GPU configuration the API offers to rent. Pointer
// fields are ones the API leaves out when it has nothing to report.
type RentalOption struct {
	Enabled              bool     `json:"enabled"`
	CostPerHourCents     float64  `json:"costPerHourCents"`
	Region               string   `json:"region"`
	GPUType              string   `json:"gpuType"`
	GPUCount             int      `json:"gpuCount"`
	MachineType          string   `json:"machineType"`
	ConnectionType       string   `json:"connectionType,omitempty"`
	TotalAvailable       *int     `json:"totalAvailable,omitempty"`
	SpotOnly             bool     `json:"spotOnly,omitempty"`
	SupportsSpot         bool     `json:"supportsSpot,omitempty"`
	SpotCostPerHourCents *float64 `json:"spotCostPerHourCents,omitempty"`
	SpotAvailable        *int     `json:"spotAvailable,omitempty"`
	SpotNoticeSeconds    *int     `json:"spotNoticeSeconds,omitempty"`

	// raw is the option as the API sent it, so that --json output keeps
	// fields this struct does not model.
	raw json.RawMessage
}

// UnmarshalJSON decodes the modelled fields and remembers the original.
func (o *RentalOption) UnmarshalJSON(data []byte) error {
	type plain RentalOption // drops the methods, which would otherwise recurse
	if err := json.Unmarshal(data, (*plain)(o)); err != nil {
		return err
	}
	o.raw = slices.Clone(data)
	return nil
}

// MarshalJSON returns the option as the API sent it, when it came from the API.
func (o RentalOption) MarshalJSON() ([]byte, error) {
	if o.raw != nil {
		return o.raw, nil
	}
	type plain RentalOption
	return json.Marshal(plain(o))
}

// HasSpotCapacity reports whether there is spot capacity for one rental,
// whether or not this caller is allowed to rent it. A reported GPU count
// decides it; without one, the API saying the option supports spot is trusted.
func (o RentalOption) HasSpotCapacity() bool {
	if o.SpotAvailable != nil {
		return *o.SpotAvailable >= o.GPUCount
	}
	return o.SupportsSpot
}

// Key identifies the option across polls.
func (o RentalOption) Key() string {
	return strings.Join([]string{o.GPUType, strconv.Itoa(o.GPUCount), o.Region, o.MachineType, o.ConnectionType}, "|")
}

// RentalOptions lists what is available to rent.
func (c *Client) RentalOptions(ctx context.Context) ([]RentalOption, error) {
	var options []RentalOption
	err := c.get(ctx, "/v2/on-demand/rental-options", &options)

	var status *StatusError
	switch {
	case errors.As(err, &status) && status.Unauthorized() && c.APIKey != "":
		return nil, fmt.Errorf("%s rejected the API key (HTTP %d); run `hb key` to see which key is in use", status.Host, status.Code)
	case err != nil:
		return nil, fmt.Errorf("rental options: %w", err)
	}

	for _, option := range options {
		if option.GPUType == "" || option.GPUCount < 1 {
			return nil, fmt.Errorf("rental options: %s sent a response this CLI does not understand", c.BaseURL)
		}
	}
	return options, nil
}

// VerifyKey checks that the API accepts the client's key.
func (c *Client) VerifyKey(ctx context.Context) error {
	return c.get(ctx, "/v2/users/me", nil)
}

// get decodes the JSON response for path into out, or discards it when out is nil.
func (c *Client) get(ctx context.Context, path string, out any) error {
	if err := ValidateBaseURL(c.BaseURL); err != nil {
		return err
	}
	endpoint, err := url.JoinPath(c.BaseURL, path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	host := req.URL.Scheme + "://" + req.URL.Host
	resp, err := c.HTTP.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // drop the method and URL, which the host already names
		}
		return fmt.Errorf("could not reach %s: %w", host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return &StatusError{Host: host, Code: resp.StatusCode}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("%s sent a response this CLI does not understand: %w", host, err)
	}
	return nil
}

// Filter narrows a list of rental options. Zero fields match everything.
type Filter struct {
	GPU      string // case-insensitive substring of the GPU type
	Region   string // exact region, ignoring case
	MinCount int
	SpotOnly bool // only options the caller can rent on spot
}

// Apply returns the matching options, sorted by GPU type, GPU count and region.
func (f Filter) Apply(options []RentalOption) []RentalOption {
	gpu := strings.ToLower(f.GPU)
	matched := make([]RentalOption, 0, len(options))
	for _, o := range options {
		switch {
		case !strings.Contains(strings.ToLower(o.GPUType), gpu),
			f.Region != "" && !strings.EqualFold(o.Region, f.Region),
			o.GPUCount < f.MinCount,
			f.SpotOnly && !o.SupportsSpot:
			continue
		}
		matched = append(matched, o)
	}
	slices.SortStableFunc(matched, func(a, b RentalOption) int {
		return cmp.Or(
			cmp.Compare(a.GPUType, b.GPUType),
			cmp.Compare(a.GPUCount, b.GPUCount),
			cmp.Compare(a.Region, b.Region),
		)
	})
	return matched
}
