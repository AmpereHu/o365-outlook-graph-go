package cli

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func TestTabularFormatFor(t *testing.T) {
	if f, err := tabularFormatFor("out/Contacts.CSV"); err != nil || f != formatCSV {
		t.Errorf("csv: %v %v", f, err)
	}
	if f, err := tabularFormatFor("x.json"); err != nil || f != formatJSON {
		t.Errorf("json: %v %v", f, err)
	}
	_, err := tabularFormatFor("x.txt")
	var usage *apperr.UsageError
	if !errors.As(err, &usage) {
		t.Errorf("txt should be UsageError, got %v", err)
	}
}

func TestWriteCSV_BOMHeaderAndQuoting(t *testing.T) {
	var buf bytes.Buffer
	if err := writeCSV(&buf, []string{"subject", "count"}, [][]string{{"報價, 第二版", "2"}}); err != nil {
		t.Fatal(err)
	}
	want := "\ufeffsubject,count\n\"報價, 第二版\",2\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestFmtGraphTime(t *testing.T) {
	if fmtGraphTime(nil) != "" {
		t.Error("nil should format as empty")
	}
	g := models.NewGraphTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if got := fmtGraphTime(&g); got != "2026-01-02T03:04:05Z" {
		t.Errorf("got %q", got)
	}
}
