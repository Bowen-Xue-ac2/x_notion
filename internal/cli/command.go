package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"github.com/spf13/cobra"
)

type App struct {
	console.Streams
	Credentials console.Credentials
	Transport   http.RoundTripper
	Editor      func(string) (string, error)
	client      *api.Client
	demo, loop  bool
	recent      []api.Item
	last        *view
}
type view struct {
	query, page, cursor, next string
	limit                     int
}
type options struct{ json, fresh, demo bool }

func New(s console.Streams) *App {
	a := &App{Streams: s, Credentials: console.Keychain()}
	a.Editor = a.editFile
	return a
}

func (a *App) Execute(ctx context.Context, args []string) error {
	cmd := a.command()
	cmd.SetArgs(args)
	cmd.SetIn(a.In)
	cmd.SetOut(a.Out)
	cmd.SetErr(a.Err)
	return cmd.ExecuteContext(ctx)
}

const variable = "NOTION_TOKEN"

func (a *App) service() (*api.Client, error) {
	if a.client != nil {
		return a.client, nil
	}
	if a.demo {
		a.client = api.Demo()
		return a.client, nil
	}
	token, err := a.Credentials.Token("default", variable)
	if err != nil {
		return nil, err
	}
	a.client = api.New(token, a.Transport)
	return a.client, nil
}

func (a *App) command() *cobra.Command {
	opt := options{demo: a.demo}
	root := &cobra.Command{Use: "x_notion", Short: "Find pages and edit Notion Markdown", Version: "0.1.0", SilenceErrors: true, SilenceUsage: true, Args: cobra.NoArgs}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().BoolVar(&opt.demo, "demo", a.demo, "use an isolated in-memory example")
	root.PersistentFlags().BoolVar(&opt.json, "json", false, "return structured data for reads and edits")
	root.PersistentFlags().BoolVar(&opt.fresh, "fresh", false, "bypass the session read cache")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if a.loop && opt.demo != a.demo {
			return errors.New("restart x_notion to change demo mode")
		}
		if a.demo != opt.demo {
			a.client = nil
			a.last = nil
			a.recent = nil
		}
		a.demo = opt.demo
		return nil
	}
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		if a.loop {
			return cmd.Help()
		}
		return a.repl(cmd.Context(), root)
	}
	add := func(use, desc string, args cobra.PositionalArgs, run func(*cobra.Command, []string) error) *cobra.Command {
		cmd := &cobra.Command{Use: use, Short: desc, Args: args, RunE: run}
		root.AddCommand(cmd)
		return cmd
	}
	add("login", "Verify and save a token in the OS credential store", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.demo {
			return errors.New("login is disabled in demo mode")
		}
		err := a.Credentials.Login(a.Streams, "default", variable, func(secret string) error {
			return api.New(secret, a.Transport).Verify(cmd.Context())
		})
		if err == nil {
			a.client = nil
			a.last = nil
			a.recent = nil
		}
		return err
	})
	add("status", "Check local credentials without connecting", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.demo {
			fmt.Fprintln(a.Out, "Demo · offline")
			return nil
		}
		if _, err := a.service(); err != nil {
			return err
		}
		fmt.Fprintln(a.Out, "Credential found · not checked online")
		return nil
	})
	var limit int
	var cursor string
	search := add("search [title...]", "Search shared pages by title", cobra.ArbitraryArgs, func(cmd *cobra.Command, args []string) error {
		if limit < 1 || limit > 100 {
			return errors.New("limit must be 1–100")
		}
		return a.display(cmd.Context(), view{query: strings.Join(args, " "), limit: limit, cursor: cursor}, opt)
	})
	search.Flags().IntVarP(&limit, "limit", "n", 15, "pages per response (1–100)")
	search.Flags().StringVar(&cursor, "cursor", "", "next_cursor from the previous response")
	add("read PAGE", "Show Markdown by ID, URL or search result number", cobra.ExactArgs(1), func(cmd *cobra.Command, args []string) error {
		id, err := a.resolve(args[0])
		if err != nil {
			return err
		}
		return a.display(cmd.Context(), view{page: id}, opt)
	})
	var apply bool
	edit := add("edit PAGE [OLD NEW]", "Preview a unique replacement or open your editor", cobra.RangeArgs(1, 3), func(cmd *cobra.Command, args []string) error {
		if len(args) == 2 {
			return errors.New("provide both OLD and NEW, or neither")
		}
		id, err := a.resolve(args[0])
		if err != nil {
			return err
		}
		if len(args) == 1 && (!a.TTY || opt.json) {
			return errors.New("editor requires a terminal; provide OLD and NEW for scripts")
		}
		return a.update(cmd.Context(), id, args[1:], apply, opt.json)
	})
	edit.Flags().BoolVar(&apply, "apply", false, "submit the change after rechecking the page")
	add("next", "Get the next search page in this session", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.last == nil || a.last.next == "" {
			return errors.New("no next search page")
		}
		v := *a.last
		v.cursor = v.next
		return a.display(cmd.Context(), v, opt)
	})
	add("refresh", "Repeat the last read or search without cache", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.last == nil {
			return errors.New("read or search first")
		}
		opt.fresh = true
		return a.display(cmd.Context(), *a.last, opt)
	})
	return root
}

