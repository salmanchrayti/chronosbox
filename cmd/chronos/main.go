// Command chronos exposes filesystem staging and comparison primitives.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "snapshot":
		runSnapshot(os.Args[2:])
	case "diff":
		runDiff(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  chronos snapshot --source DIR --dest NEW_DIR")
	fmt.Fprintln(os.Stderr, "  chronos diff --before DIR --after DIR [--json]")
}

func runSnapshot(args []string) {
	fs := flag.NewFlagSet("snapshot", flag.ExitOnError)
	source := fs.String("source", ".", "source directory")
	dest := fs.String("dest", "", "new destination directory (must not exist)")
	_ = fs.Parse(args)
	if *dest == "" {
		fmt.Fprintln(os.Stderr, "chronos: --dest is required")
		os.Exit(2)
	}
	if err := snapshot.CopyTree(*source, *dest); err != nil {
		fmt.Fprintf(os.Stderr, "chronos: snapshot failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("staged %s -> %s\n", *source, *dest)
	fmt.Fprintln(os.Stderr, "warning: this is a filesystem copy, not an OS security sandbox")
}

func runDiff(args []string) {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	before := fs.String("before", "", "original directory")
	after := fs.String("after", "", "staged directory")
	asJSON := fs.Bool("json", false, "write machine-readable JSON")
	_ = fs.Parse(args)
	if *before == "" || *after == "" {
		fmt.Fprintln(os.Stderr, "chronos: --before and --after are required")
		os.Exit(2)
	}
	changes, err := snapshot.Diff(*before, *after)
	if err != nil {
		fmt.Fprintf(os.Stderr, "chronos: diff failed: %v\n", err)
		os.Exit(1)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(changes); err != nil {
			fmt.Fprintf(os.Stderr, "chronos: encode diff: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if len(changes) == 0 {
		fmt.Println("no filesystem changes")
		return
	}
	for _, change := range changes {
		fmt.Printf("%-8s %s", change.Status, change.Path)
		if change.Before != nil && change.Before.SHA256 != "" {
			fmt.Printf("  %s", change.Before.SHA256)
		}
		if change.After != nil && change.After.SHA256 != "" {
			fmt.Printf(" -> %s", change.After.SHA256)
		}
		fmt.Println()
	}
}
