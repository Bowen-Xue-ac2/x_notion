package cli

import (
	"bytes"
	"fmt"
	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOpenBlogAndPreviousPage(t *testing.T) {
	const blog = "00000000000000000000000000000001"
	const db = "00000000000000000000000000000002"
	const source = "00000000000000000000000000000003"
	const post = "00000000000000000000000000000004"
	var buf bytes.Buffer
	a := New(console.Streams{Out: &buf, Err: &buf})
	a.loop = true
	a.client = api.New("demo", sidebarMock(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/blocks/" + blog + "/children":
			return sidebarResponse(200, fmt.Sprintf(`{"results":[{"type":"child_database","id":"%s"}]}`, db)), nil
		case "/v1/databases/" + db:
			return sidebarResponse(200, fmt.Sprintf(`{"id":"%s","data_sources":[{"id":"%s"}]}`, db, source)), nil
		case "/v1/data_sources/" + source + "/query":
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), "start_cursor") {
				return sidebarResponse(200, `{"results":[]}`), nil
			}
			return sidebarResponse(200, fmt.Sprintf(`{"results":[{"object":"page","id":"%s","properties":{"title":{"type":"title","title":[{"plain_text":"First"}]}}}],"has_more":true,"next_cursor":"more"}`, post)), nil
		case "/v1/blocks/" + post + "/children":
			return sidebarResponse(200, `{"results":[]}`), nil
		case "/v1/pages/" + post + "/markdown":
			return sidebarResponse(200, fmt.Sprintf(`{"id":"%s","markdown":"正文"}`, post)), nil
		}
		t.Fatalf("unexpected request %s", r.URL.Path)
		return nil, nil
	}))
	a.listing = &view{browse: true}
	a.recent = []api.Item{{Title: "Blog", ID: blog}}
	for _, step := range []struct{ line, want string }{{"open Blog", "First"}, {"next", "No posts"}, {"prev", "First"}, {"read 1", "正文"}, {"open 1", "正文"}, {"cd ..", "First"}} {
		buf.Reset()
		if e := a.Execute(t.Context(), strings.Fields(step.line)); e != nil || !strings.Contains(buf.String(), step.want) || strings.Contains(buf.String(), "No subnotes") {
			t.Fatalf("%s: %s %v", step.line, buf.String(), e)
		}
	}
}
