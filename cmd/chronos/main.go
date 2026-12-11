// Command chronos exposes filesystem staging and comparison primitives.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
	"github.com/salmanchrayti/chronosbox/internal/transaction"
)

func main() {
	if len(os.Args) < 2 { usage(); os.Exit(2) }
	switch os.Args[1] {
	case "snapshot": runSnapshot(os.Args[2:])
	case "diff": runDiff(os.Args[2:])
	case "begin": runBegin(os.Args[2:])
	case "tx-diff": runTransactionDiff(os.Args[2:])
	case "commit": runCommit(os.Args[2:])
	case "rollback": runRollback(os.Args[2:])
	default: usage(); os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  chronos snapshot --source DIR --dest NEW_DIR")
	fmt.Fprintln(os.Stderr, "  chronos diff --before DIR --after DIR [--json]")
	fmt.Fprintln(os.Stderr, "  chronos begin --source DIR --workspace NEW_DIR")
	fmt.Fprintln(os.Stderr, "  chronos tx-diff --workspace DIR [--json]")
	fmt.Fprintln(os.Stderr, "  chronos commit --workspace DIR")
	fmt.Fprintln(os.Stderr, "  chronos rollback --workspace DIR")
}

func runSnapshot(args []string) {
	fs := flag.NewFlagSet("snapshot", flag.ExitOnError)
	source := fs.String("source", ".", "source directory")
	dest := fs.String("dest", "", "new destination directory (must not exist)")
	_ = fs.Parse(args)
	if *dest == "" { fatal(2, "snapshot", fmt.Errorf("--dest is required")) }
	if err := snapshot.CopyTree(*source, *dest); err != nil { fatal(1, "snapshot", err) }
	fmt.Printf("staged %s -> %s\n", *source, *dest)
	fmt.Fprintln(os.Stderr, "warning: this is a filesystem copy, not an OS security sandbox")
}

func runDiff(args []string) {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	before := fs.String("before", "", "original directory")
	after := fs.String("after", "", "staged directory")
	asJSON := fs.Bool("json", false, "write machine-readable JSON")
	_ = fs.Parse(args)
	if *before == "" || *after == "" { fatal(2, "diff", fmt.Errorf("--before and --after are required")) }
	changes, err := snapshot.Diff(*before, *after)
	if err != nil { fatal(1, "diff", err) }
	printChanges(changes, *asJSON)
}

func runBegin(args []string) {
	fs := flag.NewFlagSet("begin", flag.ExitOnError)
	source := fs.String("source", ".", "source project directory")
	workspace := fs.String("workspace", "", "new transaction workspace outside the source tree")
	_ = fs.Parse(args)
	if *workspace == "" { fatal(2, "begin", fmt.Errorf("--workspace is required")) }
	tx, err := transaction.Begin(*source, *workspace)
	if err != nil { fatal(1, "begin", err) }
	fmt.Printf("transaction started\nsource: %s\nworkspace: %s\nworktree: %s\n", tx.Metadata.Source, tx.Root, tx.Worktree)
	fmt.Fprintln(os.Stderr, "warning: transaction staging is not an OS security sandbox")
}

func runTransactionDiff(args []string) {
	fs := flag.NewFlagSet("tx-diff", flag.ExitOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	asJSON := fs.Bool("json", false, "write machine-readable JSON")
	_ = fs.Parse(args)
	if *workspace == "" { fatal(2, "tx-diff", fmt.Errorf("--workspace is required")) }
	tx, err := transaction.Open(*workspace); if err != nil { fatal(1, "tx-diff", err) }
	changes, err := tx.Diff(); if err != nil { fatal(1, "tx-diff", err) }
	printChanges(changes, *asJSON)
}

func runCommit(args []string) {
	fs := flag.NewFlagSet("commit", flag.ExitOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	_ = fs.Parse(args)
	if *workspace == "" { fatal(2, "commit", fmt.Errorf("--workspace is required")) }
	tx, err := transaction.Open(*workspace); if err != nil { fatal(1, "commit", err) }
	if err := tx.Commit(); err != nil { fatal(1, "commit", err) }
	fmt.Println("transaction committed")
	fmt.Fprintln(os.Stderr, "warning: commit is recoverable for ordinary returned errors, but is not crash-atomic")
}

func runRollback(args []string) {
	fs := flag.NewFlagSet("rollback", flag.ExitOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	_ = fs.Parse(args)
	if *workspace == "" { fatal(2, "rollback", fmt.Errorf("--workspace is required")) }
	tx, err := transaction.Open(*workspace); if err != nil { fatal(1, "rollback", err) }
	if err := tx.Rollback(); err != nil { fatal(1, "rollback", err) }
	fmt.Println("transaction workspace discarded; source was not modified")
}

func printChanges(changes []snapshot.Change, asJSON bool) {
	if asJSON {
		enc := json.NewEncoder(os.Stdout); enc.SetIndent("", "  ")
		if err := enc.Encode(changes); err != nil { fatal(1, "encode diff", err) }
		return
	}
	if len(changes) == 0 { fmt.Println("no filesystem changes"); return }
	for _, change := range changes {
		fmt.Printf("%-8s %s", change.Status, change.Path)
		if change.Before != nil && change.Before.SHA256 != "" { fmt.Printf("  %s", change.Before.SHA256) }
		if change.After != nil && change.After.SHA256 != "" { fmt.Printf(" -> %s", change.After.SHA256) }
		fmt.Println()
	}
}

func fatal(code int, operation string, err error) {
	fmt.Fprintf(os.Stderr, "chronos: %s failed: %v\n", operation, err)
	os.Exit(code)
}
