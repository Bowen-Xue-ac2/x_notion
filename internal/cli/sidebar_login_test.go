package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
)

func TestSidebarCallbackSingleUse(t *testing.T) {
	auth := api.NewSidebarAuthorization("example")
	out := make(chan sidebarReply, 2)
	handler := sidebarHandler(auth, out)
	for _, tc := range []struct {
		link string
		code int
	}{
		{api.SidebarCallback + "?state=bad&code=a", 400},
		{api.SidebarCallback + "?state=" + auth.State + "&state=bad&code=b", 400},
		{strings.Replace(api.SidebarCallback, "127.0.0.1", "localhost", 1) + "?state=" + auth.State + "&code=c", 404},
		{api.SidebarCallback + "?state=" + auth.State + "&code=accepted", 200},
		{api.SidebarCallback + "?state=" + auth.State + "&code=ignored", 200},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", tc.link, nil))
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "accepted") {
			t.Fatal("unsafe callback")
		}
	}
	if len(out) != 1 || (<-out).code != "accepted" {
		t.Fatal("unexpected OAuth result")
	}
}

type sidebarMock func(*http.Request) (*http.Response, error)

func (f sidebarMock) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func sidebarResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}
func sidebarApp(t *testing.T, transport sidebarMock) (*App, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	a := New(console.Streams{In: strings.NewReader(""), Out: &buf, Err: &buf})
	a.Transport = transport
	a.FavoritesDir = t.TempDir()
	data := map[string]string{}
	a.Credentials = console.Credentials{
		Env: func(k string) string {
			if k == variable {
				return "demo-rest"
			}
			return ""
		},
		Get: func(s, k string) (string, error) { return data[s+"/"+k], nil },
		Set: func(s, k, v string) error { data[s+"/"+k] = v; return nil },
	}
	c, err := a.service()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.saveSidebar(c.SidebarKey(), api.SidebarAuth{Client: "public", Access: "first", Refresh: "initial"}); err != nil {
		t.Fatal(err)
	}
	return a, &buf
}
func sidebarPage(title, cursor string) *http.Response {
	return sidebarResponse(200, fmt.Sprintf(`{"id":1,"result":{"structuredContent":{"results":[{"title":%q,"id":"%032d"}],"nextCursor":%q}}}`, title, len(cursor)+1, cursor))
}
func TestSidebarLiveRotationOrderAndFallback(t *testing.T) {
	grants, requests := 0, 0
	outage := false
	a, buf := sidebarApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "mcp.notion.com" {
			t.Fatal("wrong API")
		}
		if r.URL.Path == "/token" {
			grants++
			return sidebarResponse(200, `{"access_token":"second","refresh_token":"rotated"}`), nil
		}
		switch r.Header.Get("Authorization") {
		case "Bearer first":
			return sidebarResponse(401, ""), nil
		case "Bearer second":
		default:
			t.Fatal("unexpected token")
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"cursor":"more"`) {
			if outage {
				return nil, errors.New("offline")
			}
			return sidebarPage("tail", ""), nil
		}
		requests++
		return sidebarPage(fmt.Sprintf("item-%d", requests), "more"), nil
	})
	for i, cmd := range []string{"lib", "fav", "ls", "refresh"} {
		buf.Reset()
		if err := a.Execute(t.Context(), []string{cmd}); err != nil {
			t.Fatal(err)
		}
		if !a.sidebarLive || len(a.recent) != 2 || a.recent[0].Title != fmt.Sprintf("item-%d", i+1) || a.recent[1].Title != "tail" || !strings.Contains(buf.String(), "live") {
			t.Fatal("stale sidebar", buf.String())
		}
	}
	s, err := a.getSidebar(a.client.SidebarKey())
	if err != nil || s.Refresh != "rotated" || grants != 1 {
		t.Fatal("rotation was not persisted")
	}
	outage = true
	buf.Reset()
	if err := a.Execute(t.Context(), []string{"lib"}); err != nil || a.sidebarLive || !strings.Contains(buf.String(), "local snapshot") || a.recent[0].Title != "item-4" {
		t.Fatal("partial list replaced offline snapshot", err)
	}
	if err := a.Execute(t.Context(), []string{"refresh"}); err == nil {
		t.Fatal("explicit refresh hid an outage")
	}
}
func TestSidebarWatchChangesOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	calls := 0
	a, buf := sidebarApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if calls >= 4 {
			cancel()
		}
		if calls > 2 {
			return sidebarPage("changed", ""), nil
		}
		return sidebarPage("original", ""), nil
	})
	if err := a.watchFavorites(ctx, options{json: true}, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if calls != 4 || strings.Count(buf.String(), "original") != 1 || strings.Count(buf.String(), "changed") != 1 {
		t.Fatal("watch did not detect exactly one change", calls)
	}
}
func TestSidebarNoSilentEmptyOnError(t *testing.T) {
	a, _ := sidebarApp(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })
	if err := a.Execute(t.Context(), []string{"lib"}); err == nil {
		t.Fatal("missing snapshot reported as empty workspace")
	}
}
