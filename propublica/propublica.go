// Package propublica is the library behind the propublica command line:
// the HTTP client, request shaping, and the typed data models for the
// ProPublica Nonprofit Explorer API.
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public site throws under load.
package propublica

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultUserAgent identifies the client to ProPublica.
const DefaultUserAgent = "propublica-cli/dev (+https://github.com/tamnd/propublica-cli)"

// Host is the site this client talks to.
const Host = "projects.propublica.org"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// Organization is a US nonprofit from IRS 990 filings. The LatestYear,
// Revenue, and Expenses fields are populated from the most recent filing
// when the data is available (org command); they are zero for search results.
type Organization struct {
	EIN        int    `json:"ein"        kit:"id"`
	Name       string `json:"name"`
	City       string `json:"city"`
	State      string `json:"state"`
	NTEECode   string `json:"ntee_code"`
	URL        string `json:"url"`
	LatestYear int    `json:"latest_year,omitempty"`
	Revenue    int64  `json:"revenue,omitempty"`
	Expenses   int64  `json:"expenses,omitempty"`
}

// --- wire types ---

type wireSearchResponse struct {
	Organizations []wireOrg `json:"organizations"`
}

type wireOrg struct {
	EIN      int    `json:"ein"`
	Name     string `json:"name"`
	City     string `json:"city"`
	State    string `json:"state"`
	NTEECode string `json:"ntee_code"`
}

type wireOrgResponse struct {
	Organization    wireOrgDetail `json:"organization"`
	FilingsWithData []wireFiling  `json:"filings_with_data"`
}

type wireOrgDetail struct {
	EIN      int    `json:"ein"`
	Name     string `json:"name"`
	City     string `json:"city"`
	State    string `json:"state"`
	NTEECode string `json:"ntee_code"`
	URL      string `json:"url"`
}

type wireFiling struct {
	TaxYear      int   `json:"tax_prd_yr"`
	TotRevenue   int64 `json:"totrevenue"`
	TotFuncExpns int64 `json:"totfuncexpns"`
}

// Config holds the client settings.
type Config struct {
	BaseURL string
	Rate    time.Duration
	Retries int
	Timeout time.Duration
}

// DefaultConfig returns sensible defaults for the ProPublica API.
func DefaultConfig() Config {
	return Config{
		BaseURL: BaseURL,
		Rate:    0,
		Retries: 3,
		Timeout: 15 * time.Second,
	}
}

// Client talks to ProPublica Nonprofit Explorer over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	BaseURL   string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with the default config applied.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		HTTP:      &http.Client{Timeout: cfg.Timeout},
		UserAgent: DefaultUserAgent,
		BaseURL:   cfg.BaseURL,
		Rate:      cfg.Rate,
		Retries:   cfg.Retries,
	}
}

// Search finds nonprofits matching the given query string.
func (c *Client) Search(ctx context.Context, query string) ([]Organization, error) {
	u := c.BaseURL + "/nonprofits/api/v2/search.json?q=" + url.QueryEscape(query)
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp wireSearchResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode search response: %w", err)
	}
	out := make([]Organization, 0, len(resp.Organizations))
	for _, w := range resp.Organizations {
		out = append(out, Organization{
			EIN:      w.EIN,
			Name:     w.Name,
			City:     w.City,
			State:    w.State,
			NTEECode: w.NTEECode,
		})
	}
	return out, nil
}

// GetOrg fetches an organization by EIN and embeds the latest filing data.
func (c *Client) GetOrg(ctx context.Context, ein string) (*Organization, error) {
	ein = strings.TrimSpace(ein)
	u := c.BaseURL + "/nonprofits/api/v2/organizations/" + ein + ".json"
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp wireOrgResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode org response: %w", err)
	}
	d := resp.Organization
	org := &Organization{
		EIN:      d.EIN,
		Name:     d.Name,
		City:     d.City,
		State:    d.State,
		NTEECode: d.NTEECode,
		URL:      d.URL,
	}
	if len(resp.FilingsWithData) > 0 {
		f := resp.FilingsWithData[0]
		org.LatestYear = f.TaxYear
		org.Revenue = f.TotRevenue
		org.Expenses = f.TotFuncExpns
	}
	return org, nil
}

// Get fetches url and returns the response body. It paces and retries
// according to the client's settings.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
