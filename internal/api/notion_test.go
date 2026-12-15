package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestPageID(t *testing.T) {
	for _, raw := range []string{demoID, "00000000-0000-0000-0000-000000000001", "https://www.notion.so/team/Page-" + demoID + "?v=other#abc"} {
		id, err := PageID(raw)
		if err != nil || id != demoID {
			t.Fatalf("%s %s %v", raw, id, err)
		}
	}
	for _, raw := range []string{"bad", "../secret", "https://notion.so/no-id?token=" + demoID, demoID + "/extra"} {
		if _, err := PageID(raw); err == nil {
			t.Fatal(raw)
		}
	}
}

func TestMarkdownAndCache(t *testing.T) {
	calls := 0
	client := New("sample", transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Header.Get("Authorization") != "Bearer sample" || req.Header.Get("Notion-Version") != "2026-12-01" || req.URL.Host != "api.notion.com" || req.URL.Path != "/v1/pages/"+demoID+"/markdown" {
			t.Fatal("incorrect headers or destination")
		}
		body := "before"
		switch calls {
		case 1, 2:
			if req.Method != "GET" || req.URL.Query().Get("markdown_version") != "v2" {
				t.Fatal("read contract")
			}
		case 3:
			if req.Method != "PATCH" {
				t.Fatal("missing update")
			}
			var in struct {
				Type    string
				Version string `json:"markdown_version"`
				Update  struct {
					Changes []Change `json:"content_updates"`
				} `json:"update_content"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil || in.Version != "v2" || in.Type != "update_content" || len(in.Update.Changes) != 1 || in.Update.Changes[0] != (Change{"before", "after"}) {
				t.Fatalf("wrong update: %+v %v", in, err)
			}
			body = "after"
		case 4:
			body = "after"
		default:
			t.Fatal("unexpected request")
		}
		return reply(fmt.Sprintf(`{"id":%q,"markdown":%q}`, demoID, body)), nil
	}))
	ctx := context.Background()
	p, err := client.Read(ctx, demoID, false)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = client.Read(ctx, demoID, false)
	if calls != 1 {
		t.Fatal("cache miss")
	}
	if _, err := client.Apply(ctx, p, Change{"before", "after"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Read(ctx, demoID, false); err != nil || calls != 4 {
		t.Fatalf("cache not invalidated, calls=%d: %v", calls, err)
	}
}

func TestEditGuards(t *testing.T) {
	calls := 0
	c := New("dummy", transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		return reply(`{"id":"` + demoID + `","markdown":"different"}`), nil
	}))
	for _, p := range []Page{{ID: demoID, Markdown: "a", Truncated: true}, {ID: demoID, Markdown: "a", Unknown: []string{"x"}}, {ID: demoID, Markdown: "a <unknown>"}, {ID: demoID, Markdown: "a a"}, {ID: demoID, Markdown: "missing"}, {ID: demoID, Markdown: "a"}} {
		if _, err := c.Apply(context.Background(), p, Change{"a", "b"}); err == nil {
			t.Fatal("unsafe update accepted")
		}
	}
	if calls != 1 {
		t.Fatalf("guard triggered %d network calls", calls)
	}
	if err := (Page{Markdown: "aaa"}).Validate(Change{"aa", "x"}); err == nil {
		t.Fatal("overlapping matches")
	}
	if err := (Page{Markdown: "x"}).Validate(Change{"x", ""}); err == nil {
		t.Fatal("full erase")
	}
}

func TestEditorAnchorRoundTrip(t *testing.T) {
	for _, tc := range [][2]string{
		{"a\nb\nc\n", "a\nbeta\nc\n"}, {"a\na\na\n", "a\nX\na\n"}, {"a\n", "a\nb\n"}, {"a\nb\n", "b\n"}, {"a\nb", "x\na\nb"}, {"", "new page"}, {"标题\n🌱\n", "标题\n✓\n"},
	} {
		change, err := (Page{Markdown: tc[0]}).Difference(tc[1])
		if err != nil || strings.Replace(tc[0], change.Old, change.New, 1) != tc[1] {
			t.Fatalf("%q: %+v %v", tc, change, err)
		}
	}
}

func TestSearchCursorAndWarnings(t *testing.T) {
	count := 0
	c := New("dummy", transport(func(req *http.Request) (*http.Response, error) {
		count++
		if req.URL.Path != "/v1/search" || req.Method != "POST" {
			t.Fatal("search method")
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || payload["query"] != "计划" || payload["page_size"] != float64(2) {
			t.Fatal("search payload")
		}
		if count == 1 {
			return reply(`{"results":[],"has_more":true,"next_cursor":"p2"}`), nil
		}
		if payload["start_cursor"] != "p2" {
			t.Fatal("missing cursor")
		}
		return reply(`{"results":[{"id":"` + demoID + `","properties":{"Subject":{"type":"title","title":[{"plain_text":"周"},{"plain_text":"会"}]}}}]}`), nil
	}))
	ctx := context.Background()
	first, err := c.Search(ctx, "计划", "", 2, false)
	if err != nil || first.Next != "p2" {
		t.Fatal(err)
	}
	second, err := c.Search(ctx, "计划", first.Next, 2, false)
	if err != nil || len(second.Items) != 1 || second.Items[0].Title != "周会" {
		t.Fatal(err)
	}
	c = New("dummy", transport(func(req *http.Request) (*http.Response, error) {
		if req.Method == "PATCH" {
			return reply(`{"id":"` + demoID + `","markdown":"new","warnings":[{"code":"no_match"}]}`), nil
		}
		return reply(`{"id":"` + demoID + `","markdown":"old"}`), nil
	}))
	if _, err := c.Apply(ctx, Page{ID: demoID, Markdown: "old"}, Change{"old", "new"}); err == nil {
		t.Fatal("warning ignored")
	}
}

func BenchmarkRead(b *testing.B) {
	for _, fresh := range []bool{true, false} {
		b.Run(fmt.Sprintf("fresh=%t", fresh), func(b *testing.B) {
			c := Demo()
			for b.Loop() {
				if _, err := c.Read(b.Context(), demoID, fresh); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
