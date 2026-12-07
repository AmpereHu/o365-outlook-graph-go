package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

var contactHeaders = []string{"address", "name", "from_count", "to_count", "cc_count", "total", "first_seen", "last_seen"}

func contactCells(rows []services.ContactRow) [][]string {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{
			r.Address, r.Name,
			strconv.Itoa(r.FromCount), strconv.Itoa(r.ToCount), strconv.Itoa(r.CcCount), strconv.Itoa(r.Total),
			fmtGraphTime(r.FirstSeen), fmtGraphTime(r.LastSeen),
		})
	}
	return out
}

func newContactsCmd() *cobra.Command {
	var f scanFlags
	cmd := &cobra.Command{
		Use:   "contacts",
		Short: "彙整寄件人／收件人／副本地址與出現次數",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			agg := services.NewContactsAggregator()
			runAggregate(cmd, "contacts", &f, agg.Add, agg.Messages, func() ([]string, [][]string, any, int) {
				rows := agg.Rows()
				return contactHeaders, contactCells(rows), rows, len(rows)
			})
			return nil
		},
	}
	f.register(cmd, true)
	return cmd
}

// runAggregate is the shared flow of contacts/subjects: validate, feed
// every record to add, then write --out or print a table / envelope.
func runAggregate(cmd *cobra.Command, command string, f *scanFlags,
	add func(models.MessageRecord), messages func() int,
	render func() (headers []string, cells [][]string, data any, count int)) {

	if err := f.validate(cmd); err != nil {
		emitFailure(command, err)
		return
	}
	if f.out != "" {
		if _, err := tabularFormatFor(f.out); err != nil {
			emitFailure(command, err)
			return
		}
	}
	if _, err := f.forEachRecord(cmd, func(rec models.MessageRecord) error {
		add(rec)
		return nil
	}); err != nil {
		emitFailure(command, err)
		return
	}

	headers, cells, data, count := render()
	if f.out != "" {
		if err := writeTabularFile(f.out, headers, cells, data); err != nil {
			emitFailure(command, err)
			return
		}
		emitFileSummary(command, f.out, count, messages())
		return
	}
	emitSuccess(command, data, &count)
	if !jsonFlag {
		fmt.Print(renderTable(headers, cells))
	}
}
