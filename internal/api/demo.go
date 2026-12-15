package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const demoID = "00000000000000000000000000000001"

// Demo uses the same request and response code, but never opens a socket.
func Demo() *Client {
	return New("offline", &example{body: "# Release plan\n\n- [ ] Review draft\n- [ ] Share notes\n"})
}

type example struct{ body string }

func (e *example) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	var data any
	status := 200
	switch req.URL.Path {
	case "/v1/search":
		var in struct{ Query string }
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			return nil, err
		}
		results := []any{}
		if strings.Contains("release plan", strings.ToLower(in.Query)) {
			results = append(results, map[string]any{"id": demoID, "properties": map[string]any{"Name": map[string]any{
				"type": "title", "title": []any{map[string]string{"plain_text": "Release plan"}},
			}}})
		}
		data = map[string]any{"results": results}
	case "/v1/pages/" + demoID + "/markdown":
		if req.Method == "PATCH" {
			var in struct {
				Update struct {
					Changes []Change `json:"content_updates"`
				} `json:"update_content"`
			}
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				return nil, err
			}
			for _, change := range in.Update.Changes {
				e.body = strings.Replace(e.body, change.Old, change.New, 1)
			}
		}
		data = Page{ID: demoID, Markdown: e.body}
	default:
		status = 404
	}
	body, err := json.Marshal(data)
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, err
}
