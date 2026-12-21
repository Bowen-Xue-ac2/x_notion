package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
)

func TestMkdirAndEditEmptyNote(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{Out: &out, Err: &out, TTY: true})
	a.demo, a.loop = true, true
	a.Editor = func(body string) (string, error) {
		if body != "" {
			t.Fatalf("expected blank page, got %q", body)
		}
		return "first line\n", nil
	}
	for _, args := range [][]string{{"ls"}, {"cd", "1"}, {"mkdir", "项目", "计划"}, {"cd", "3"}, {"edit", ".", "--apply"}, {"cat"}, {"cd", ".."}, {"ls"}, {"cd", "项目 计划"}} {
		if err := a.Execute(t.Context(), args); err != nil {
			t.Fatal(args, err, out.String())
		}
	}
	if a.pwd() != "/Release plan/项目 计划" || !strings.Contains(out.String(), "first line") {
		t.Fatal(out.String())
	}
}

func TestMkdirPreviewAndBadParents(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{Out: &out, Err: &out})
	id := strings.Repeat("1", 32)
	if err := a.Execute(t.Context(), []string{"mkdir", "--parent", id, "title", "--json"}); err != nil || !strings.Contains(out.String(), `"preview":true`) || a.client != nil {
		t.Fatal(err, out.String())
	}
	a.recent = []api.Item{{ID: id, Container: true}}
	for _, args := range [][]string{{"mkdir", "title"}, {"mkdir", "--parent", "1", "title"}, {"mkdir", "--parent", id, "  "}, {"mkdir", "--parent", id, "a\nb"}} {
		if err := a.Execute(t.Context(), args); err == nil || a.client != nil {
			t.Fatal(args)
		}
	}
}
