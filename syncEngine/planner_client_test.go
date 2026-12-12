package syncEngine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPlannerRequest(t *testing.T) {
	empty := map[string]FileEntry{}
	request := ThreeWayRequest{Local: empty, Remote: empty}
	if _, err := request.encode(); err == nil {
		t.Fatal("missing base was treated as an empty workspace")
	}
	request.Base = empty
	data, err := request.encode()
	if err != nil || string(data) != `{"version":1,"files":[]}` {
		t.Fatalf("empty workspace: %s %v", data, err)
	}
	for _, path := range []string{"", ".", "../a", "/a", "C:/file", `a\b`, "bad\x00name"} {
		request.Local = map[string]FileEntry{path: {}}
		if _, err := request.encode(); err == nil {
			t.Errorf("accepted invalid path %q", path)
		}
	}
}

func TestPlannerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := BuildSyncPlanCPP(ctx, filepath.Join(t.TempDir(), "sync-core"), ThreeWayRequest{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestPlannerInvalidResponse(t *testing.T) {
	request := ThreeWayRequest{Local: map[string]FileEntry{"a": {}}}
	for _, data := range []string{
		`{`,
		`{"version":1}`,
		`{"version":2,"operations":[],"conflicts":[]}`,
		`{"version":1,"operations":[{"action":"upload","path":"../a"}],"conflicts":[]}`,
		`{"version":1,"operations":[{"action":"unknown","path":"a"}],"conflicts":[]}`,
		`{"version":1,"operations":[{"action":"delete_local","path":"a"}],"conflicts":[]}`,
		`{"version":1,"operations":[{"action":"download","path":"a"}],"conflicts":[]}`,
		`{"version":1,"operations":[{"action":"upload","path":"a"},{"action":"upload","path":"a"}],"conflicts":[]}`,
		`{"version":1,"operations":[{"action":"upload","path":"a"}],"conflicts":[{"path":"a","kind":"both_created"}]}`,
	} {
		if _, err := request.decodePlan([]byte(data)); err == nil {
			t.Errorf("accepted invalid plan %s", data)
		}
	}
}

func TestPlannerProcess(t *testing.T) {
	exe := os.Getenv("SYNC_CORE_EXE")
	if exe == "" {
		t.Skip("set SYNC_CORE_EXE to the absolute path of sync-core or run CTest")
	}
	a := FileEntry{ContentHash: [32]byte{1}}
	b := FileEntry{ContentHash: [32]byte{2}}
	c := FileEntry{ContentHash: [32]byte{3}}
	request := ThreeWayRequest{
		Base:   map[string]FileEntry{"a": a, "b": a, "c": a, "d": a, "same": a},
		Local:  map[string]FileEntry{"a": b, "b": a, "d": a, "same": a, "отчёты/май 1.txt": {}},
		Remote: map[string]FileEntry{"a": a, "b": c, "c": a, "same": a, "new": c},
	}
	plan, err := BuildSyncPlanCPP(t.Context(), exe, request)
	want := []PlannedChange{
		{"a", Upload}, {"b", Download}, {"c", DeleteRemote}, {"d", DeleteLocal},
		{"new", Download}, {"отчёты/май 1.txt", Upload},
	}
	if err != nil || len(plan.Conflicts) > 0 || !slices.Equal(plan.Operations, want) {
		t.Fatalf("independent changes: %+v, %v", plan, err)
	}
	request.Remote["a"] = c
	plan, err = BuildSyncPlanCPP(t.Context(), exe, request)
	if err != nil || len(plan.Operations) > 0 || !slices.Equal(plan.Conflicts, []PlanConflict{{"a", "both_modified"}}) {
		t.Fatalf("conflicting changes: %+v, %v", plan, err)
	}

	file := `{"path":"a","base":null,"local":null,"remote":null}`
	for _, input := range []string{
		`{"version":1,"files":[` + file + `,` + file + `]}`,
		`{"version":1,"files":[{"path":"a","base":"invalid","local":null,"remote":null}]}`,
		`{"version":1,"files":[{"path":"a","local":null,"remote":null}]}`,
		`{"version":1,"files":[]} trailing`,
	} {
		cmd := exec.CommandContext(t.Context(), exe)
		cmd.Stdin = strings.NewReader(input)
		if out, err := cmd.Output(); err == nil || len(out) != 0 {
			t.Errorf("invalid input %s produced %s, error %v", input, out, err)
		}
	}
}

// Измеряет весь вызов Go → C++ → Go без чтения файлов с диска.
func BenchmarkPlannerProcess(b *testing.B) {
	exe := os.Getenv("SYNC_CORE_EXE")
	if exe == "" {
		b.Skip("set SYNC_CORE_EXE to the absolute path of sync-core")
	}
	for _, n := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			entries := make(map[string]FileEntry, n)
			for i := 0; i < n; i++ {
				path := fmt.Sprintf("projects/2026/docs/section-%03d/file-%06d.txt", i%1000, i)
				entries[path] = FileEntry{RelPath: path, ContentHash: [32]byte{byte(i)}}
			}
			request := ThreeWayRequest{Base: entries, Local: entries, Remote: entries}
			for b.Loop() {
				plan, err := BuildSyncPlanCPP(b.Context(), exe, request)
				if err != nil || len(plan.Operations)+len(plan.Conflicts) != 0 {
					b.Fatalf("expected empty plan, got %+v, %v", plan, err)
				}
			}
		})
	}
}
