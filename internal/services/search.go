package services

import (
	"context"
	"sort"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/rules"
)

// SearchEmails searches messages by rule, mirroring search.py's
// search_emails. rule.Folder may be a well-known name, a folder ID, or a
// nested path (resolved via ResolveFolder first). When recursive is true
// and a folder is set, results are merged across the folder's full
// subtree.
//
// NOTE on recursive + MaxResults: mirrors search.py's _search_recursive
// exactly, including a subtlety that looks like a bug but is deliberately
// preserved (see CLAUDE.md / plan query item #10): each per-folder
// sub-search is independently capped at rule.MaxResults (via
// rules.Compile keeping the same value), and then the merged, re-sorted
// result is capped at MaxResults *again* — so a recursive search across
// N folders can still only return MaxResults total, but the "top N"
// candidates considered per folder before the final cut are also each
// capped at MaxResults. Python does this; Go must too, for parity.
func SearchEmails(ctx context.Context, rule models.SearchRule, client *graphx.Client, strictFolder, recursive bool) ([]models.EmailSummary, error) {
	folder := ""
	if rule.Folder != nil {
		folder = *rule.Folder
	}

	if recursive && folder != "" {
		return searchRecursive(ctx, rule, client, strictFolder)
	}

	if folder != "" {
		resolved, err := ResolveFolder(ctx, client, folder, strictFolder)
		if err != nil {
			return nil, err
		}
		rule.Folder = &resolved
	}
	return searchOne(ctx, rule, client)
}

func searchOne(ctx context.Context, rule models.SearchRule, client *graphx.Client) ([]models.EmailSummary, error) {
	query := rules.Compile(rule)
	url := client.ResourceBase() + query.PathSuffix

	// Non-nil even when empty: this ends up as the JSON envelope's `data`
	// array, and pydantic's default_factory=list always serializes to
	// `[]`, never `null` (see CLAUDE.md's omitempty/nil-slice note).
	results := make([]models.EmailSummary, 0)
	for pr := range client.Paginate(ctx, url, query.Params, query.Headers, query.MaxResults) {
		if pr.Err != nil {
			return nil, pr.Err
		}
		summary, err := models.EmailSummaryFromGraph(pr.Item)
		if err != nil {
			return nil, err
		}
		results = append(results, summary)
	}

	if query.ClientSortDesc {
		// Graph can't server-side sort this query (see rules.Compile) —
		// sort client-side by receivedDateTime, newest first.
		sortByReceivedDesc(results)
	}
	return results, nil
}

func searchRecursive(ctx context.Context, rule models.SearchRule, client *graphx.Client, strictFolder bool) ([]models.EmailSummary, error) {
	folder := ""
	if rule.Folder != nil {
		folder = *rule.Folder
	}
	resolved, err := ResolveFolder(ctx, client, folder, strictFolder)
	if err != nil {
		return nil, err
	}
	ids, err := ListDescendantIDs(ctx, client, resolved)
	if err != nil {
		return nil, err
	}

	collected := make([]models.EmailSummary, 0)
	for _, fid := range ids {
		subRule := rule
		subRule.Folder = &fid
		one, err := searchOne(ctx, subRule, client)
		if err != nil {
			return nil, err
		}
		collected = append(collected, one...)
	}

	sortByReceivedDesc(collected)
	if rule.MaxResults != nil && *rule.MaxResults < len(collected) {
		collected = collected[:*rule.MaxResults]
	}
	return collected, nil
}

// sortByReceivedDesc mirrors search.py's sort key: receivedDateTime
// descending, with a "missing timestamp sorts last" sentinel
// (datetime.min in Python; Go's zero time.Time{} is the same instant,
// January 1 year 1 UTC, by definition). Stable, matching Python's
// sorted()/list.sort() (Timsort) tie-breaking guarantee.
func sortByReceivedDesc(items []models.EmailSummary) {
	sort.SliceStable(items, func(i, j int) bool {
		return receivedOrOldest(items[i]).After(receivedOrOldest(items[j]))
	})
}

func receivedOrOldest(e models.EmailSummary) time.Time {
	if e.ReceivedDateTime == nil {
		return time.Time{}
	}
	return e.ReceivedDateTime.Time
}