func (a *App) resolve(s string) (string, error) {
	if n, err := strconv.Atoi(s); err == nil && len(s) < 4 {
		if n < 1 || n > len(a.recent) {
			return "", errors.New("unknown search result number")
		}
		s = a.recent[n-1].ID
	}
	return api.PageID(s)
}

func (a *App) display(ctx context.Context, v view, opt options) error {
	c, err := a.service()
	if err != nil {
		return err
	}
	if v.page != "" {
		page, err := c.Read(ctx, v.page, opt.fresh)
		if err != nil {
			return err
		}
		a.last = &v
		if opt.json {
			return json.NewEncoder(a.Out).Encode(page)
		}
		if page.Incomplete() {
			fmt.Fprintln(a.Err, "Incomplete page · editing disabled")
		}
		body := page.Markdown
		if a.TTY {
			body = console.Safe(body)
			if !strings.HasSuffix(body, "\n") {
				body += "\n"
			}
		}
		_, err = fmt.Fprint(a.Out, body)
		return err
	}
	res, err := c.Search(ctx, v.query, v.cursor, v.limit, opt.fresh)
	if err != nil {
		return err
	}
	v.next = res.Next
	a.last = &v
	a.recent = res.Items
	if opt.json {
		return json.NewEncoder(a.Out).Encode(res)
	}
	for i, item := range res.Items {
		title := strings.Join(strings.Fields(console.Safe(item.Title)), " ")
		if title == "" {
			title = "Untitled"
		}
		fmt.Fprintf(a.Out, "%s  %s  %s\n", a.Paint("221", fmt.Sprintf("%2d", i+1)), a.Paint("117", title), a.Paint("147", console.Safe(item.ID)))
	}
	if len(res.Items) == 0 {
		fmt.Fprintln(a.Out, "No matching pages.")
	}
	if res.Next != "" {
		if a.loop {
			fmt.Fprintln(a.Err, "More pages · next")
		} else {
			fmt.Fprintln(a.Err, "--cursor", console.Safe(res.Next))
		}
	}
	return nil
}

func (a *App) repl(ctx context.Context, root *cobra.Command) error {
	a.loop = true
	defer func() { a.loop = false }()
	prefix := "x_notion"
	if a.demo {
		prefix += " / demo"
	}
	if a.TTY {
		fmt.Fprintf(a.Out, "%s  %s  %s\n", a.Paint("81", prefix), a.Paint("147", "Markdown v2"), a.Paint("221", "Tab · ↑↓ · help · exit"))
		fmt.Fprintln(a.Out, "  search [title]    read 1    edit 1    refresh    next")
	}
	return a.Loop(func() string { return prefix }, func(words []string) []console.Hint {
		var h []console.Hint
		if len(words) == 0 {
			for _, c := range root.Commands() {
				if c.IsAvailableCommand() {
					h = append(h, console.Hint{Text: c.Name(), Description: c.Short})
				}
			}
			return append(h, console.Hint{Text: "exit", Description: "Close session"})
		}
		if len(words) == 1 && (words[0] == "read" || words[0] == "edit") {
			for i, p := range a.recent {
				h = append(h, console.Hint{Text: strconv.Itoa(i + 1), Description: strings.Join(strings.Fields(console.Safe(p.Title)), " ")})
			}
		}
		return h
	}, func(args []string) error { return a.Execute(ctx, args) })
}
