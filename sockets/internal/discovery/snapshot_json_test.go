package discovery

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func snapshotGraph(n int) Snapshot {
	p := &Process{PID: 42, Name: "server", Arguments: []string{"server", "--config", "/path with spaces"}, Parent: &ParentProcess{PID: 1, Name: "init"}, Status: map[string]string{"State": "S"}, Files: []ProcessFile{{Path: "/tmp/[red]", Kind: "file"}}}
	s := Snapshot{Namespace: "net:[1]", Warnings: []string{"coverage"}}
	for i := 0; i < n; i++ {
		socket := Socket{Protocol: "tcp", State: "ESTABLISHED", Local: fmt.Sprintf("127.0.0.1:%d", i), Inode: uint64(i + 1)}
		p.Sockets = append(p.Sockets, ProcessSocket{FDs: []int{i + 3}, Socket: socket, Resolved: true})
		socket.Owners = []Owner{{Process: p, FDs: []int{i + 3}}}
		s.Sockets = append(s.Sockets, socket)
	}
	return s
}
func TestSnapshotJSONGrowthIsLinear(t *testing.T) {
	encode := func(n int) []byte {
		t.Helper()
		data, err := json.Marshal(snapshotGraph(n))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	a, b := encode(1000), encode(2000)
	if float64(len(b))/float64(len(a)) > 2.2 || len(b) > 2<<20 {
		t.Fatalf("snapshot transport duplicates inventories: %d -> %d bytes", len(a), len(b))
	}
	if strings.Count(string(b), `"name":"server"`) != 1 {
		t.Fatal("application inventory serialized more than once")
	}
	var decoded Snapshot
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Sockets) != 2000 || len(decoded.Sockets[0].Owners[0].Process.Sockets) != 2000 {
		t.Fatal("socket inventory lost")
	}
	if decoded.Sockets[0].Owners[0].Process != decoded.Sockets[1999].Owners[0].Process {
		t.Fatal("shared process identity lost")
	}
	if decoded.Sockets[1999].Owners[0].FDs[0] != 2002 || decoded.Sockets[0].Owners[0].Process.Files[0].Path != "/tmp/[red]" {
		t.Fatal("owner or file data lost")
	}
}
func TestSnapshotReadsLegacyExpandedJSON(t *testing.T) {
	original := snapshotGraph(2)
	legacy, err := json.Marshal(snapshotFields(original))
	if err != nil {
		t.Fatal(err)
	}
	var restored Snapshot
	if err := json.Unmarshal(legacy, &restored); err != nil {
		t.Fatal(err)
	}
	p := restored.Sockets[0].Owners[0].Process
	if p.Name != "server" || p != restored.Sockets[1].Owners[0].Process || len(p.Sockets) != 2 || p.Parent.Name != "init" {
		t.Fatal("legacy snapshot lost data or sharing")
	}
}
func TestSnapshotRejectsInvalidReferences(t *testing.T) {
	for _, input := range []string{`{"schema_version":3}`, `{"schema_version":2,"sockets":[{"owners":[{"pid":42}]}]}`, `{"schema_version":2,"processes":{"42":{"pid":99}}}`} {
		s := Snapshot{Namespace: "preserved"}
		if err := json.Unmarshal([]byte(input), &s); err == nil {
			t.Fatalf("invalid snapshot accepted: %s", input)
		}
		if s.Namespace != "preserved" {
			t.Fatal("failed decode changed its destination")
		}
	}
}
