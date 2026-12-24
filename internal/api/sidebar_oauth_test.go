package api

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSidebarPKCEAndRefresh(t *testing.T) {
	const space = "00000000000000000000000000000001"
	var a Authorization
	c := New("test-rest", transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == base+"/users/me" {
			if r.Header.Get("Authorization") != "Bearer test-rest" {
				t.Fatal("missing REST header")
			}
			return reply(`{"bot":{"workspace_id":"00000000-0000-0000-0000-000000000001"}}`), nil
		}
		if r.URL.Host != "mcp.notion.com" || r.Method != "POST" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected oauth request")
		}
		if r.URL.Path == "/register" {
			return reply(`{"client_id":"example","token_endpoint_auth_method":"none"}`), nil
		}
		if r.URL.Path != "/token" || r.ParseForm() != nil || r.PostForm.Get("client_id") != "example" || r.PostForm.Get("resource") != sidebarEndpoint {
			t.Fatal("bad token request")
		}
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			if r.PostForm.Get("code_verifier") != a.Verifier || r.PostForm.Get("code") != "fake" || r.PostForm.Get("redirect_uri") != SidebarCallback {
				t.Fatal("incorrect exchange")
			}
			return reply(`{"access_token":"temporary","refresh_token":"rotating","expires_in":3600,"workspace_id":"00000000000000000000000000000001"}`), nil
		case "refresh_token":
			if r.PostForm.Get("refresh_token") != "rotating" {
				t.Fatal("incorrect refresh")
			}
			return reply(`{"access_token":"replacement","refresh_token":"rotated","expires_in":3600}`), nil
		}
		t.Fatal("unexpected grant")
		return nil, nil
	}))
	workspace, err := c.RESTWorkspace(t.Context())
	if err != nil || workspace != space {
		t.Fatal("workspace lookup", err)
	}
	client, err := c.RegisterSidebar(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a = NewSidebarAuthorization(client)
	u, _ := url.Parse(a.URL)
	q := u.Query()
	sum := sha256.Sum256([]byte(a.Verifier))
	if u.Host != "mcp.notion.com" || q.Get("code_challenge_method") != "S256" || q.Get("state") != a.State || a.State == NewSidebarAuthorization(client).State || q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) || strings.Contains(a.URL, a.Verifier) {
		t.Fatal("bad PKCE parameters")
	}
	s, err := c.ExchangeSidebar(t.Context(), a, "fake", space)
	if err != nil || s.Access != "temporary" || s.Expires <= time.Now().Unix() {
		t.Fatal("exchange", err)
	}
	n, err := c.RefreshSidebar(t.Context(), s)
	if err != nil || n.Access != "replacement" || n.Refresh != "rotated" || n.Workspace != space {
		t.Fatal("refresh", err)
	}
	if _, err = c.ExchangeSidebar(t.Context(), a, "fake", strings.Repeat("2", 32)); err == nil {
		t.Fatal("workspace mismatch accepted")
	}
}

func TestSidebarAuthErrorsDoNotEchoResponse(t *testing.T) {
	c := New("test-rest", transport(func(r *http.Request) (*http.Response, error) {
		res := reply("private server error")
		res.StatusCode = 401
		return res, nil
	}))
	_, err := c.LiveFavorites(t.Context(), "demo", "")
	if !errors.Is(err, ErrSidebarAuth) {
		t.Fatal("unexpected list error")
	}
	_, err = c.RefreshSidebar(t.Context(), SidebarAuth{Client: "test", Refresh: "demo"})
	if !errors.Is(err, ErrSidebarAuth) || strings.Contains(err.Error(), "private") {
		t.Fatal("unexpected refresh error")
	}
}
