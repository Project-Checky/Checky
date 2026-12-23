package kind_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/jsonl"
	"github.com/Project-Checky/Checky/internal/kind"
)

func decodeStrict[T any](raw []byte) (any, error) {
	var out T
	err := json.Unmarshal(raw, &out, json.RejectUnknownMembers(true))
	return out, err
}

var attachments = map[string]func([]byte) (any, error){
	"api.spec":              decodeStrict[kind.SpecEndpoints],
	"api.surface":           decodeStrict[kind.APIEndpoints],
	"code.dependency_graph": decodeStrict[kind.FileGraph],
	"code.symbols":          decodeStrict[kind.SymbolTable],
	"code.test_map":         decodeStrict[kind.TestReferences],
	"git.commit":            decodeStrict[kind.CommitFiles],
	"history.churn":         decodeStrict[kind.ChurnTable],
	"history.cochange":      decodeStrict[kind.CochangeTable],
	"history.ownership":     decodeStrict[kind.OwnershipTable],
	"metric.value":          decodeStrict[kind.MetricRows],
	"repo.snapshot":         decodeStrict[kind.SnapshotFiles],
}

// Every attachment of a full run on the example repository comes back unchanged from its struct.
func TestAttachmentsSurvive(t *testing.T) {
	t.Parallel()
	type row struct {
		Kind       string         `json:"kind"`
		Attachment jsontext.Value `json:"attachment"`
	}
	rows, err := jsonl.Read[row]("testdata/attachments.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	covered := make(map[string]bool)
	for i, r := range rows {
		decode, ok := attachments[r.Kind]
		if !ok {
			t.Fatalf("no struct for the attachment of %s", r.Kind)
		}
		covered[r.Kind] = true
		value, err := decode(r.Attachment)
		if err != nil {
			t.Errorf("%s, row %d: %v", r.Kind, i, err)
			continue
		}
		if diff := cmp.Diff(string(mustCanon(t, r.Attachment)), string(mustCanon(t, value))); diff != "" {
			t.Errorf("%s, row %d:\n%s", r.Kind, i, diff)
		}
	}
	if len(covered) != len(attachments) {
		t.Errorf("the rows cover %d of %d attachments", len(covered), len(attachments))
	}
}
