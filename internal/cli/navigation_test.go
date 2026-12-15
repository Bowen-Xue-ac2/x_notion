package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
)

func TestLibraryWalkAndRead(t *testing.T) {
	var out bytes.Buffer
	lines := []string{"ls", "cd 1", "pwd", "1", "cat", "cd 1", "pwd", "..", "cd -", "pwd", "/", "pwd", "cd 1/2", "pwd", "cd /Release plan/Launch notes", "pwd", "exit"}
	a := New(console.Streams{In: strings.NewReader(strings.Join(lines, "\n")), Out: &out, Err: &out})
	a.Credentials = console.Credentials{}
	if err := a.Execute(t.Context(), []string{"--demo"}); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "Design review on Tuesday.") != 2 || strings.Count(out.String(), "\n/Release plan/Launch notes/Checklist\n") != 2 || !strings.Contains(out.String(), "\n/Release plan/Decisions\n") || a.pwd() != "/Release plan/Launch notes" {
		t.Fatal(out.String())
	}
}

func TestNavigationFailureAndSelection(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{Out: &out, Err: &out})
	a.demo = true
	a.loop = true
	if err := a.Execute(t.Context(), []string{"cd", "1"}); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"1/999", "/1/2/999", "11111111111111111111111111111111"} {
		if err := a.Execute(t.Context(), []string{"cd", target}); err == nil || a.pwd() != "/Release plan" || len(a.recent) != 2 || a.recent[0].Title != "Launch notes" {
			t.Fatalf("failed cd changed state: %s", target)
		}
	}
	if err := a.Execute(t.Context(), []string{"search", "checklist"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Execute(t.Context(), []string{"cd", "1"}); err != nil || a.pwd() != "/Checklist" {
		t.Fatal(err, a.pwd())
	}
	a.recent = []api.Item{{Title: "Twin"}, {Title: "Twin"}, {Title: "Container", Container: true}}
	if _, err := a.pick("twin"); err == nil {
		t.Fatal("ambiguous title accepted")
	}
	if _, err := a.resolve("3"); err == nil || !strings.Contains(err.Error(), "group") {
		t.Fatal("group treated as a note")
	}
}

func TestEditCurrentNote(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{Out: &out, Err: &out, TTY: true, In: strings.NewReader("y\n")})
	a.demo = true
	a.loop = true
	a.Editor = func(s string) (string, error) { return strings.Replace(s, "Tuesday", "Thursday", 1), nil }
	for _, args := range [][]string{{"cd", "1/1"}, {"edit"}, {"cat"}} {
		if err := a.Execute(t.Context(), args); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(out.String(), "Updated") || !strings.HasSuffix(out.String(), "Design review on Thursday.\n") {
		t.Fatal(out.String())
	}
}
