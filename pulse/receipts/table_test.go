package receipts

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"
)

func TestPortableTable(t *testing.T) {
	var table struct {
		ABI    string
		Hash   string `json:"source_sha256"`
		Tables []struct {
			Name string
			Rows []string
		}
	}
	f, err := os.ReadFile("../receipts.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(f)) != SourceSHA256 {
		t.Fatal("stale receipts", err)
	}
	b, err := os.ReadFile("table.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &table); err != nil {
		t.Fatal(err)
	}
	if table.Hash != SourceSHA256 || table.ABI != "fari.table/1" || len(table.Tables) != 2 {
		t.Fatal("stale table")
	}
	wake, reply := table.Tables[0], table.Tables[1]
	if wake.Name != "wake_action" || reply.Name != "accept_reply" || len(wake.Rows) != 4 || len(reply.Rows) != 8 {
		t.Fatal("wrong ABI")
	}
	for i, row := range wake.Rows {
		v, err := WakeAction(i&2 != 0, i&1 != 0)
		if err != nil || row != [4]string{"", "Latch", "Advance", "Coalesce"}[v] {
			t.Fatal(i, row, err)
		}
	}
	for i, row := range reply.Rows {
		ok, err := AcceptReply(i&4 != 0, i&2 != 0, i&1 != 0)
		if err != nil || ok != (i == 7) || strconv.FormatBool(ok) != row {
			t.Fatal(i, row, err)
		}
	}
}
