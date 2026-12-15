package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLiveSidebarOrderAndIsolation(t *testing.T) {
	const result = `{"results":[{"title":"Z","url":"https://www.notion.so/Plan-00000000000000000000000000000002"},{"id":"00000000000000000000000000000001","title":"A"}],"nextCursor":"again"}`
	calls := 0
	c := New("rest", transport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if r.URL.String() != "https://mcp.notion.com/mcp" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer sidebar" || r.Header.Get("Mcp-Name") != "notion-list-pages" || !strings.Contains(string(body), `"source":"favorites"`) {
			t.Fatal("wrong sidebar request")
		}
		if calls == 1 {
			return reply(fmt.Sprintf(`{"id":1,"result":{"structuredContent":%s}}`, result)), nil
		}
		res := reply("data: {\"id\":1,\"result\":{\"content\":[{\"type\":\"text\",\"text\":" + fmt.Sprintf("%q", result) + "}]}}\n\n")
		res.Header.Set("Content-Type", "text/event-stream")
		return res, nil
	}))
	for _, fresh := range []bool{false, false, true} {
		p, err := c.LiveFavorites(t.Context(), "sidebar", "", fresh)
		if err != nil || len(p.Items) != 2 || p.Items[0].Title != "Z" || p.Items[1].Title != "A" || p.Next != "again" {
			t.Fatal(p, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	if _, err := c.LiveFavorites(t.Context(), "sidebar", "again", false); err == nil {
		t.Fatal("accepted repeated cursor")
	}
}
