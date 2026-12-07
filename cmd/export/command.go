// Package export is `serversnag export-server-types`: the server type list the
// site pre-renders one page per type from (shared/server-types.json).
package export

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"time"

	"github.com/goccy/go-json"
	"github.com/urfave/cli/v3"

	"github.com/developer-friendly/serversnag/internal/api"
	"github.com/developer-friendly/serversnag/internal/hcloud"
	"github.com/developer-friendly/serversnag/internal/provider/hetzner"
)

// Entry is one server type as the site needs it.
type Entry struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Cores        int      `json:"cores"`
	MemoryGB     float64  `json:"memory_gb"`
	DiskGB       int      `json:"disk_gb"`
	Architecture string   `json:"architecture"`
	CPUType      string   `json:"cpu_type"`
	Category     string   `json:"category"`
	Locations    []string `json:"locations"`
}

type serverTypesFile struct {
	ServerTypes []hcloud.ServerType `json:"server_types"`
}

// Command reads from the production API (--from-api), a recorded Hetzner
// response (--from-file), or Hetzner itself with --hcloud-token (HCLOUD_TOKEN).
func Command() *cli.Command {
	var fromAPI, fromFile, hcloudToken string
	return &cli.Command{
		Name:  "export-server-types",
		Usage: "Print the server type list for the site (shared/server-types.json)",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "from-api", Usage: "ServerSnag API base, e.g. https://api.serversnag.com", Destination: &fromAPI},
			&cli.StringFlag{Name: "from-file", Usage: "recorded Hetzner /server_types response", Destination: &fromFile},
			&cli.StringFlag{Name: "hcloud-token", Usage: "Hetzner Cloud API token", Sources: cli.EnvVars("HCLOUD_TOKEN"), Destination: &hcloudToken},
		},
		Action: func(ctx context.Context, _ *cli.Command) error {
			entries, err := load(ctx, fromAPI, fromFile, hcloudToken)
			if err != nil {
				return err
			}
			out, err := render(entries)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(out)
			return err
		},
	}
}

func load(ctx context.Context, fromAPI, filePath, token string) ([]Entry, error) {
	switch {
	case filePath != "":
		raw, err := os.ReadFile(filePath) // #nosec G304 -- operator-supplied path
		if err != nil {
			return nil, err
		}
		return fromFile(raw)
	case fromAPI != "":
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fromAPI+"/api/v1/availability", nil)
		if err != nil {
			return nil, err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() {
			if cerr := resp.Body.Close(); cerr != nil {
				fmt.Fprintln(os.Stderr, "close:", cerr)
			}
		}()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("availability: status %d", resp.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return nil, err
		}
		return fromAvailability(raw)
	default:
		if token == "" {
			return nil, errors.New("set --from-api, --from-file or --hcloud-token (HCLOUD_TOKEN)")
		}
		types, _, err := hcloud.New(token).ServerTypes(ctx)
		if err != nil {
			return nil, err
		}
		return fromTypes(types), nil
	}
}

func fromFile(raw []byte) ([]Entry, error) {
	var f serverTypesFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("decode server types: %w", err)
	}
	return fromTypes(f.ServerTypes), nil
}

// fromTypes lists what Hetzner sells and where, as the adapter reads it: a
// type or location being withdrawn is left out.
func fromTypes(types []hcloud.ServerType) []Entry {
	obs := hetzner.FromWire(types, nil)
	locs := map[string][]string{}
	for _, o := range obs.Offers {
		locs[o.Product] = append(locs[o.Product], o.Location)
	}
	var out []Entry
	for _, p := range obs.Products {
		if len(locs[p.Name]) > 0 {
			out = append(out, Entry{Name: p.Name, Description: p.Description, Cores: p.Cores, MemoryGB: p.MemoryGB, DiskGB: p.DiskGB,
				Architecture: p.Architecture, CPUType: p.CPUType, Category: p.Category, Locations: locs[p.Name]})
		}
	}
	return sorted(out)
}

func fromAvailability(raw []byte) ([]Entry, error) {
	var a api.AvailabilityResponse
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, fmt.Errorf("decode availability: %w", err)
	}
	locs := map[string][]string{}
	for _, c := range a.Cells {
		locs[c.ServerType] = append(locs[c.ServerType], c.Location)
	}
	var out []Entry
	for _, t := range a.ServerTypes {
		out = append(out, Entry{Name: t.Name, Description: t.Description, Cores: t.Cores, MemoryGB: t.MemoryGB, DiskGB: t.DiskGB,
			Architecture: t.Architecture, CPUType: t.CPUType, Category: t.Category, Locations: locs[t.Name]})
	}
	return sorted(out), nil
}

// locationOrder is Hetzner's location ID order (fsn1, nbg1, hel1, ash, hil, sin).
var locationOrder = map[string]int{"fsn1": 1, "nbg1": 2, "hel1": 3, "ash": 4, "hil": 5, "sin": 6}

func sorted(es []Entry) []Entry {
	sort.Slice(es, func(i, j int) bool { return es[i].Name < es[j].Name })
	for _, e := range es {
		sort.Slice(e.Locations, func(i, j int) bool { return rank(e.Locations[i]) < rank(e.Locations[j]) })
	}
	return es
}

func rank(loc string) int {
	if r, ok := locationOrder[loc]; ok {
		return r
	}
	return 100
}

func render(es []Entry) ([]byte, error) {
	if len(es) == 0 {
		return nil, errors.New("no server types: refusing to write an empty list")
	}
	b, err := json.MarshalIndent(es, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
