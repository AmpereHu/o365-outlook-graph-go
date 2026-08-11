// Package services holds the business logic shared by cli/ and httpapi/,
// mirroring o365mail/services/*.py. Depends only on graphx/models/auth —
// never on cli or httpapi (see CLAUDE.md's layering rule).
package services

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// wellKnownFolders mirrors folders.py's WELL_KNOWN_FOLDERS.
var wellKnownFolders = map[string]bool{
	"inbox": true, "archive": true, "drafts": true, "sentitems": true,
	"deleteditems": true, "junkemail": true, "outbox": true, "clutter": true,
	"conversationhistory": true, "scheduled": true, "searchfolders": true,
}

// idMinLen mirrors folders.py's _ID_MIN_LEN.
const idMinLen = 60

const folderSelect = "id,displayName,parentFolderId,childFolderCount,totalItemCount,unreadItemCount"

// ListFolders recursively lists all mail folders with a fully-qualified
// Path, mirroring folders.py's list_folders.
func ListFolders(ctx context.Context, client *graphx.Client) ([]models.MailFolder, error) {
	result := make([]models.MailFolder, 0) // non-nil so a genuinely empty mailbox still serializes as `[]`, not `null`

	var walk func(url, prefix string) error
	walk = func(url, prefix string) error {
		params := graphx.SimpleParams(map[string]string{"$top": "100", "$select": folderSelect})
		for pr := range client.Paginate(ctx, url, params, nil, nil) {
			if pr.Err != nil {
				return pr.Err
			}
			folder := models.MailFolderFromGraph(pr.Item)
			name := folder.ID
			if folder.DisplayName != nil {
				name = *folder.DisplayName
			}
			path := prefix + name
			folder.Path = &path
			result = append(result, folder)
			if folder.ChildFolderCount > 0 {
				if err := walk(graphx.ChildFoldersURL(client.ResourceBase(), folder.ID), path+"/"); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if err := walk(graphx.MailFoldersURL(client.ResourceBase()), ""); err != nil {
		return nil, err
	}
	return result, nil
}

// ListDescendantIDs returns folderID and every descendant folder's ID,
// mirroring folders.py's list_descendant_ids.
func ListDescendantIDs(ctx context.Context, client *graphx.Client, folderID string) ([]string, error) {
	ids := []string{folderID}

	var walk func(fid string) error
	walk = func(fid string) error {
		url := graphx.ChildFoldersURL(client.ResourceBase(), fid)
		params := graphx.SimpleParams(map[string]string{"$top": "100", "$select": "id,childFolderCount"})
		for pr := range client.Paginate(ctx, url, params, nil, nil) {
			if pr.Err != nil {
				return pr.Err
			}
			folder := models.MailFolderFromGraph(pr.Item)
			ids = append(ids, folder.ID)
			if folder.ChildFolderCount > 0 {
				if err := walk(folder.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if err := walk(folderID); err != nil {
		return nil, err
	}
	return ids, nil
}

// ResolveFolder resolves the --folder value to a Graph-usable folder
// identifier, mirroring folders.py's resolve_folder.
func ResolveFolder(ctx context.Context, client *graphx.Client, spec string, strict bool) (string, error) {
	if strings.Contains(spec, "/") {
		var segments []string
		for _, s := range strings.Split(spec, "/") {
			s = strings.TrimSpace(s)
			if s != "" {
				segments = append(segments, s)
			}
		}
		return resolvePath(ctx, client, segments, strict)
	}
	if wellKnownFolders[strings.ToLower(spec)] {
		return spec, nil
	}
	if utf8.RuneCountInString(spec) >= idMinLen && !strings.Contains(spec, " ") {
		return spec, nil
	}
	return resolvePath(ctx, client, []string{spec}, strict)
}

func resolvePath(ctx context.Context, client *graphx.Client, segments []string, strict bool) (string, error) {
	if len(segments) == 0 {
		return "", apperr.NewNotFoundError("資料夾路徑為空。")
	}

	first := segments[0]
	var currentID string
	if wellKnownFolders[strings.ToLower(first)] {
		currentID = strings.ToLower(first)
	} else {
		match, err := findChild(ctx, client, graphx.MailFoldersURL(client.ResourceBase()), first, strict)
		if err != nil {
			return "", err
		}
		if match == nil {
			return "", apperr.NewNotFoundError("找不到資料夾：%s", first)
		}
		currentID = match.ID
	}

	for _, segment := range segments[1:] {
		url := graphx.ChildFoldersURL(client.ResourceBase(), currentID)
		match, err := findChild(ctx, client, url, segment, strict)
		if err != nil {
			return "", err
		}
		if match == nil {
			return "", apperr.NewNotFoundError("找不到子資料夾：%s", segment)
		}
		currentID = match.ID
	}
	return currentID, nil
}

// findChild mirrors folders.py's _find_child: exact match first, then
// case-insensitive; strict rejects multiple matches at either stage.
func findChild(ctx context.Context, client *graphx.Client, url, name string, strict bool) (*models.MailFolder, error) {
	params := graphx.SimpleParams(map[string]string{"$top": "100", "$select": "id,displayName,childFolderCount"})
	var candidates []models.MailFolder
	for pr := range client.Paginate(ctx, url, params, nil, nil) {
		if pr.Err != nil {
			return nil, pr.Err
		}
		candidates = append(candidates, models.MailFolderFromGraph(pr.Item))
	}

	var exact []models.MailFolder
	for _, c := range candidates {
		if c.DisplayName != nil && *c.DisplayName == name {
			exact = append(exact, c)
		}
	}
	if len(exact) > 0 {
		if strict && len(exact) > 1 {
			return nil, ambiguousFolderErr(name, exact)
		}
		return &exact[0], nil
	}

	lowered := strings.ToLower(name)
	var ci []models.MailFolder
	for _, c := range candidates {
		dn := ""
		if c.DisplayName != nil {
			dn = *c.DisplayName
		}
		if strings.ToLower(dn) == lowered {
			ci = append(ci, c)
		}
	}
	if len(ci) > 0 {
		if strict && len(ci) > 1 {
			return nil, ambiguousFolderErr(name, ci)
		}
		return &ci[0], nil
	}

	return nil, nil
}

func ambiguousFolderErr(name string, candidates []models.MailFolder) error {
	ids := make([]string, len(candidates))
	for i, c := range candidates {
		ids[i] = c.ID
	}
	return apperr.NewAmbiguousFolderError(name, ids)
}
