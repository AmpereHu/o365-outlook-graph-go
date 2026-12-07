package services

import (
	"context"
	"errors"
	"strings"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/rules"
)

// ScanSelectFields is the $select for export/contacts/subjects scans —
// distinct from rules.SelectFields, which `search` keeps for Python parity.
const ScanSelectFields = "id,conversationId,subject,from,toRecipients,ccRecipients,receivedDateTime"

// progressEvery is how many records pass between progress reports.
const progressEvery = 1000

// excludedByDefault are skipped, with their subfolders, by a full-mailbox
// scan unless ScanOptions.AllFolders is set.
var excludedByDefault = []string{"junkemail", "deleteditems"}

// ScanOptions tunes ScanMessages. Limit <= 0 means unlimited; Progress may
// be nil.
type ScanOptions struct {
	Recursive  bool
	Strict     bool
	AllFolders bool
	Domain     string
	Limit      int
	Progress   func(done, estimated int)
}

type scanTarget struct {
	id    string
	path  string
	count *int
}

// ScanMessages streams every message matching rule, folder by folder, to
// emit as a MessageRecord, and returns how many records emit received.
// With rule.Folder unset it covers the whole mailbox except junk/deleted
// (see ScanOptions.AllFolders); otherwise the resolved folder, plus its
// subtree when Recursive. Folders reporting zero items are skipped. Graph
// is not asked to sort. rule.Recipient and opts.Domain are matched
// client-side. A non-nil error from emit stops the scan and is returned
// as-is.
func ScanMessages(ctx context.Context, client *graphx.Client, rule models.SearchRule, opts ScanOptions, emit func(models.MessageRecord) error) (int, error) {
	folders, err := ListFolders(ctx, client)
	if err != nil {
		return 0, err
	}
	targets, err := scanTargets(ctx, client, folders, rule, opts)
	if err != nil {
		return 0, err
	}

	estimated := 0
	for _, t := range targets {
		if t.count != nil {
			estimated += *t.count
		}
	}

	// --to is matched here rather than by Graph: Graph rejects a recipient
	// $filter, and KQL would cap each folder at 1000 results (compileScan
	// strips Recipient so the scan stays in filter-mode).
	filter := RecordFilter{Domain: opts.Domain}
	if rule.Recipient != nil {
		filter.To = *rule.Recipient
	}
	// read counts every record converted from Graph (progress); done counts
	// only matched/emitted records (return value and Limit).
	done, read, reported := 0, 0, -1
	report := func() {
		if opts.Progress != nil && read != reported {
			opts.Progress(read, estimated)
			reported = read
		}
	}

	for _, t := range targets {
		q, err := compileScan(rule, t.id)
		if err != nil {
			return done, err
		}
		url := client.ResourceBase() + q.PathSuffix
		for pr := range client.Paginate(ctx, url, q.Params, q.Headers, nil) {
			if pr.Err != nil {
				return done, pr.Err
			}
			rec, err := models.MessageRecordFromGraph(pr.Item, t.path)
			if err != nil {
				return done, err
			}
			read++
			if read%progressEvery == 0 {
				report()
			}
			if !filter.Match(rec) {
				continue
			}
			if err := emit(rec); err != nil {
				return done, err
			}
			done++
			if opts.Limit > 0 && done >= opts.Limit {
				report()
				return done, nil
			}
		}
	}
	report()
	return done, nil
}

// compileScan reuses rules.Compile for the $filter, then swaps in the
// scan's $select, the largest page size, and no ordering. Recipient is
// removed first: in rules.Compile it forces KQL search-mode, which the
// scan avoids by filtering recipients client-side (see ScanMessages).
func compileScan(rule models.SearchRule, folderID string) (models.GraphQuery, error) {
	r := rule
	r.Recipient = nil
	r.Folder = &folderID
	top := rules.MaxTop
	r.Top = &top
	r.MaxResults = nil
	noOrder := false
	r.OrderDesc = &noOrder

	q := rules.Compile(r)
	if q.Strategy != models.StrategyFilter {
		return models.GraphQuery{}, apperr.NewUsageError("掃描不支援全文搜尋條件（text／body／attachment）")
	}
	for i := range q.Params {
		if q.Params[i].Key == "$select" {
			q.Params[i].Value = ScanSelectFields
		}
	}
	return q, nil
}

func scanTargets(ctx context.Context, client *graphx.Client, folders []models.MailFolder, rule models.SearchRule, opts ScanOptions) ([]scanTarget, error) {
	byID := make(map[string]models.MailFolder, len(folders))
	children := map[string][]string{}
	for _, f := range folders {
		byID[f.ID] = f
		if f.ParentFolderID != nil {
			children[*f.ParentFolderID] = append(children[*f.ParentFolderID], f.ID)
		}
	}

	var ids []string
	if rule.Folder != nil && *rule.Folder != "" {
		resolved, err := ResolveFolder(ctx, client, *rule.Folder, opts.Strict)
		if err != nil {
			return nil, err
		}
		if wellKnownFolders[strings.ToLower(resolved)] {
			if resolved, err = wellKnownFolderID(ctx, client, resolved); err != nil {
				return nil, err
			}
		}
		ids = []string{resolved}
		if opts.Recursive {
			ids = append(ids, descendantIDs(children, resolved)...)
		}
	} else {
		excluded := map[string]bool{}
		if !opts.AllFolders {
			for _, name := range excludedByDefault {
				id, err := wellKnownFolderID(ctx, client, name)
				var notFound *apperr.NotFoundError
				if errors.As(err, &notFound) {
					continue // mailbox has no such folder: nothing to exclude
				}
				if err != nil {
					return nil, err
				}
				excluded[id] = true
				for _, d := range descendantIDs(children, id) {
					excluded[d] = true
				}
			}
		}
		for _, f := range folders {
			if !excluded[f.ID] {
				ids = append(ids, f.ID)
			}
		}
	}

	targets := make([]scanTarget, 0, len(ids))
	for _, id := range ids {
		t := scanTarget{id: id, path: id}
		if f, ok := byID[id]; ok {
			if f.Path != nil {
				t.path = *f.Path
			}
			t.count = f.TotalItemCount
		}
		if t.count != nil && *t.count == 0 {
			continue
		}
		targets = append(targets, t)
	}
	return targets, nil
}

// descendantIDs walks the already-listed folder tree depth-first.
func descendantIDs(children map[string][]string, id string) []string {
	var out []string
	for _, c := range children[id] {
		out = append(out, c)
		out = append(out, descendantIDs(children, c)...)
	}
	return out
}

// wellKnownFolderID turns a well-known name ("inbox", "junkemail", …) into
// the folder's real ID so it can be matched against ListFolders output.
func wellKnownFolderID(ctx context.Context, client *graphx.Client, name string) (string, error) {
	url := graphx.MailFoldersURL(client.ResourceBase()) + "/" + name
	obj, err := client.GetJSON(ctx, url, graphx.SimpleParams(map[string]string{"$select": "id"}), nil)
	if err != nil {
		return "", err
	}
	id, _ := obj["id"].(string)
	if id == "" {
		return "", apperr.NewNotFoundError("找不到資料夾：%s", name)
	}
	return id, nil
}
