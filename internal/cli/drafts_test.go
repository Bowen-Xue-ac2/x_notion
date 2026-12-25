package cli

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"io"
	"net/http"
	"strings"
	"testing"
)

type savedPage struct {
	content   string
	patches   int
	loseReply bool
}

const checkpointPage = "11000000000000000000000000000022"

func (s *savedPage) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	if req.Method == "PATCH" {
		s.patches++
		s.content = "new text"
		if s.loseReply {
			return nil, errors.New("disconnect")
		}
	}
	body := fmt.Sprintf(`{"id":"%s","markdown":%q}`, checkpointPage, s.content)
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}
func TestInterruptedWriteHasDurableCopyAndNoDuplicate(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{In: strings.NewReader(""), Out: &out, Err: &out, TTY: true})
	a.store.Dir = t.TempDir()
	remote := &savedPage{content: "old text", loseReply: true}
	a.client = api.New("test", remote)
	a.Editor = func(string) (string, error) { return "new text", nil }
	err := a.Execute(t.Context(), []string{"edit", checkpointPage})
	if err == nil || remote.patches != 1 {
		t.Fatal("receipt should be unconfirmed", err, remote.patches)
	}
	rows, err := a.store.List("notion", a.client.SidebarKey())
	if err != nil || len(rows) != 1 || rows[0].State != "unconfirmed" {
		t.Fatal(rows, err)
	}
	id := rows[0].ID
	b := New(a.Streams)
	b.store.Dir = a.store.Dir
	b.client = api.New("test", remote)
	if err = b.Execute(t.Context(), []string{"recover", id}); err != nil || !strings.Contains(out.String(), "new text") {
		t.Fatal("cannot recover", err)
	}
	if err = b.Execute(t.Context(), []string{"recover", id, "--apply"}); err != nil || remote.patches != 1 {
		t.Fatal("duplicate", err)
	}
	remote.content = "changed elsewhere"
	if err = b.Execute(t.Context(), []string{"recover", id, "--apply"}); err == nil || remote.patches != 1 {
		t.Fatal("clobbered concurrent edit")
	}
	b.client = api.New("different", remote)
	if err = b.Execute(t.Context(), []string{"recover", id, "--apply"}); err == nil {
		t.Fatal("wrong user")
	}
}
func TestLocalOrInvalidDraftRetained(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{In: strings.NewReader(""), Out: &out, Err: &out, TTY: true})
	a.store.Dir = t.TempDir()
	remote := &savedPage{content: "old text"}
	a.client = api.New("test", remote)
	a.Editor = func(string) (string, error) { return "new text", nil }
	if err := a.Execute(t.Context(), []string{"edit", checkpointPage, "--local"}); err != nil {
		t.Fatal(err)
	}
	a.Editor = func(string) (string, error) { return "", nil }
	if err := a.Execute(t.Context(), []string{"edit", checkpointPage}); err == nil {
		t.Fatal("should not erase page")
	}
	rows, err := a.store.List("notion", a.client.SidebarKey())
	if err != nil || len(rows) != 2 || remote.patches != 0 {
		t.Fatal(rows, err)
	}
}
