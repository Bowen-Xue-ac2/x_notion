package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestCreatePageTimeoutNoRetry(t *testing.T) {
	calls := 0
	c := New("offline", transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != base+"/pages" {
			t.Fatal(r.Method, r.URL)
		}
		return nil, context.DeadlineExceeded
	}))
	_, err := c.CreatePage(t.Context(), demoID, "Project notes")
	if calls != 1 || err == nil || !strings.Contains(err.Error(), "before retrying") {
		t.Fatal(calls, err)
	}
}

func TestCreatePageRefreshesSearch(t *testing.T) {
	c := Demo()
	ctx := t.Context()
	before, err := c.Search(ctx, "New note", "", 10, false)
	if err != nil || len(before.Items) != 0 {
		t.Fatal(before, err)
	}
	note, err := c.CreatePage(ctx, demoID, "New note")
	if err != nil {
		t.Fatal(err)
	}
	after, err := c.Search(ctx, "New note", "", 10, false)
	if err != nil || len(after.Items) != 1 || after.Items[0].ID != note.ID || note.ParentID != demoID {
		t.Fatal(after, err)
	}
}
