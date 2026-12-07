// Package rules compiles a SearchRule into Graph query parameters. Mirrors
// o365mail/services/rule_compiler.py — this is the single highest-risk
// piece of logic in the whole port: a wrong _filter_blocks_orderby
// equivalent makes Graph reject the query with "The restriction or sort
// order is too complex for this operation", which is exactly the shape of
// query the primary downstream API consumer sends (sender +
// subject_contains + has_attachments + folder).
package rules

import (
	"fmt"
	"strings"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// SelectFields mirrors rule_compiler.py's SELECT_FIELDS.
const SelectFields = "id,subject,from,receivedDateTime,hasAttachments,isRead,bodyPreview,webLink"

// MaxTop mirrors rule_compiler.py's MAX_TOP ($top upper bound).
const MaxTop = 1000

// Compile mirrors rule_compiler.py's compile_rule.
func Compile(rule models.SearchRule) models.GraphQuery {
	// Recipient forces search-mode: Graph rejects toRecipients/any(...) in
	// $filter ("The query filter contains one or more invalid nodes."), so
	// --to is only expressible as KQL.
	useSearch := str(rule.Text) != "" || str(rule.BodyContains) != "" || str(rule.AttachmentName) != "" ||
		str(rule.Recipient) != ""

	top := rule.EffectiveTop()
	if top < 1 {
		top = 1
	}
	if top > MaxTop {
		top = MaxTop
	}

	pathSuffix := "/messages"
	if folder := str(rule.Folder); folder != "" {
		pathSuffix = fmt.Sprintf("/mailFolders/%s/messages", folder)
	}

	params := []models.QueryParam{
		{Key: "$select", Value: SelectFields},
		{Key: "$top", Value: fmt.Sprintf("%d", top)},
	}
	headers := map[string]string{}
	clientSortDesc := false
	strategy := models.StrategyFilter

	if useSearch {
		strategy = models.StrategySearch
		params = append(params, models.QueryParam{Key: "$search", Value: `"` + buildKQL(rule) + `"`})
		headers["ConsistencyLevel"] = "eventual"
	} else {
		if flt := buildFilter(rule); flt != "" {
			params = append(params, models.QueryParam{Key: "$filter", Value: flt})
		}
		if rule.EffectiveOrderDesc() {
			if filterBlocksOrderby(rule) {
				clientSortDesc = true
			} else {
				params = append(params, models.QueryParam{Key: "$orderby", Value: "receivedDateTime desc"})
			}
		}
	}

	return models.GraphQuery{
		Strategy:       strategy,
		PathSuffix:     pathSuffix,
		Params:         params,
		Headers:        headers,
		MaxResults:     rule.MaxResults,
		ClientSortDesc: clientSortDesc,
	}
}

// filterBlocksOrderby mirrors rule_compiler.py's _filter_blocks_orderby:
// only a receivedDateTime-only filter (or no filter) can coexist with
// $orderby receivedDateTime; any of sender/subject_contains/
// has_attachments/is_read forces client-side sorting instead.
func filterBlocksOrderby(rule models.SearchRule) bool {
	return str(rule.Sender) != "" ||
		str(rule.SubjectContains) != "" ||
		rule.HasAttachments != nil ||
		rule.IsRead != nil
}

// buildKQL mirrors rule_compiler.py's _build_kql: AND-joined KQL terms.
func buildKQL(rule models.SearchRule) string {
	var terms []string
	if v := str(rule.Sender); v != "" {
		terms = append(terms, "from:"+v)
	}
	if v := str(rule.Recipient); v != "" {
		terms = append(terms, fmt.Sprintf("(to:%s OR cc:%s)", v, v))
	}
	if v := str(rule.SubjectContains); v != "" {
		terms = append(terms, "subject:"+v)
	}
	if v := str(rule.BodyContains); v != "" {
		terms = append(terms, "body:"+v)
	}
	if v := str(rule.AttachmentName); v != "" {
		terms = append(terms, "attachment:"+v)
	}
	if rule.Received != nil {
		if after := str(rule.Received.After); after != "" {
			terms = append(terms, "received>="+after)
		}
		if before := str(rule.Received.Before); before != "" {
			terms = append(terms, "received<"+before)
		}
	}
	if v := str(rule.Text); v != "" {
		terms = append(terms, v)
	}
	return strings.Join(terms, " AND ")
}

// buildFilter mirrors rule_compiler.py's _build_filter: and-joined OData
// clauses.
func buildFilter(rule models.SearchRule) string {
	var clauses []string
	if v := str(rule.Sender); v != "" {
		clauses = append(clauses, fmt.Sprintf("from/emailAddress/address eq '%s'", odataEscape(v)))
	}
	if v := str(rule.SubjectContains); v != "" {
		clauses = append(clauses, fmt.Sprintf("contains(subject,'%s')", odataEscape(v)))
	}
	if rule.Received != nil {
		if after := str(rule.Received.After); after != "" {
			clauses = append(clauses, fmt.Sprintf("receivedDateTime ge %s", fmtDate(after)))
		}
		if before := str(rule.Received.Before); before != "" {
			clauses = append(clauses, fmt.Sprintf("receivedDateTime lt %s", fmtDate(before)))
		}
	}
	if rule.HasAttachments != nil {
		clauses = append(clauses, fmt.Sprintf("hasAttachments eq %s", odataBool(*rule.HasAttachments)))
	}
	if rule.IsRead != nil {
		clauses = append(clauses, fmt.Sprintf("isRead eq %s", odataBool(*rule.IsRead)))
	}
	return strings.Join(clauses, " and ")
}

// odataEscape mirrors rule_compiler.py's _odata_escape: single quotes are
// escaped by doubling, per OData string literal syntax.
func odataEscape(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

// fmtDate mirrors rule_compiler.py's _fmt_date. value is a "YYYY-MM-DD"
// date string (see DateRange); Graph filters need a full timestamp.
func fmtDate(value string) string {
	return value + "T00:00:00Z"
}

func odataBool(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
