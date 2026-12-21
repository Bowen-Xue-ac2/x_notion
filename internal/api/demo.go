package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const demoID = "00000000000000000000000000000001"

// Demo uses the same request and response code, but never opens a socket.
func Demo() *Client {
	return New("offline", &example{pages: []sample{
		{demoID, "", "Release plan", "# Release plan\n\n- [ ] Review draft\n- [ ] Share notes\n"},
		{"00000000000000000000000000000002", demoID, "Launch notes", "# Launch notes\n\nDesign review on Tuesday.\n"},
		{"00000000000000000000000000000003", "00000000000000000000000000000002", "Checklist", "# Checklist\n\n- [ ] Check links\n"},
		{"00000000000000000000000000000004", demoID, "Decisions", "# Decisions\n\nKeep a changelog.\n"},
		{"00000000000000000000000000000005", "", "Field notes", "# Field notes\n\nFirst observations.\n"},
	}})
}

type sample struct{ id, parent, title, body string }
type example struct{ pages []sample }

func (e *example) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	var data any
	status := 200
	path := req.URL.Path
	switch {
	case path == "/v1/pages" && req.Method == "POST":
		var in struct {
			Parent struct {
				ID string `json:"page_id"`
			}
			Properties struct {
				Title struct {
					Title []struct{ Text struct{ Content string } }
				}
			}
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			return nil, err
		}
		status = 404
		for _, p := range e.pages {
			if p.id == in.Parent.ID && len(in.Properties.Title.Title) == 1 {
				id := fmt.Sprintf("%032x", len(e.pages)+1)
				e.pages = append(e.pages, sample{id, p.id, in.Properties.Title.Title[0].Text.Content, ""})
				data = map[string]any{"id": id, "parent": in.Parent}
				status = 200
				break
			}
		}
	case path == "/v1/search":
		var in struct{ Query string }
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			return nil, err
		}
		results := []any{}
		for _, p := range e.pages {
			if strings.Contains(strings.ToLower(p.title), strings.ToLower(in.Query)) {
				results = append(results, map[string]any{"id": p.id, "parent": map[string]string{"page_id": p.parent}, "properties": map[string]any{"Name": map[string]any{
					"type": "title", "title": []any{map[string]string{"plain_text": p.title}},
				}}})
			}
		}
		data = map[string]any{"results": results}
	case strings.HasSuffix(path, "/children"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/blocks/"), "/children")
		results := []any{}
		status = 404
		for _, p := range e.pages {
			if p.id == id {
				status = 200
			}
			if p.parent == id {
				results = append(results, map[string]any{"id": p.id, "type": "child_page", "child_page": map[string]string{"title": p.title}})
			}
		}
		data = map[string]any{"results": results}
	default:
		status = 404
		for i := range e.pages {
			p := &e.pages[i]
			if path != "/v1/pages/"+p.id+"/markdown" {
				continue
			}
			status = 200
			if req.Method == "PATCH" {
				var in struct {
					Insert struct{ Content string } `json:"insert_content"`
					Update struct {
						Changes []Change `json:"content_updates"`
					} `json:"update_content"`
				}
				if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
					return nil, err
				}
				p.body = in.Insert.Content + p.body
				for _, change := range in.Update.Changes {
					p.body = strings.Replace(p.body, change.Old, change.New, 1)
				}
			}
			data = Page{ID: p.id, Markdown: p.body}
			break
		}
	}
	body, err := json.Marshal(data)
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, err
}
