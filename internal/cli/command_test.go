package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
)

func TestSession(t *testing.T) {
	var out, errOut bytes.Buffer
	a := New(console.Streams{In: strings.NewReader("search release\nread 1\nedit 1 draft ready\nrefresh\nedit 1 draft ready --apply\nrefresh\nexit\n"), Out: &out, Err: &errOut})
	a.Credentials = console.Credentials{}
	if err := a.Execute(context.Background(), []string{"--demo"}); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); strings.Count(s, "Review draft") != 2 || strings.Count(s, "Review ready") != 1 || !strings.Contains(s, "Preview only") || errOut.Len() > 0 || strings.Contains(s, "\x1b") {
		t.Fatalf("session: %q / %q", s, errOut.String())
	}
}

func TestCredentialFreeHelpAndValidation(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{In: strings.NewReader(""), Out: &out, Err: &out})
	a.Credentials = console.Credentials{}
	if err := a.Execute(t.Context(), []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"edit", "no-page"}, {"search", "--limit", "0"}, {"read", "1"}, {"edit", "id", "only"}} {
		if err := a.Execute(t.Context(), args); err == nil {
			t.Fatal(args)
		}
	}
	out.Reset()
	if err := a.Execute(t.Context(), []string{"--demo", "search", "--json"}); err != nil || !json.Valid(out.Bytes()) {
		t.Fatalf("json: %s %v", out.String(), err)
	}
}

func TestEditorSavesOnExit(t *testing.T) {
	var out bytes.Buffer
	input := strings.NewReader("n\n")
	a := New(console.Streams{In: input, Out: &out, Err: &out, TTY: true})
	a.store.Dir = t.TempDir()
	a.Editor = func(body string) (string, error) { return strings.Replace(body, "draft", "new", 1), nil }
	if err := a.Execute(t.Context(), []string{"--demo", "search"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Execute(t.Context(), []string{"edit", "1"}); err != nil || !strings.Contains(out.String(), "Updated") || input.Len() != 2 {
		t.Fatal("editor should sync without another prompt", out.String(), err)
	}
	entries, err := a.store.List("notion", "")
	if err != nil || len(entries) != 1 || entries[0].State != "synced" {
		t.Fatal("missing local history")
	}
}
