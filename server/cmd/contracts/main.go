// Command contracts writes the frozen client contract (openapi.yaml, sdui_schema.json) from the
// server's own source. Run it from server/:
//
//	go run ./cmd/contracts            # write ../contracts
//	go run ./cmd/contracts -check     # fail when ../contracts is out of date
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"hyperlocall/internal/contracts"
)

func main() {
	root := flag.String("root", ".", "the server directory (holding internal/)")
	out := flag.String("out", "../contracts", "where the contract files go")
	check := flag.Bool("check", false, "only compare; exit 1 when a file differs")
	verbose := flag.Bool("v", false, "print warnings")
	flag.Parse()

	files, warnings, err := contracts.Generate(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *verbose {
		for _, w := range warnings {
			fmt.Fprintln(os.Stderr, "warning:", w)
		}
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	stale := false
	for _, n := range names {
		path := filepath.Join(*out, n)
		have, _ := os.ReadFile(path)
		if bytes.Equal(have, files[n]) {
			fmt.Printf("%s: up to date\n", path)
			continue
		}
		if *check {
			fmt.Printf("%s: OUT OF DATE (run go run ./cmd/contracts)\n", path)
			stale = true
			continue
		}
		if err := os.MkdirAll(*out, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(path, files[n], 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s: written (%d bytes)\n", path, len(files[n]))
	}
	fmt.Printf("%d warnings\n", len(warnings))
	if stale {
		os.Exit(1)
	}
}
