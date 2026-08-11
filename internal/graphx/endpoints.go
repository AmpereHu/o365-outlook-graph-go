package graphx

import "fmt"

// Endpoints, all prefixed by resource_base ("/me" or "/users/{upn}").
// Mirrors graph/endpoints.py.

func MessagesURL(base string, folder string) string {
	if folder != "" {
		return fmt.Sprintf("%s/mailFolders/%s/messages", base, folder)
	}
	return base + "/messages"
}

func MailFoldersURL(base string) string { return base + "/mailFolders" }

func ChildFoldersURL(base, folderID string) string {
	return fmt.Sprintf("%s/mailFolders/%s/childFolders", base, folderID)
}

func MessageURL(base, messageID string) string {
	return fmt.Sprintf("%s/messages/%s", base, messageID)
}

func AttachmentsURL(base, messageID string) string {
	return fmt.Sprintf("%s/messages/%s/attachments", base, messageID)
}

func AttachmentValueURL(base, messageID, attachmentID string) string {
	return fmt.Sprintf("%s/messages/%s/attachments/%s/$value", base, messageID, attachmentID)
}
