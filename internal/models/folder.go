package models

// MailFolder mirrors models/folder.py's MailFolder. Path is filled in by
// services/folders.go's listing walk (services/folders.py's list_folders),
// not present on a single Graph object.
type MailFolder struct {
	ID               string  `json:"id"`
	DisplayName      *string `json:"display_name"`
	Path             *string `json:"path"`
	ParentFolderID   *string `json:"parent_folder_id"`
	ChildFolderCount int     `json:"child_folder_count"`
	TotalItemCount   *int    `json:"total_item_count"`
	UnreadItemCount  *int    `json:"unread_item_count"`
}

// MailFolderFromGraph mirrors MailFolder.from_graph.
func MailFolderFromGraph(obj map[string]any) MailFolder {
	return MailFolder{
		ID:               graphStr(obj["id"]),
		DisplayName:      graphStrPtr(obj["displayName"]),
		ParentFolderID:   graphStrPtr(obj["parentFolderId"]),
		ChildFolderCount: graphInt(obj["childFolderCount"]),
		TotalItemCount:   graphIntPtr(obj["totalItemCount"]),
		UnreadItemCount:  graphIntPtr(obj["unreadItemCount"]),
	}
}
