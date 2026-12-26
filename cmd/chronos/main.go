// Command chronos exposes filesystem staging and comparison primitives.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
	"github.com/salmanchrayti/chronosbox/internal/transaction"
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
	case "begin":
		runBegin(os.Args[2:])
	case "tx-diff":
		runTransactionDiff(os.Args[2:])
	case "commit":
		runCommit(os.Args[2:])
	case "rollback":
		runRollback(os.Args[2:])
	case "recover":
		runRecover(os.Args[2:])
	case "run":
		runCommand(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage:")
	fmt.Fprintln(os.Stderr, "  chronos snapshot --source DIR --dest NEW_DIR")
	fmt.Fprintln(os.Stderr, "  chronos diff --before DIR --after DIR [--json] [--unified]")
	fmt.Fprintln(os.Stderr, "  chronos begin --source DIR --workspace NEW_DIR")
	fmt.Fprintln(os.Stderr, "  chronos tx-diff --workspace DIR [--json] [--unified]")
	fmt.Fprintln(os.Stderr, "  chronos commit --workspace DIR")
	fmt.Fprintln(os.Stderr, "  chronos rollback --workspace DIR")
	fmt.Fprintln(os.Stderr, "  chronos recover --workspace DIR")
	fmt.Fprintln(os.Stderr, "  chronos run --workspace DIR [--clean-env] -- COMMAND [ARG...]")
}

func runSnapshot(args []string) {
	fs := flag.NewFlagSet("snapshot", flag.ExitOnError)
	source := fs.String("source", ".", "source directory")
	dest := fs.String("dest", "", "new destination directory (must not exist)")
	_ = fs.Parse(args)
	if *dest == "" {
		fatal(2, "snapshot", fmt.Errorf("--dest is required"))
	}
	if err := snapshot.CopyTree(*source, *dest); err != nil {
		fatal(1, "snapshot", err)
	}
	fmt.Printf("staged %s -> %s\n", *source, *dest)
	fmt.Fprintln(os.Stderr, "warning: this is a filesystem copy, not an OS security sandbox")
}

func runDiff(args []string) {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	before := fs.String("before", "", "original directory")
	after := fs.String("after", "", "staged directory")
	asJSON := fs.Bool("json", false, "write machine-readable JSON")
	unified := fs.Bool("unified", false, "show unified text patches for supported files")
	_ = fs.Parse(args)
	if *before == "" || *after == "" {
		fatal(2, "diff", fmt.Errorf("--before and --after are required"))
	}
	changes, err := snapshot.Diff(*before, *after)
	if err != nil {
		fatal(1, "diff", err)
	}
	printChanges(changes, *asJSON, *unified, *before, *after)
}

func runBegin(args []string) {
	fs := flag.NewFlagSet("begin", flag.ExitOnError)
	source := fs.String("source", ".", "source project directory")
	workspace := fs.String("workspace", "", "new transaction workspace outside the source tree")
	_ = fs.Parse(args)
	if *workspace == "" {
		fatal(2, "begin", fmt.Errorf("--workspace is required"))
	}
	tx, err := transaction.Begin(*source, *workspace)
	if err != nil {
		fatal(1, "begin", err)
	}
	fmt.Printf("transaction started\nsource: %s\nworkspace: %s\nworktree: %s\n", tx.Metadata.Source, tx.Root, tx.Worktree)
	fmt.Fprintln(os.Stderr, "warning: transaction staging is not an OS security sandbox")
}

