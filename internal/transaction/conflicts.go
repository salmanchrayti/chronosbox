package transaction

import (
	"fmt"
	"sort"
	"strings"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

// ConflictStatus describes how a path differs across the baseline, worktree,
// and current source. Preview never changes any of these trees.
type ConflictStatus string

const (
	ConflictOursOnly     ConflictStatus = "ours_only"
	ConflictTheirsOnly   ConflictStatus = "theirs_only"
	ConflictIdentical    ConflictStatus = "identical"
	ConflictConcurrent   ConflictStatus = "conflict"
	ConflictStructural   ConflictStatus = "structural_conflict"
)

// Conflict is one deterministic path-level preview result. RelatedPath is
// populated for an ancestor/descendant structural conflict.
type Conflict struct {
	Path        string         `json:"path"`
	Status      ConflictStatus `json:"status"`
	RelatedPath string         `json:"related_path,omitempty"`
}

type pathChange struct {
	before *snapshot.Entry
	after  *snapshot.Entry
}

func indexChanges(changes []snapshot.Change) map[string]pathChange {
	index := make(map[string]pathChange, len(changes))
	for _, change := range changes {
		index[change.Path] = pathChange{before: change.Before, after: change.After}
	}
	return index
}

func sameEntry(a, b *snapshot.Entry) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func entryAfter(change pathChange, changed bool, baseline *snapshot.Entry) *snapshot.Entry {
	if changed {
		return change.after
	}
	return baseline
}

func replacesDirectory(change pathChange, changed bool) bool {
	return changed && change.before != nil &&
		change.before.Kind == snapshot.Directory &&
		(change.after == nil || change.after.Kind != snapshot.Directory)
}

// PreviewConflicts classifies staged and external changes against the
// immutable transaction baseline. It is read-only and acquires the same
// source/workspace locks as Commit so cooperating writers cannot change either
// tree while the preview is being built.
func (tx *Transaction) PreviewConflicts() ([]Conflict, error) {
	if tx.Metadata.State != active {
		return nil, fmt.Errorf("transaction is %s", tx.Metadata.State)
	}
	locks, err := acquireTransactionLocks(tx.Metadata.Source, tx.Root)
	if err != nil {
		return nil, fmt.Errorf("acquire transaction locks: %w", err)
	}
	defer locks.Close()
	if err := tx.refreshLocked(); err != nil {
		return nil, fmt.Errorf("refresh transaction after locking: %w", err)
	}
	if tx.Metadata.State != active {
		return nil, fmt.Errorf("transaction is %s", tx.Metadata.State)
	}

	oursChanges, err := snapshot.Diff(tx.Baseline, tx.Worktree)
	if err != nil {
		return nil, fmt.Errorf("inspect staged changes: %w", err)
	}
	theirsChanges, err := snapshot.Diff(tx.Baseline, tx.Metadata.Source)
	if err != nil {
		return nil, fmt.Errorf("inspect source changes: %w", err)
	}
	ours, theirs := indexChanges(oursChanges), indexChanges(theirsChanges)
	paths := make(map[string]struct{}, len(ours)+len(theirs))
	for path := range ours {
		paths[path] = struct{}{}
	}
	for path := range theirs {
		paths[path] = struct{}{}
	}
	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)

	results := make([]Conflict, 0, len(ordered))
	for _, path := range ordered {
		ourChange, ourChanged := ours[path]
		theirChange, theirChanged := theirs[path]
		var base *snapshot.Entry
		if ourChanged {
			base = ourChange.before
		} else {
			base = theirChange.before
		}
		ourAfter := entryAfter(ourChange, ourChanged, base)
		theirAfter := entryAfter(theirChange, theirChanged, base)

		switch {
		case sameEntry(ourAfter, base):
			results = append(results, Conflict{Path: path, Status: ConflictTheirsOnly})
		case sameEntry(theirAfter, base):
			results = append(results, Conflict{Path: path, Status: ConflictOursOnly})
		case sameEntry(ourAfter, theirAfter):
			results = append(results, Conflict{Path: path, Status: ConflictIdentical})
		default:
			results = append(results, Conflict{Path: path, Status: ConflictConcurrent})
		}
	}

	// A parent replacement/deletion on one side overlaps a descendant edit
	// on the other. A path-by-path comparison alone would mislabel these as
	// independent changes, so replace those results with explicit conflicts.
	structural := make(map[string]struct{})
	var structuralResults []Conflict
	for ancestor := range paths {
		for descendant := range paths {
			if !strings.HasPrefix(descendant, ancestor+"/") {
				continue
			}
			ourParent, ourParentChanged := ours[ancestor]
			theirParent, theirParentChanged := theirs[ancestor]
			_, ourChildChanged := ours[descendant]
			_, theirChildChanged := theirs[descendant]
			if (replacesDirectory(ourParent, ourParentChanged) && theirChildChanged) ||
				(replacesDirectory(theirParent, theirParentChanged) && ourChildChanged) {
				structural[ancestor] = struct{}{}
				structural[descendant] = struct{}{}
				structuralResults = append(structuralResults, Conflict{
					Path: ancestor, Status: ConflictStructural, RelatedPath: descendant,
				})
			}
		}
	}
	if len(structural) != 0 {
		filtered := results[:0]
		for _, result := range results {
			if _, overlaps := structural[result.Path]; !overlaps {
				filtered = append(filtered, result)
			}
		}
		results = append(filtered, structuralResults...)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Path != results[j].Path {
			return results[i].Path < results[j].Path
		}
		return results[i].RelatedPath < results[j].RelatedPath
	})
	return results, nil
}
