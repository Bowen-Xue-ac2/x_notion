package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type uploadTransport func(*http.Request) (*http.Response, error)

func (t uploadTransport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestAttachmentWire(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"
	for _, size := range []int{9, 20<<20 + 1} {
		calls, bytes, part := 0, 0, 0
		c := New("test", uploadTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			answer := "{}"
			if r.URL.Host != "api.notion.com" || r.Header.Get("Notion-Version") == "" {
				t.Fatal("untrusted origin")
			}
			switch r.URL.Path {
			case "/v1/file_uploads":
				var data map[string]any
				if json.NewDecoder(r.Body).Decode(&data) != nil || data["filename"] != "笔记.md" || data["content_type"] != "text/markdown" {
					t.Fatal("metadata")
				}
				if size > 20<<20 && data["number_of_parts"] != float64(3) {
					t.Fatal("bad count")
				}
				answer = `{"id":"` + id + `","status":"pending"}`
			case "/v1/file_uploads/" + id + "/send":
				part++
				if e := r.ParseMultipartForm(22 << 20); e != nil {
					t.Fatal(e)
				}
				f, info, e := r.FormFile("file")
				if e != nil || info.Filename != "笔记.md" {
					t.Fatalf("file part: %v", e)
				}
				defer f.Close()
				if size > 20<<20 && r.FormValue("part_number") == "" {
					t.Fatal("missing part number")
				}
				bytes += int(info.Size)
				answer = `{"id":"` + id + `","status":"uploaded"}`
			case "/v1/file_uploads/" + id + "/complete":
				if part != 3 {
					t.Fatal("early completion")
				}
				answer = `{"id":"` + id + `","status":"uploaded"}`
			case "/v1/blocks/" + strings.ReplaceAll(id, "-", "") + "/children":
				b, _ := io.ReadAll(r.Body)
				if r.Method != "PATCH" || bytes != size || !strings.Contains(string(b), `"type":"file_upload"`) {
					t.Fatal("wrong append")
				}
				answer = `{"results":[{"type":"file","id":"demo"}]}`
			default:
				t.Fatal("unexpected endpoint")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer))}, nil
		}))
		if got, e := c.AttachDocument(context.Background(), id, "笔记.md", strings.NewReader(strings.Repeat("x", size)), int64(size)); e != nil || got != "demo" {
			t.Fatalf("receipt: %v", e)
		}
		if calls != 3 && calls != 6 {
			t.Fatal("unexpected retries")
		}
	}
	for _, bad := range []string{"../a.md", "note.cmd", "data.exe", "hidden.txt:doc", "a.bat", "a\n.md"} {
		if DocumentMIME(bad) != "" {
			t.Fatal("unexpected document")
		}
	}
}