func runTransactionDiff(args []string) {
	fs := flag.NewFlagSet("tx-diff", flag.ExitOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	asJSON := fs.Bool("json", false, "write machine-readable JSON")
	unified := fs.Bool("unified", false, "show unified text patches for supported files")
	_ = fs.Parse(args)
	if *workspace == "" {
		fatal(2, "tx-diff", fmt.Errorf("--workspace is required"))
	}
	tx, err := transaction.Open(*workspace)
	if err != nil {
		fatal(1, "tx-diff", err)
	}
	changes, err := tx.Diff()
	if err != nil {
		fatal(1, "tx-diff", err)
	}
	printChanges(changes, *asJSON, *unified, tx.Baseline, tx.Worktree)
}

func runCommit(args []string) {
	fs := flag.NewFlagSet("commit", flag.ExitOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	_ = fs.Parse(args)
	if *workspace == "" {
		fatal(2, "commit", fmt.Errorf("--workspace is required"))
	}
	tx, err := transaction.Open(*workspace)
	if err != nil {
		fatal(1, "commit", err)
	}
	if err := tx.Commit(); err != nil {
		fatal(1, "commit", err)
	}
	fmt.Println("transaction committed")
	fmt.Fprintln(os.Stderr, "warning: interrupted commits require chronos recover; commit is not crash-atomic")
}

func runRollback(args []string) {
	fs := flag.NewFlagSet("rollback", flag.ExitOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	_ = fs.Parse(args)
	if *workspace == "" {
		fatal(2, "rollback", fmt.Errorf("--workspace is required"))
	}
	tx, err := transaction.Open(*workspace)
	if err != nil {
		fatal(1, "rollback", err)
	}
	if err := tx.Rollback(); err != nil {
		fatal(1, "rollback", err)
	}
	fmt.Println("transaction workspace discarded; source was not modified")
}

func runRecover(args []string) {
	fs := flag.NewFlagSet("recover", flag.ExitOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	_ = fs.Parse(args)
	if *workspace == "" {
		fatal(2, "recover", fmt.Errorf("--workspace is required"))
	}
	if err := transaction.Recover(*workspace); err != nil {
		fatal(1, "recover", err)
	}
	fmt.Println("transaction recovery completed; inspect the source tree before continuing")
}

func printChanges(changes []snapshot.Change, asJSON, unified bool, beforeRoot, afterRoot string) {
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(changes); err != nil {
			fatal(1, "encode diff", err)
		}
		return
	}
	if len(changes) == 0 {
		fmt.Println("no filesystem changes")
		return
	}
	for _, change := range changes {
		if unified && printUnifiedChange(change, beforeRoot, afterRoot) {
			continue
		}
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

func printUnifiedChange(change snapshot.Change, beforeRoot, afterRoot string) bool {
	if (change.Before != nil && change.Before.Kind != snapshot.RegularFile) ||
		(change.After != nil && change.After.Kind != snapshot.RegularFile) {
		return false
	}
	var before, after []byte
	var err error
	if change.Before != nil {
		before, err = os.ReadFile(filepath.Join(beforeRoot, filepath.FromSlash(change.Path)))
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: cannot read %s for text diff: %v\\n", change.Path, err)
			return false
		}
	}
	if change.After != nil {
		after, err = os.ReadFile(filepath.Join(afterRoot, filepath.FromSlash(change.Path)))
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: cannot read %s for text diff: %v\\n", change.Path, err)
			return false
		}
	}
	patch, ok, err := snapshot.UnifiedTextDiff(before, after, change.Path)
	if err != nil || !ok || patch == "" {
		return false
	}
	fmt.Print(patch)
	return true
}

func fatal(code int, operation string, err error) {
	fmt.Fprintf(os.Stderr, "chronos: %s failed: %v\n", operation, err)
	os.Exit(code)
}

func runCommand(args []string) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	workspace := fs.String("workspace", "", "transaction workspace")
	cleanEnv := fs.Bool("clean-env", false, "inherit only PATH, home, temp, and essential Windows variables")
	if err := fs.Parse(args); err != nil {
		fatal(2, "run", err)
	}
	if *workspace == "" {
		fatal(2, "run", fmt.Errorf("--workspace is required"))
	}
	command := fs.Args()
	if len(command) == 0 {
		fatal(2, "run", fmt.Errorf("command is required after --"))
	}
	tx, err := transaction.Open(*workspace)
	if err != nil {
		fatal(1, "run", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := tx.Run(ctx, command, *cleanEnv); err != nil {
		fatal(1, "run", err)
	}
}
