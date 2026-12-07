package services

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// NoSubject is the display text for messages whose subject is empty after
// normalization.
const NoSubject = "(無主旨)"

// subjectPrefix matches one leading reply/forward marker, ASCII or CJK,
// with a half- or full-width colon. "Release:" does not match because the
// colon must follow the marker (plus optional spaces) directly.
var subjectPrefix = regexp.MustCompile(`(?i)^\s*(?:re|fw|fwd|回覆|回复|轉寄|转发|答覆|答复)\s*[:：]\s*`)

// NormalizeSubject strips every stacked reply/forward prefix and collapses
// whitespace. Returns "" when nothing is left.
func NormalizeSubject(s string) string {
	for {
		loc := subjectPrefix.FindStringIndex(s)
		if loc == nil {
			break
		}
		s = s[loc[1]:]
	}
	return strings.Join(strings.Fields(s), " ")
}

// ContactRow is one address in `o365mail contacts` output.
type ContactRow struct {
	Address   string            `json:"address"`
	Name      string            `json:"name"`
	FromCount int               `json:"from_count"`
	ToCount   int               `json:"to_count"`
	CcCount   int               `json:"cc_count"`
	Total     int               `json:"total"`
	FirstSeen *models.GraphTime `json:"first_seen"`
	LastSeen  *models.GraphTime `json:"last_seen"`
}

type contactRole int

const (
	roleFrom contactRole = iota
	roleTo
	roleCc
)

type nameStat struct {
	count int
	last  time.Time
}

type contactAcc struct {
	row   ContactRow
	names map[string]*nameStat
}

// ContactsAggregator tallies how often each address appears as sender, To
// or Cc. An address repeated within one message's To (or Cc) counts once.
type ContactsAggregator struct {
	byAddr   map[string]*contactAcc
	messages int
}

func NewContactsAggregator() *ContactsAggregator {
	return &ContactsAggregator{byAddr: map[string]*contactAcc{}}
}

func (a *ContactsAggregator) Messages() int { return a.messages }

func (a *ContactsAggregator) Add(rec models.MessageRecord) {
	a.messages++
	if rec.From != nil {
		a.touch(*rec.From, roleFrom, rec.ReceivedDateTime)
	}
	a.touchAll(rec.To, roleTo, rec.ReceivedDateTime)
	a.touchAll(rec.Cc, roleCc, rec.ReceivedDateTime)
}

func (a *ContactsAggregator) touchAll(list []models.EmailAddress, role contactRole, at *models.GraphTime) {
	seen := map[string]bool{}
	for i := range list {
		key := normalizedAddress(&list[i])
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		a.touch(list[i], role, at)
	}
}

func (a *ContactsAggregator) touch(addr models.EmailAddress, role contactRole, at *models.GraphTime) {
	key := normalizedAddress(&addr)
	if key == "" {
		return
	}
	acc, ok := a.byAddr[key]
	if !ok {
		acc = &contactAcc{row: ContactRow{Address: key}, names: map[string]*nameStat{}}
		a.byAddr[key] = acc
	}
	switch role {
	case roleFrom:
		acc.row.FromCount++
	case roleTo:
		acc.row.ToCount++
	case roleCc:
		acc.row.CcCount++
	}
	acc.row.FirstSeen, acc.row.LastSeen = widenSeen(acc.row.FirstSeen, acc.row.LastSeen, at)
	if addr.Name != nil {
		if name := strings.TrimSpace(*addr.Name); name != "" {
			st, ok := acc.names[name]
			if !ok {
				st = &nameStat{}
				acc.names[name] = st
			}
			st.count++
			if t := timeOrZero(at); t.After(st.last) {
				st.last = t
			}
		}
	}
}

// Rows returns one row per address, sorted by Total descending then
// Address ascending. Never nil.
func (a *ContactsAggregator) Rows() []ContactRow {
	rows := make([]ContactRow, 0, len(a.byAddr))
	for _, acc := range a.byAddr {
		row := acc.row
		row.Total = row.FromCount + row.ToCount + row.CcCount
		row.Name = mostUsedName(acc.names)
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		return rows[i].Address < rows[j].Address
	})
	return rows
}

// mostUsedName picks the most frequent display name; ties go to the one
// seen most recently, then to the lexicographically smaller name.
func mostUsedName(names map[string]*nameStat) string {
	best := ""
	var bestStat *nameStat
	for name, st := range names {
		switch {
		case bestStat == nil,
			st.count > bestStat.count,
			st.count == bestStat.count && st.last.After(bestStat.last),
			st.count == bestStat.count && st.last.Equal(bestStat.last) && name < best:
			best, bestStat = name, st
		}
	}
	return best
}

// SubjectRow is one normalized subject in `o365mail subjects` output.
type SubjectRow struct {
	Subject   string            `json:"subject"`
	Count     int               `json:"count"`
	FirstSeen *models.GraphTime `json:"first_seen"`
	LastSeen  *models.GraphTime `json:"last_seen"`
}

type subjectAcc struct {
	row       SubjectRow
	key       string
	displayAt time.Time
}

// SubjectsAggregator groups messages by NormalizeSubject (case-folded).
// The displayed subject is the normalized text of the group's most recent
// message.
type SubjectsAggregator struct {
	byKey    map[string]*subjectAcc
	messages int
}

func NewSubjectsAggregator() *SubjectsAggregator {
	return &SubjectsAggregator{byKey: map[string]*subjectAcc{}}
}

func (a *SubjectsAggregator) Messages() int { return a.messages }

func (a *SubjectsAggregator) Add(rec models.MessageRecord) {
	a.messages++
	raw := ""
	if rec.Subject != nil {
		raw = *rec.Subject
	}
	norm := NormalizeSubject(raw)
	if norm == "" {
		norm = NoSubject
	}
	key := strings.ToLower(norm)
	at := timeOrZero(rec.ReceivedDateTime)

	acc, ok := a.byKey[key]
	if !ok {
		acc = &subjectAcc{row: SubjectRow{Subject: norm}, key: key, displayAt: at}
		a.byKey[key] = acc
	} else if at.After(acc.displayAt) {
		acc.row.Subject, acc.displayAt = norm, at
	}
	acc.row.Count++
	acc.row.FirstSeen, acc.row.LastSeen = widenSeen(acc.row.FirstSeen, acc.row.LastSeen, rec.ReceivedDateTime)
}

// Rows returns one row per group, sorted by Count descending then by the
// case-folded subject ascending. Never nil.
func (a *SubjectsAggregator) Rows() []SubjectRow {
	accs := make([]*subjectAcc, 0, len(a.byKey))
	for _, acc := range a.byKey {
		accs = append(accs, acc)
	}
	sort.Slice(accs, func(i, j int) bool {
		if accs[i].row.Count != accs[j].row.Count {
			return accs[i].row.Count > accs[j].row.Count
		}
		return accs[i].key < accs[j].key
	})
	rows := make([]SubjectRow, 0, len(accs))
	for _, acc := range accs {
		rows = append(rows, acc.row)
	}
	return rows
}

func widenSeen(first, last, at *models.GraphTime) (*models.GraphTime, *models.GraphTime) {
	if at == nil {
		return first, last
	}
	if first == nil || at.Time.Before(first.Time) {
		first = at
	}
	if last == nil || at.Time.After(last.Time) {
		last = at
	}
	return first, last
}

func timeOrZero(at *models.GraphTime) time.Time {
	if at == nil {
		return time.Time{}
	}
	return at.Time
}
