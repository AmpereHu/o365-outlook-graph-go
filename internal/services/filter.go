package services

import (
	"strings"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// RecordFilter is the client-side equivalent of the search flags, applied
// to MessageRecords read from an export file (--input) and, for To and
// Domain only, to records streamed from a live scan (Recipient is stripped
// before compile — see scan.go). Empty fields are ignored.
// Address and subject comparisons are case-insensitive.
type RecordFilter struct {
	From            string     // sender address, exact
	To              string     // To or Cc address, exact
	SubjectContains string     // substring of subject
	Domain          string     // any of from/to/cc ends with "@"+Domain
	After           *time.Time // received >= After
	Before          *time.Time // received < Before
}

// ParseDateBound parses a "YYYY-MM-DD" flag value as UTC midnight, the
// same instant rules.Compile's fmtDate sends to Graph.
func ParseDateBound(s string) (*time.Time, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, apperr.NewUsageError("日期格式錯誤（需為 YYYY-MM-DD）：%s", s)
	}
	return &t, nil
}

// Match reports whether rec satisfies every non-empty criterion.
func (f RecordFilter) Match(rec models.MessageRecord) bool {
	if f.From != "" && (rec.From == nil || !addressEquals(rec.From, f.From)) {
		return false
	}
	if f.To != "" && !anyAddressEquals(rec.To, f.To) && !anyAddressEquals(rec.Cc, f.To) {
		return false
	}
	if f.SubjectContains != "" {
		subject := ""
		if rec.Subject != nil {
			subject = *rec.Subject
		}
		if !strings.Contains(strings.ToLower(subject), strings.ToLower(f.SubjectContains)) {
			return false
		}
	}
	if f.After != nil || f.Before != nil {
		if rec.ReceivedDateTime == nil {
			return false
		}
		at := rec.ReceivedDateTime.Time
		if f.After != nil && at.Before(*f.After) {
			return false
		}
		if f.Before != nil && !at.Before(*f.Before) {
			return false
		}
	}
	if f.Domain != "" && !recordHasDomain(rec, f.Domain) {
		return false
	}
	return true
}

func normalizedAddress(a *models.EmailAddress) string {
	if a == nil || a.Address == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(*a.Address))
}

func addressEquals(a *models.EmailAddress, want string) bool {
	return normalizedAddress(a) == strings.ToLower(strings.TrimSpace(want))
}

func anyAddressEquals(list []models.EmailAddress, want string) bool {
	for i := range list {
		if addressEquals(&list[i], want) {
			return true
		}
	}
	return false
}

func recordHasDomain(rec models.MessageRecord, domain string) bool {
	suffix := "@" + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "@"))
	if strings.HasSuffix(normalizedAddress(rec.From), suffix) {
		return true
	}
	for _, list := range [][]models.EmailAddress{rec.To, rec.Cc} {
		for i := range list {
			if strings.HasSuffix(normalizedAddress(&list[i]), suffix) {
				return true
			}
		}
	}
	return false
}
