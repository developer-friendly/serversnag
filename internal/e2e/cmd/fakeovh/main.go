// Command fakeovh serves recorded OVHcloud responses for local end-to-end
// runs: go run ./internal/e2e/cmd/fakeovh -addr 127.0.0.1:8091
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/developer-friendly/serversnag/internal/e2e/fakeovh"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8091", "listen address")
	catalog := flag.String("catalog", "internal/provider/ovh/testdata/catalog.json", "recorded /order/catalog/public/eco response")
	avail := flag.String("availability", "internal/provider/ovh/testdata/availabilities.json", "recorded /dedicated/server/datacenter/availabilities response")
	flag.Parse()
	cat, err := os.ReadFile(*catalog)
	if err != nil {
		log.Fatal(err)
	}
	av, err := os.ReadFile(*avail)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: *addr, Handler: fakeovh.New(cat, av), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("fake ovhcloud on http://%s (POST /restock?plan=24sk102&storage=softraid-2x2000sa&dc=lon)", *addr)
	log.Fatal(srv.ListenAndServe())
}
