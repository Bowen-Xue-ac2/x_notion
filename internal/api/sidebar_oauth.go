package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The personal sidebar uses a public OAuth client with PKCE. Pin the issuer
// and resource. REST credentials are used only on the REST identity call.
const (
	notionIssuer    = "https://mcp.notion.com"
	sidebarEndpoint = notionIssuer + "/mcp"
	SidebarCallback = "http://127.0.0.1:39767/notion/callback"
)

var ErrSidebarAuth = errors.New("Notion authorization expired, run x_notion login-favorites")

type SidebarAuth struct {
	Client    string
	Access    string
	Refresh   string
	Workspace string
	Expires   int64
}
type Authorization struct {
	Client, State, Verifier, URL string
}

func (c *Client) RESTWorkspace(ctx context.Context) (string, error) {
	var me struct {
		Bot struct {
			Workspace string `json:"workspace_id"`
		}
	}
	if err := c.request(ctx, "GET", base+"/users/me", nil, &me); err != nil {
		return "", err
	}
	if me.Bot.Workspace == "" {
		return "", nil
	}
	return PageID(me.Bot.Workspace)
}
func (c *Client) oauthPost(ctx context.Context, path, mime string, data []byte, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, notionIssuer+path, bytes.NewReader(data))
	if err != nil {
		return errors.New("could not construct Notion OAuth request")
	}
	req.Header.Set("Content-Type", mime)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("could not reach Notion OAuth")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if path == "/token" && (resp.StatusCode == 400 || resp.StatusCode == 401) {
			return ErrSidebarAuth
		}
		return fmt.Errorf("Notion OAuth %s returned HTTP %d", path, resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<18)).Decode(dst) != nil {
		return errors.New("invalid Notion OAuth response")
	}
	return nil
}

func (c *Client) RegisterSidebar(ctx context.Context) (string, error) {
	payload, _ := json.Marshal(map[string]any{"client_name": "x_notion", "redirect_uris": []string{SidebarCallback}, "response_types": []string{"code"}, "grant_types": []string{"authorization_code", "refresh_token"}, "token_endpoint_auth_method": "none"})
	var result struct {
		Client string `json:"client_id"`
		Auth   string `json:"token_endpoint_auth_method"`
	}
	if err := c.oauthPost(ctx, "/register", "application/json", payload, &result); err != nil {
		return "", err
	}
	if result.Client == "" || (result.Auth != "" && result.Auth != "none") {
		return "", errors.New("Notion did not register a public client")
	}
	return result.Client, nil
}
func NewSidebarAuthorization(client string) Authorization {
	newNonce := func() string { var b [32]byte; rand.Read(b[:]); return base64.RawURLEncoding.EncodeToString(b[:]) }
	a := Authorization{Client: client, State: newNonce(), Verifier: newNonce()}
	challenge := sha256.Sum256([]byte(a.Verifier))
	args := url.Values{
		"client_id": {client}, "state": {a.State}, "scope": {"default"}, "resource": {sidebarEndpoint},
		"response_type": {"code"}, "redirect_uri": {SidebarCallback},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	a.URL = notionIssuer + "/authorize?" + args.Encode()
	return a
}
func (c *Client) ExchangeSidebar(ctx context.Context, a Authorization, code, workspace string) (SidebarAuth, error) {
	return c.sidebarToken(ctx, SidebarAuth{Client: a.Client, Workspace: workspace}, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {a.Verifier}, "redirect_uri": {SidebarCallback},
	})
}
func (c *Client) RefreshSidebar(ctx context.Context, s SidebarAuth) (SidebarAuth, error) {
	if s.Refresh == "" || s.Client == "" {
		return SidebarAuth{}, ErrSidebarAuth
	}
	return c.sidebarToken(ctx, s, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {s.Refresh}})
}
func (c *Client) sidebarToken(ctx context.Context, previous SidebarAuth, args url.Values) (SidebarAuth, error) {
	var result struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		Lifespan  int64  `json:"expires_in"`
		Type      string `json:"token_type"`
		Workspace string `json:"workspace_id"`
	}
	args.Set("client_id", previous.Client)
	args.Set("resource", sidebarEndpoint)
	if err := c.oauthPost(ctx, "/token", "application/x-www-form-urlencoded", []byte(args.Encode()), &result); err != nil {
		return SidebarAuth{}, err
	}
	if result.Access == "" || result.Type != "" && !strings.EqualFold(result.Type, "bearer") {
		return SidebarAuth{}, ErrSidebarAuth
	}
	if result.Workspace != "" {
		w, err := PageID(result.Workspace)
		if err != nil || previous.Workspace != "" && previous.Workspace != w {
			return SidebarAuth{}, errors.New("Notion OAuth and the REST connection use different workspaces. Select the matching workspace")
		}
		previous.Workspace = w
	}
	previous.Access = result.Access
	if result.Refresh != "" {
		previous.Refresh = result.Refresh
	}
	previous.Expires = 0
	if result.Lifespan > 0 {
		previous.Expires = time.Now().Unix() + result.Lifespan
	}
	return previous, nil
}
