package cli

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/httpapi"
)

func newServeCmd() *cobra.Command {
	var host string
	var port int
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "啟動 REST API 服務（取代 uvicorn o365mail.api.app:app）",
		RunE: func(cmd *cobra.Command, args []string) error {
			addr := fmt.Sprintf("%s:%d", host, port)
			srv := httpapi.NewServer(addr)
			fmt.Fprintf(os.Stderr, "o365mail serve listening on http://%s/v1\n", addr)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "監聽位址")
	cmd.Flags().IntVar(&port, "port", 5011, "監聽埠")
	return cmd
}
