package cli

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/spf13/cobra"
	keyring "github.com/zalando/go-keyring"
)

const sidebarService = "x_notion-favorites"
const sidebarVariable = "NOTION_MCP_ACCESS_TOKEN"

func (a *App) sidebarSecret(key string) (string, error) {
	if a.Credentials.Get == nil {
		return "", nil
	}
	raw, err := a.Credentials.Get(sidebarService, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", errors.New("could not open the sidebar credential store")
	}
	return raw, nil
}
func (a *App) saveSidebar(key string, s api.SidebarAuth) error {
	raw, err := json.Marshal(s)
	if err != nil || a.Credentials.Set == nil || a.Credentials.Set(sidebarService, key, string(raw)) != nil {
		return errors.New("could not save Notion OAuth in the OS credential store")
	}
	return nil
}
func (a *App) getSidebar(key string) (api.SidebarAuth, error) {
	var s api.SidebarAuth
	raw, err := a.sidebarSecret(key)
	if err != nil || raw == "" {
		return s, err
	}
	if json.Unmarshal([]byte(raw), &s) != nil || s.Access == "" || s.Client == "" {
		return api.SidebarAuth{}, api.ErrSidebarAuth
	}
	return s, nil
}

type sidebarReply struct {
	code   string
	denied bool
}

func sidebarHandler(a api.Authorization, out chan<- sidebarReply) http.Handler {
	callback, _ := url.Parse(api.SidebarCallback)
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet || r.Host != callback.Host {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/start" {
			http.Redirect(w, r, a.URL, http.StatusFound)
			return
		}
		if r.URL.Path != callback.Path {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(a.State)) != 1 {
			http.Error(w, "Invalid sign-in state.", http.StatusBadRequest)
			return
		}
		denied := q.Get("error") != ""
		if !denied && (len(q["code"]) != 1 || q.Get("code") == "") {
			http.Error(w, "Missing authorization.", 400)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		once.Do(func() { out <- sidebarReply{q.Get("code"), denied} })
		if denied {
			fmt.Fprintln(w, "x_notion · Notion 授权已取消。")
			return
		}
		fmt.Fprintln(w, "x_notion · 已收到授权回复，请回到终端查看收藏同步结果。可以关闭此页。")
	})
}
func openSidebarBrowser(link string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", link)
	case "darwin":
		cmd = exec.Command("open", link)
	default:
		cmd = exec.Command("xdg-open", link)
	}
	if err := cmd.Start(); err != nil {
		return errors.New("open the local URL in your browser")
	}
	go cmd.Wait()
	return nil
}
func (a *App) addSidebarLogin(root *cobra.Command) {
	var manual bool
	login := &cobra.Command{Use: "login-favorites", Short: "Authorize the live Favorites sidebar with Notion OAuth", Args: cobra.NoArgs}
	login.Flags().BoolVar(&manual, "manual", false, "print a local start address and leave the browser to you")
	login.RunE = func(cmd *cobra.Command, _ []string) error {
		if a.demo {
			return errors.New("login is disabled in demo mode")
		}
		if a.Credentials.Env(sidebarVariable) != "" {
			return errors.New(sidebarVariable + " overrides the saved connection")
		}
		c, err := a.service()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Minute)
		defer cancel()
		workspace, err := c.RESTWorkspace(ctx)
		if err != nil {
			return err
		}
		target, _ := url.Parse(api.SidebarCallback)
		listener, err := net.Listen("tcp4", target.Host)
		if err != nil {
			return errors.New("the local Notion login port is already busy")
		}
		defer listener.Close()
		client, err := a.sidebarSecret("public-client-v1")
		if err != nil {
			return err
		}
		if client == "" {
			client, err = c.RegisterSidebar(ctx)
			if err != nil {
				return err
			}
			if a.Credentials.Set == nil || a.Credentials.Set(sidebarService, "public-client-v1", client) != nil {
				return errors.New("cannot store the Notion OAuth registration")
			}
		}
		auth := api.NewSidebarAuthorization(client)
		result := make(chan sidebarReply, 1)
		server := http.Server{Handler: sidebarHandler(auth, result), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, MaxHeaderBytes: 1 << 15}
		failed := make(chan error, 1)
		go func() { failed <- server.Serve(listener) }()
		defer server.Close()
		start := "http://" + target.Host + "/start"
		fmt.Fprintln(a.Err, "x_notion · authorize the same workspace in your browser", start)
		if !manual {
			if err := openSidebarBrowser(start); err != nil {
				fmt.Fprintln(a.Err, err)
			}
		}
		var r sidebarReply
		select {
		case r = <-result:
		case <-ctx.Done():
			return errors.New("login timed out or was cancelled")
		case <-failed:
			return errors.New("local callback stopped")
		}
		if r.denied {
			return errors.New("login cancelled in Notion")
		}
		token, err := c.ExchangeSidebar(ctx, auth, r.code, workspace)
		if err != nil {
			return err
		}
		items, err := a.liveList(ctx, c, token.Access, "")
		if err != nil {
			return err
		}
		if err = a.saveSidebar(c.SidebarKey(), token); err != nil {
			return err
		}
		if err = a.writeFavorites(c, items); err != nil {
			fmt.Fprintln(a.Err, "Live connection saved. Local snapshot could not be updated.")
		}
		a.sidebarLive = true
		fmt.Fprintf(a.Out, "Connected · %d favorites in sidebar order.\n", len(items.Items))
		if a.loop {
			return a.move(cmd.Context(), "/", options{})
		}
		return nil
	}
	root.AddCommand(login)
}
func (a *App) liveList(ctx context.Context, c *api.Client, access, cursor string) (api.Results, error) {
	seen := map[string]bool{}
	all := api.Results{Items: []api.Item{}}
	for {
		if seen[cursor] || len(seen) >= 100 {
			return api.Results{}, errors.New("invalid Notion sidebar pagination")
		}
		seen[cursor] = true
		page, err := c.LiveFavorites(ctx, access, cursor)
		if err != nil {
			return api.Results{}, err
		}
		all.Items = append(all.Items, page.Items...)
		cursor = strings.TrimSpace(page.Next)
		if cursor == "" {
			return all, nil
		}
	}
}
