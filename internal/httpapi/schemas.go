package httpapi

import "github.com/AmpereHu/o365-outlook-graph-go/internal/models"

// MessagePage mirrors api/schemas.py's MessagePage.
type MessagePage struct {
	Items      []models.EmailSummary `json:"items"`
	Count      int                   `json:"count"`
	NextCursor *string               `json:"next_cursor"`
}
