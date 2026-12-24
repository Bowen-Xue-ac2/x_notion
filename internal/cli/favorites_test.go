package cli

import (
	"bytes"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"strings"
	"testing"
)

func TestSavedFavorites(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	const data = `{"results":[{"id":"00000000000000000000000000000002","title":"Zed"},{"id":"00000000000000000000000000000001","title":"Ada"}]}`
	run := func(token, input string, args ...string) string {
		out.Reset()
		a := New(console.Streams{In: strings.NewReader(input), Out: &out, Err: &out})
		a.FavoritesDir = dir
		a.Credentials.Get = nil
		a.Credentials.Env = func(key string) string {
			if key == variable {
				return token
			}
			return ""
		}
		if err := a.Execute(t.Context(), args); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	run("first", data, "import-favorites")
	for _, op := range []string{"home", "ls", "fav", "library", "lib"} {
		got := run("first", "", op)
		if !strings.Contains(got, "★ Favorites") || strings.Index(got, "Zed") < 0 || strings.Index(got, "Zed") > strings.Index(got, "Ada") {
			t.Fatal(got)
		}
	}
	if got := run("second", "", "library", "--json"); !strings.Contains(got, `"results":[]`) {
		t.Fatal(got)
	}
}
