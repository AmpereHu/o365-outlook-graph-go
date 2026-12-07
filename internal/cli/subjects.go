package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

var subjectHeaders = []string{"subject", "count", "first_seen", "last_seen"}

func subjectCells(rows []services.SubjectRow) [][]string {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{r.Subject, strconv.Itoa(r.Count), fmtGraphTime(r.FirstSeen), fmtGraphTime(r.LastSeen)})
	}
	return out
}

func newSubjectsCmd() *cobra.Command {
	var f scanFlags
	cmd := &cobra.Command{
		Use:   "subjects",
		Short: "依主旨（去除 RE:/FW: 等前綴）彙整信件數",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			agg := services.NewSubjectsAggregator()
			runAggregate(cmd, "subjects", &f, agg.Add, agg.Messages, func() ([]string, [][]string, any, int) {
				rows := agg.Rows()
				return subjectHeaders, subjectCells(rows), rows, len(rows)
			})
			return nil
		},
	}
	f.register(cmd, true)
	return cmd
}
