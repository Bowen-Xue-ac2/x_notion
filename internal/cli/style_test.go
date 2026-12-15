package cli

import (
	"bytes"
	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"regexp"
	"strings"
	"testing"
)

func TestColorfulPagesKeepSource(t *testing.T) {
	var out bytes.Buffer
	a := New(console.Streams{Out: &out, TTY: true, Color: true, TrueColor: true})
	raw := "# 标题\n## Team\n- [x] Done\n- [ ] Todo\n> @person **bold** [link](url)\n\x60code\x60\n~~~go\n# raw\n~~~\n"
	display := a.markdown(raw)
	if regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(display, "") != raw {
		t.Fatal("text changed")
	}
	for _, rgb := range []string{"78;201;176", "198;160;255", "156;220;254", "255;213;128"} {
		if !strings.Contains(display, rgb) {
			t.Error(rgb)
		}
	}
	a.demo = true
	a.renderList(view{browse: true}, []api.Item{{Title: "Example"}})
	if !strings.Contains(out.String(), "Favorites") || !strings.Contains(out.String(), "Example") {
		t.Fatal(out.String())
	}
	a.Color = false
	if a.markdown(raw) != raw {
		t.Fatal("plain output changed")
	}
}
