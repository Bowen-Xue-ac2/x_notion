package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

const dbID = "000000000000000000000000000000ab"
const srcID = "000000000000000000000000000000cd"

func TestDatabaseLevel(t *testing.T) {
	calls := 0
	c := New("demo", transport(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Path {
		case "/v1/blocks/" + demoID + "/children":
			return reply(fmt.Sprintf(`{"results":[{"type":"paragraph"},{"type":"child_database","id":"%s","child_database":{"title":"Archive"}}]}`, dbID)), nil
		case "/v1/databases/" + dbID:
			return reply(fmt.Sprintf(`{"id":"%s","data_sources":[{"id":"%s","name":"All"}]}`, dbID, srcID)), nil
		case "/v1/data_sources/" + srcID + "/query":
			var q struct {
				Sorts  []struct{ Timestamp, Direction string }
				Cursor string `json:"start_cursor"`
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Sorts) != 1 || q.Sorts[0].Timestamp != "created_time" || q.Sorts[0].Direction != "descending" {
				t.Fatal("incorrect post query")
			}
			if q.Cursor != "" {
				if q.Cursor != "a+/=" {
					t.Fatal("lost opaque cursor")
				}
				return reply(`{"results":[]}`), nil
			}
			return reply(fmt.Sprintf(`{"has_more":true,"next_cursor":"a+/=","results":[{"object":"page","id":"%s","parent":{"data_source_id":"%s"},"created_time":"2025-04-01T06:04:02Z","properties":{"标题":{"type":"title","title":[{"plain_text":"测"},{"plain_text":"试"}]}}},{"object":"page","archived":true},{"object":"page","in_trash":true},{"object":"page","id":"00000000000000000000000000000004"}]}`, demoID, srcID)), nil
		}
		t.Fatal("unexpected endpoint")
		return nil, nil
	}))
	parent := Item{ID: demoID}
	p, e := c.Level(t.Context(), parent, "", false)
	if e != nil || !p.Posts || len(p.Items) != 2 || p.Items[0].Title != "测试" || p.Items[0].Created == "" || p.Items[1].Title != "" || p.Next == "" {
		t.Fatalf("rows %+v %v", p, e)
	}
	last, e := c.Level(t.Context(), parent, p.Next, false)
	if e != nil || !last.Posts || len(last.Items) != 0 || last.Next != "" || calls != 4 {
		t.Fatalf("next %+v %d %v", last, calls, e)
	}
}

func TestMixedChildrenAndSourceSelection(t *testing.T) {
	c := New("demo", transport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/blocks/" + demoID + "/children":
			return reply(fmt.Sprintf(`{"results":[{"type":"child_database","id":"%s","child_database":{"title":"Books"}},{"type":"child_page","id":"%s"}]}`, dbID, srcID)), nil
		case "/v1/databases/" + dbID:
			return reply(fmt.Sprintf(`{"id":"%s","data_sources":[{"id":"%s","name":"A"},{"id":"%s","name":"B"}]}`, dbID, srcID, demoID)), nil
		case "/v1/data_sources/" + srcID + "/query":
			return reply(fmt.Sprintf(`{"results":[{"object":"page","id":"%s","parent":{"data_source_id":"%s"}}]}`, demoID, dbID)), nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	}))
	r, e := c.Level(t.Context(), Item{ID: demoID}, "", false)
	if e != nil || len(r.Items) != 2 || !r.Items[0].Container || r.Items[0].Kind != "database" || r.Items[0].Title != "Books" || r.Items[1].Container {
		t.Fatal(r, e)
	}
	sources, e := c.Level(t.Context(), r.Items[0], "", false)
	if e != nil || len(sources.Items) != 2 || !sources.Items[0].Container || sources.Items[0].Kind != "source" {
		t.Fatal(sources, e)
	}
	if _, e := c.Level(t.Context(), sources.Items[0], "", false); e == nil {
		t.Fatal("accepted post from another source")
	}
}
