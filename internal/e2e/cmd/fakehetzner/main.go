// Command fakehetzner serves recorded Hetzner responses for local end-to-end
// runs: go run ./internal/e2e/cmd/fakehetzner -addr 127.0.0.1:8090
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/developer-friendly/serversnag/internal/e2e/fakehetzner"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	types := flag.String("server-types", "internal/hcloud/testdata/server_types.json", "recorded /server_types response")
	locs := flag.String("locations", "internal/hcloud/testdata/locations.json", "recorded /locations response")
	flag.Parse()
	st, err := os.ReadFile(*types)
	if err != nil {
		log.Fatal(err)
	}
	lc, err := os.ReadFile(*locs)
	if err != nil {
		log.Fatal(err)
	}
	f, err := fakehetzner.New(st, lc)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: *addr, Handler: f, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("fake hetzner on http://%s (POST /flip?pair=cax21@fsn1)", *addr)
	log.Fatal(srv.ListenAndServe())
}
