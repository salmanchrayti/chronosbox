// Command chronos exposes the currently implemented filesystem staging primitive.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "snapshot" {
		fmt.Fprintln(os.Stderr, "usage: chronos snapshot --source DIR --dest DIR")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	source := fs.String("source", ".", "source directory")
	dest := fs.String("dest", "", "new destination directory (must not exist)")
	if err := fs.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}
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
