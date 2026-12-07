package services

import (
	"errors"
	"strings"
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func TestReadRecords_ReadsLinesAndSkipsBlank(t *testing.T) {
	in := `{"id":"m1","conversation_id":null,"subject":"a","from":null,"to":[],"cc":[],"received_date_time":null,"folder":"Inbox"}

{"id":"m2","conversation_id":null,"subject":"b","from":null,"to":[],"cc":[],"received_date_time":null,"folder":"Inbox"}
`
	var ids []string
	err := ReadRecords(strings.NewReader(in), func(r models.MessageRecord) error {
		ids = append(ids, r.ID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "m1,m2" {
		t.Errorf("ids = %v", ids)
	}
}

func TestReadRecords_BadLineIsUsageErrorWithLineNumber(t *testing.T) {
	for name, in := range map[string]string{
		"not json":   "{\"id\":\"m1\",\"folder\":\"x\"}\nnot-json\n",
		"missing id": "{\"id\":\"m1\",\"folder\":\"x\"}\n{\"folder\":\"x\"}\n",
	} {
		err := ReadRecords(strings.NewReader(in), func(models.MessageRecord) error { return nil })
		var usage *apperr.UsageError
		if !errors.As(err, &usage) {
			t.Errorf("%s: want UsageError, got %v", name, err)
			continue
		}
		if !strings.Contains(usage.Message, "第 2 行") {
			t.Errorf("%s: message %q should name line 2", name, usage.Message)
		}
	}
}

func TestReadRecords_PropagatesCallbackError(t *testing.T) {
	sentinel := errors.New("stop")
	err := ReadRecords(strings.NewReader(`{"id":"m1","folder":"x"}`+"\n"), func(models.MessageRecord) error { return sentinel })
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want sentinel", err)
	}
}
