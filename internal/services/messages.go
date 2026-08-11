package services

import (
	"context"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// DetailSelect mirrors messages.py's DETAIL_SELECT.
const DetailSelect = "id,subject,from,toRecipients,ccRecipients,bccRecipients," +
	"receivedDateTime,hasAttachments,isRead,bodyPreview,webLink,body"

// GetMessage retrieves a single message's full content, mirroring
// messages.py's get_message. preferHTML requests HTML body content via
// the Prefer header.
func GetMessage(ctx context.Context, client *graphx.Client, messageID string, preferHTML bool) (models.EmailDetail, error) {
	url := graphx.MessageURL(client.ResourceBase(), messageID)
	var headers map[string]string
	if preferHTML {
		headers = map[string]string{"Prefer": `outlook.body-content-type="html"`}
	}
	obj, err := client.GetJSON(ctx, url, graphx.SimpleParams(map[string]string{"$select": DetailSelect}), headers)
	if err != nil {
		return models.EmailDetail{}, err
	}
	return models.EmailDetailFromGraph(obj)
}
