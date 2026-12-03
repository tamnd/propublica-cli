package propublica_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/propublica-cli/propublica"
)

// --- helpers ---

func newTestClient(t *testing.T, srv *httptest.Server) *propublica.Client {
	t.Helper()
	c := propublica.NewClient()
	c.Rate = 0
	c.Retries = 0
	c.BaseURL = srv.URL
	return c
}

// --- Search ---

func TestSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/nonprofits/api/v2/search.json" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if q := r.URL.Query().Get("q"); q != "red cross" {
			t.Errorf("q = %q, want %q", q, "red cross")
		}
		resp := map[string]any{
			"organizations": []map[string]any{
				{"ein": 530196605, "name": "American National Red Cross", "city": "Washington", "state": "DC", "ntee_code": "P210"},
				{"ein": 204801016, "name": "881458 American Red Cross Club", "city": "APO", "state": "AE", "ntee_code": nil},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	orgs, err := c.Search(context.Background(), "red cross")
	if err != nil {
		t.Fatal(err)
	}
	if len(orgs) != 2 {
		t.Fatalf("got %d orgs, want 2", len(orgs))
	}
	if orgs[0].EIN != 530196605 {
		t.Errorf("EIN = %d, want 530196605", orgs[0].EIN)
	}
	if orgs[0].Name != "American National Red Cross" {
		t.Errorf("Name = %q", orgs[0].Name)
	}
	if orgs[0].State != "DC" {
		t.Errorf("State = %q, want DC", orgs[0].State)
	}
}

func TestSearchEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{"organizations": []any{}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	orgs, err := c.Search(context.Background(), "zzz-no-match")
	if err != nil {
		t.Fatal(err)
	}
	if len(orgs) != 0 {
		t.Errorf("got %d orgs, want 0", len(orgs))
	}
}

// --- GetOrg ---

func TestGetOrg_WithFilings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/nonprofits/api/v2/organizations/530196605.json" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		resp := map[string]any{
			"organization": map[string]any{
				"ein":      530196605,
				"name":     "American National Red Cross",
				"city":     "Washington",
				"state":    "DC",
				"ntee_code": "P210",
				"url":      "https://www.redcross.org",
			},
			"filings_with_data": []map[string]any{
				{"tax_prd_yr": 2023, "totrevenue": 3217077611, "totfuncexpns": 2971106889},
				{"tax_prd_yr": 2022, "totrevenue": 2980000000, "totfuncexpns": 2850000000},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	org, err := c.GetOrg(context.Background(), "530196605")
	if err != nil {
		t.Fatal(err)
	}
	if org.EIN != 530196605 {
		t.Errorf("EIN = %d, want 530196605", org.EIN)
	}
	if org.Name != "American National Red Cross" {
		t.Errorf("Name = %q", org.Name)
	}
	if org.URL != "https://www.redcross.org" {
		t.Errorf("URL = %q", org.URL)
	}
	if org.LatestYear != 2023 {
		t.Errorf("LatestYear = %d, want 2023", org.LatestYear)
	}
	if org.Revenue != 3217077611 {
		t.Errorf("Revenue = %d, want 3217077611", org.Revenue)
	}
	if org.Expenses != 2971106889 {
		t.Errorf("Expenses = %d, want 2971106889", org.Expenses)
	}
}

func TestGetOrg_NoFilings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"organization": map[string]any{
				"ein":  123456789,
				"name": "Small Nonprofit",
				"city": "Nowhere",
				"state": "TX",
			},
			"filings_with_data": []any{},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	org, err := c.GetOrg(context.Background(), "123456789")
	if err != nil {
		t.Fatal(err)
	}
	if org.LatestYear != 0 {
		t.Errorf("LatestYear = %d, want 0 (no filings)", org.LatestYear)
	}
	if org.Revenue != 0 {
		t.Errorf("Revenue = %d, want 0 (no filings)", org.Revenue)
	}
}

// --- HTTP error handling ---

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		resp := map[string]any{
			"organizations": []map[string]any{
				{"ein": 1, "name": "Test Org"},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := propublica.NewClient()
	c.Rate = 0
	c.Retries = 5
	c.BaseURL = srv.URL

	start := time.Now()
	orgs, err := c.Search(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(orgs) != 1 {
		t.Errorf("got %d orgs, want 1", len(orgs))
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestGet404NoRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.Retries = 3
	_, err := c.GetOrg(context.Background(), "000000000")
	if err == nil {
		t.Error("expected error on 404, got nil")
	}
}
