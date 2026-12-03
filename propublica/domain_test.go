package propublica

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string
// functions and the host wiring (mint, body, resolve), which need no network.
// The client's HTTP behaviour is covered in propublica_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "propublica" {
		t.Errorf("Scheme = %q, want propublica", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "propublica" {
		t.Errorf("Identity.Binary = %q, want propublica", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in      string
		wantTyp string
		wantID  string
	}{
		{"530196605", "ein", "530196605"},
		{"  123456789  ", "ein", "123456789"},
		{"red cross", "query", "red cross"},
		{"american cancer society", "query", "american cancer society"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil {
			t.Errorf("Classify(%q) error: %v", tc.in, err)
			continue
		}
		if typ != tc.wantTyp || id != tc.wantID {
			t.Errorf("Classify(%q) = (%q, %q), want (%q, %q)",
				tc.in, typ, id, tc.wantTyp, tc.wantID)
		}
	}
}

func TestClassifyEmpty(t *testing.T) {
	_, _, err := Domain{}.Classify("")
	if err == nil {
		t.Error("expected error for empty input, got nil")
	}
}

func TestLocate(t *testing.T) {
	cases := []struct {
		typ  string
		id   string
		want string
	}{
		{"ein", "530196605", "https://nonprofits.propublica.org/organizations/530196605"},
		{"org", "530196605", "https://nonprofits.propublica.org/organizations/530196605"},
		{"query", "red+cross", "https://nonprofits.propublica.org/search?q=red+cross"},
	}
	for _, tc := range cases {
		got, err := Domain{}.Locate(tc.typ, tc.id)
		if err != nil {
			t.Errorf("Locate(%q, %q) error: %v", tc.typ, tc.id, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Locate(%q, %q) = %q, want %q", tc.typ, tc.id, got, tc.want)
		}
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "foo")
	if err == nil {
		t.Error("expected error for unknown type, got nil")
	}
}

func TestClassifyInputHelper(t *testing.T) {
	cases := []struct {
		input   string
		wantTyp string
		wantVal string
	}{
		{"530196605", "ein", "530196605"},
		{"red cross", "query", "red cross"},
		{"123", "ein", "123"},
		{"abc123", "query", "abc123"},
	}
	for _, tc := range cases {
		typ, val := classifyInput(tc.input)
		if typ != tc.wantTyp || val != tc.wantVal {
			t.Errorf("classifyInput(%q) = (%q, %q), want (%q, %q)",
				tc.input, typ, val, tc.wantTyp, tc.wantVal)
		}
	}
}

// TestHostWiring mounts the driver in a kit Host and checks the round trip:
// a record mints to its URI and a bare id resolves back to the same scheme.
func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	org := &Organization{
		EIN:   530196605,
		Name:  "American National Red Cross",
		City:  "Washington",
		State: "DC",
	}
	u, err := h.Mint(org)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if want := "propublica://org/530196605"; u.String() != want {
		t.Errorf("Mint = %q, want %q", u.String(), want)
	}

	got, err := h.ResolveOn("propublica", "530196605")
	if err != nil || got.String() != "propublica://ein/530196605" {
		t.Errorf("ResolveOn = (%q, %v), want propublica://ein/530196605", got.String(), err)
	}
}
