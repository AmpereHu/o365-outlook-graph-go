package cli

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

// renderTable renders a simple space-padded table. Uses go-runewidth
// rather than raw rune counts (or text/tabwriter, which counts runes, not
// display width) because subjects/sender names routinely contain CJK
// characters, which are double-width in a terminal — a naive rune-count
// pad would visibly misalign every row that mixes CJK and ASCII.
func renderTable(headers []string, rows [][]string) string {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = runewidth.StringWidth(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i >= len(widths) {
				continue
			}
			if w := runewidth.StringWidth(cell); w > widths[i] {
				widths[i] = w
			}
		}
	}

	var b strings.Builder
	writeRow := func(cells []string) {
		for i, cell := range cells {
			b.WriteString(padRight(cell, widths[i]))
			if i < len(cells)-1 {
				b.WriteString("  ")
			}
		}
		b.WriteByte('\n')
	}

	writeRow(headers)
	for i, w := range widths {
		b.WriteString(strings.Repeat("-", w))
		if i < len(widths)-1 {
			b.WriteString("  ")
		}
	}
	b.WriteByte('\n')
	for _, row := range rows {
		writeRow(row)
	}
	return b.String()
}

func padRight(s string, width int) string {
	w := runewidth.StringWidth(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func fmtAddr(addr *models.EmailAddress) string {
	if addr == nil {
		return ""
	}
	name, address := "", ""
	if addr.Name != nil {
		name = *addr.Name
	}
	if addr.Address != nil {
		address = *addr.Address
	}
	if name != "" && address != "" {
		return name + " <" + address + ">"
	}
	if address != "" {
		return address
	}
	return name
}

// messagePanel mirrors cli/render.py's message_panel (a rich Panel there;
// a plain bordered text block here).
func messagePanel(detail models.EmailDetail) string {
	var b strings.Builder
	fmt.Fprintf(&b, "┌─ %s\n", detail.ID)
	fmt.Fprintf(&b, "│ 主旨: %s\n", strOrEmpty(detail.Subject))
	fmt.Fprintf(&b, "│ 寄件: %s\n", fmtAddr(detail.Sender))
	recipients := make([]string, 0, len(detail.To))
	for _, a := range detail.To {
		recipients = append(recipients, fmtAddr(&a))
	}
	fmt.Fprintf(&b, "│ 收件: %s\n", strings.Join(recipients, ", "))
	if detail.ReceivedDateTime != nil {
		fmt.Fprintf(&b, "│ 時間: %s\n", detail.ReceivedDateTime.Time.Format("2006-01-02T15:04:05Z07:00"))
	}
	b.WriteString("│\n")
	b.WriteString(strOrEmpty(detail.Body))
	b.WriteByte('\n')
	return b.String()
}

func strOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// emailsTable mirrors cli/render.py's emails_table.
func emailsTable(emails []models.EmailSummary) string {
	rows := make([][]string, 0, len(emails))
	for _, e := range emails {
		received := ""
		if e.ReceivedDateTime != nil {
			received = e.ReceivedDateTime.Time.Local().Format("2006-01-02 15:04")
		}
		attachmentMark := ""
		if e.HasAttachments {
			attachmentMark = "📎"
		}
		rows = append(rows, []string{received, fmtAddr(e.Sender), strOrEmpty(e.Subject), attachmentMark, e.ID})
	}
	return renderTable([]string{"日期", "寄件者", "主旨", "附件", "ID"}, rows)
}

// foldersTable mirrors cli/render.py's folders_table.
func foldersTable(folders []models.MailFolder) string {
	rows := make([][]string, 0, len(folders))
	for _, f := range folders {
		path := ""
		switch {
		case f.Path != nil:
			path = *f.Path
		case f.DisplayName != nil:
			path = *f.DisplayName
		}
		unread, total := "", ""
		if f.UnreadItemCount != nil {
			unread = strconv.Itoa(*f.UnreadItemCount)
		}
		if f.TotalItemCount != nil {
			total = strconv.Itoa(*f.TotalItemCount)
		}
		rows = append(rows, []string{path, unread, total, f.ID})
	}
	return renderTable([]string{"路徑", "未讀", "總數", "ID"}, rows)
}

// fetchTable mirrors cli/render.py's fetch_table.
func fetchTable(results []services.FetchResult) string {
	rows := make([][]string, 0, len(results))
	for _, r := range results {
		parent := ""
		if len(r.Saved) > 0 {
			parent = filepath.Dir(r.Saved[0])
		}
		rows = append(rows, []string{strOrEmpty(r.Subject), strconv.Itoa(len(r.Saved)), parent, r.MessageID})
	}
	return renderTable([]string{"主旨", "附件數", "存檔位置", "ID"}, rows)
}

// attachmentsTable mirrors cli/render.py's attachments_table.
func attachmentsTable(attachments []models.AttachmentMeta) string {
	rows := make([][]string, 0, len(attachments))
	for _, a := range attachments {
		size := ""
		if a.Size != nil {
			size = strconv.Itoa(*a.Size)
		}
		rows = append(rows, []string{strOrEmpty(a.Name), strOrEmpty(a.ContentType), size, string(a.Kind), a.ID})
	}
	return renderTable([]string{"名稱", "型別", "大小", "種類", "ID"}, rows)
}
