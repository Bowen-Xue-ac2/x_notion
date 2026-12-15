package api

import (
	"fmt"
	"net/http"
	"testing"
)

func TestSharedLibraryAndChildPagination(t *testing.T) {
	calls := 0
	const sub = "00000000000000000000000000000002"
	const entry = "00000000000000000000000000000003"
	c := New("dummy", transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path == "/v1/search" {
			return reply(fmt.Sprintf(`{"results":[{"id":"%s","parent":{"type":"workspace","workspace":true}},{"id":"%s","parent":{"page_id":"00000000-0000-0000-0000-000000000001"}},{"id":"%s","parent":{"page_id":"00000000000000000000000000000004"}}],"has_more":true,"next_cursor":"library2"}`, demoID, sub, entry)), nil
		}
		q := r.URL.Query()
		if r.URL.Path != "/v1/blocks/"+demoID+"/children" || r.Method != "GET" || q.Get("page_size") != "100" || r.Header.Get("Notion-Version") != "2026-12-01" {
			t.Fatal("bad child request")
		}
		if q.Get("start_cursor") == "" {
			return reply(`{"results":[{"type":"paragraph"},{"type":"child_database","has_children":true},{"type":"child_page","archived":true}],"has_more":true,"next_cursor":"next+/="}`), nil
		}
		if q.Get("start_cursor") != "next+/=" {
			t.Fatal("cursor changed")
		}
		return reply(fmt.Sprintf(`{"results":[{"id":"%s","type":"child_page","child_page":{"title":"子页"}},{"id":"%s","type":"toggle","has_children":true,"toggle":{"rich_text":[{"plain_text":"Projects"}]}}]}`, sub, entry)), nil
	}))
	roots, err := c.Library(t.Context(), "", false)
	if err != nil || len(roots.Items) != 2 || roots.Items[1].ID != entry || roots.Next != "library2" || calls != 1 {
		t.Fatalf("%+v %v calls=%d", roots, err, calls)
	}
	all, err := c.Search(t.Context(), "", "", 100, false)
	if err != nil || len(all.Items) != 3 || calls != 1 {
		t.Fatal("library changed cached search")
	}
	p, err := c.Children(t.Context(), demoID, "", false)
	if err != nil || len(p.Items) != 0 || p.Next == "" {
		t.Fatal("lost empty page cursor")
	}
	for _, fresh := range []bool{false, false, true} {
		next, err := c.Children(t.Context(), demoID, p.Next, fresh)
		if err != nil || len(next.Items) != 2 || next.Items[0].Title != "子页" || next.Items[1].Title != "Projects" || !next.Items[1].Container {
			t.Fatalf("%+v %v", next, err)
		}
	}
	if calls != 4 {
		t.Fatalf("expected 4 calls, got %d", calls)
	}
	if _, err := c.Children(t.Context(), "../api", "", false); err == nil || calls != 4 {
		t.Fatal("invalid page requested")
	}
}
