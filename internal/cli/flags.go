package cli

import (
	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/rules"
)

// searchOptions carries the CLI-flag-derived overrides for a search-family
// command (search/fetch). Pointer fields are nil when the flag wasn't
// passed, mirroring Typer's None-default optional options.
type searchOptions struct {
	Sender         *string
	Recipient      *string
	Subject        *string
	Text           *string
	AttachmentName *string
	After          *string // "YYYY-MM-DD"
	Before         *string
	HasAttachments *bool
	Folder         *string
	Limit          *int
	RulesFile      string
	RuleName       string
}

// ruleFromOptions merges a rule file (if any) with CLI flag overrides,
// mirroring cli/shared.py's rule_from_options.
func ruleFromOptions(opts searchOptions) (models.SearchRule, error) {
	base := models.NewSearchRule()
	effectiveRulesFile := opts.RulesFile

	if effectiveRulesFile == "" && opts.RuleName != "" {
		effectiveRulesFile = config.ResolveConfigFile()
		if effectiveRulesFile == "" {
			return models.SearchRule{}, apperr.NewUsageError(
				"找不到規則 %q：未指定 --rules，也找不到設定檔（o365mail.toml）。", opts.RuleName)
		}
	}

	if effectiveRulesFile != "" {
		list, err := rules.LoadRules(effectiveRulesFile)
		if err != nil {
			return models.SearchRule{}, err
		}
		switch {
		case opts.RuleName != "":
			selected, err := rules.SelectRule(list, opts.RuleName)
			if err != nil {
				return models.SearchRule{}, err
			}
			base = selected
		case len(list) == 1:
			base = list[0]
		default:
			return models.SearchRule{}, apperr.NewUsageError("規則檔含多筆規則，請以 --rule 指定名稱。")
		}
	}

	if opts.Sender != nil {
		base.Sender = opts.Sender
	}
	if opts.Recipient != nil {
		base.Recipient = opts.Recipient
	}
	if opts.Subject != nil {
		base.SubjectContains = opts.Subject
	}
	if opts.Text != nil {
		base.Text = opts.Text
	}
	if opts.AttachmentName != nil {
		base.AttachmentName = opts.AttachmentName
	}
	if opts.HasAttachments != nil {
		base.HasAttachments = opts.HasAttachments
	}
	if opts.Folder != nil {
		base.Folder = opts.Folder
	}
	if opts.Limit != nil {
		base.MaxResults = opts.Limit
	}
	if opts.After != nil || opts.Before != nil {
		received := models.DateRange{}
		if base.Received != nil {
			received = *base.Received
		}
		if opts.After != nil {
			received.After = opts.After
		}
		if opts.Before != nil {
			received.Before = opts.Before
		}
		base.Received = &received
	}

	return base, nil
}
