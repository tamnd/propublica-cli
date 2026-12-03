package propublica

import (
	"context"
	"strings"
	"unicode"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes propublica as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/propublica-cli/propublica"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host then
// dereferences propublica:// URIs by routing to the operations Register
// installs. The same Domain also builds the standalone propublica binary
// (see cli.NewApp), so the binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the propublica driver.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "propublica",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "propublica",
			Short:  "A command line for ProPublica Nonprofit Explorer.",
			Long: `A command line for ProPublica Nonprofit Explorer.

propublica reads US nonprofit financial data from IRS 990 forms via the
ProPublica Nonprofit Explorer API over plain HTTPS. No API key required.`,
			Site: "nonprofitexplorer.propublica.org",
			Repo: "https://github.com/tamnd/propublica-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// search: list nonprofits matching a name query
	kit.Handle(app, kit.OpMeta{
		Name:    "search",
		Group:   "read",
		List:    true,
		Summary: "Search nonprofits by name",
		URIType: "org",
		Args:    []kit.Arg{{Name: "query", Help: "name or keyword to search"}},
	}, searchOrgs)

	// org: get organization details + latest filing by EIN
	kit.Handle(app, kit.OpMeta{
		Name:     "org",
		Group:    "read",
		Single:   true,
		Summary:  "Get organization details and latest filing by EIN",
		URIType:  "org",
		Resolver: true,
		Args:     []kit.Arg{{Name: "ein", Help: "9-digit EIN (e.g. 530196605)"}},
	}, getOrg)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type searchInput struct {
	Query  string  `kit:"arg" help:"name or keyword to search"`
	Limit  int     `kit:"flag,inherit" help:"max results"`
	Client *Client `kit:"inject"`
}

type orgInput struct {
	EIN    string  `kit:"arg" help:"9-digit EIN"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func searchOrgs(ctx context.Context, in searchInput, emit func(*Organization) error) error {
	orgs, err := in.Client.Search(ctx, in.Query)
	if err != nil {
		return mapErr(err)
	}
	for i := range orgs {
		if in.Limit > 0 && i >= in.Limit {
			break
		}
		if err := emit(&orgs[i]); err != nil {
			return err
		}
	}
	return nil
}

func getOrg(ctx context.Context, in orgInput, emit func(*Organization) error) error {
	org, err := in.Client.GetOrg(ctx, in.EIN)
	if err != nil {
		return mapErr(err)
	}
	return emit(org)
}

// --- Resolver: URI driver string functions, pure and network-free ---

// Classify turns an EIN (all digits) or search query into a (type, id) pair.
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("propublica: empty input")
	}
	kind, val := classifyInput(input)
	return kind, val, nil
}

// classifyInput returns ("ein", digits) for all-digit inputs, else ("query", input).
func classifyInput(input string) (string, string) {
	s := strings.TrimSpace(input)
	allDigits := true
	for _, r := range s {
		if !unicode.IsDigit(r) {
			allDigits = false
			break
		}
	}
	if allDigits && len(s) > 0 {
		return "ein", s
	}
	return "query", s
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "ein", "org":
		return "https://nonprofits.propublica.org/organizations/" + id, nil
	case "query":
		return "https://nonprofits.propublica.org/search?q=" + id, nil
	default:
		return "", errs.Usage("propublica has no resource type %q", uriType)
	}
}

// mapErr converts a library error into the kit error kind that carries the
// right exit code.
func mapErr(err error) error {
	return err
}
