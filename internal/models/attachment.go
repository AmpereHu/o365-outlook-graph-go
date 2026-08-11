package models

// AttachmentKind mirrors models/attachment.py's AttachmentKind StrEnum —
// a plain Go string type serializes to its literal value ("file" etc)
// with no custom MarshalJSON needed.
type AttachmentKind string

const (
	AttachmentKindFile      AttachmentKind = "file"
	AttachmentKindItem      AttachmentKind = "item"
	AttachmentKindReference AttachmentKind = "reference"
)

var odataTypeToKind = map[string]AttachmentKind{
	"#microsoft.graph.fileAttachment":      AttachmentKindFile,
	"#microsoft.graph.itemAttachment":      AttachmentKindItem,
	"#microsoft.graph.referenceAttachment": AttachmentKindReference,
}

// AttachmentMeta mirrors models/attachment.py's AttachmentMeta.
type AttachmentMeta struct {
	ID          string         `json:"id"`
	Name        *string        `json:"name"`
	ContentType *string        `json:"content_type"`
	Size        *int           `json:"size"`
	Kind        AttachmentKind `json:"kind"`
	IsInline    bool           `json:"is_inline"`
}

// AttachmentMetaFromGraph mirrors AttachmentMeta.from_graph.
func AttachmentMetaFromGraph(obj map[string]any) AttachmentMeta {
	kind, ok := odataTypeToKind[graphStr(obj["@odata.type"])]
	if !ok {
		kind = AttachmentKindFile
	}
	return AttachmentMeta{
		ID:          graphStr(obj["id"]),
		Name:        graphStrPtr(obj["name"]),
		ContentType: graphStrPtr(obj["contentType"]),
		Size:        graphIntPtr(obj["size"]),
		Kind:        kind,
		IsInline:    graphBool(obj["isInline"]),
	}
}
