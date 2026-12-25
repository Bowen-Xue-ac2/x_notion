package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"github.com/Bowen-Xue-ac2/x_work/drafts"
	"github.com/spf13/cobra"
)

type App struct {
	console.Streams
	Credentials             console.Credentials
	Transport               http.RoundTripper
	FavoritesDir            string
	Editor                  func(string) (string, error)
	checkpoint              *drafts.Entry
	store                   drafts.Store
	client                  *api.Client
	demo, loop, sidebarLive bool
	navigation
}
type view struct {
	query, page, cursor, next string
	kind, ref                 string
	prior                     *view
	posts, opening            bool
	limit                     int
	browse                    bool
}
type options struct{ json, fresh, demo, opening bool }

func New(s console.Streams) *App {
	a := &App{Streams: s, Credentials: console.Keychain()}
	a.Editor = a.editFile
	return a
}

func (a *App) Execute(ctx context.Context, args []string) error {
	if len(args) == 2 && (args[0] == "vim" || args[0] == "read" || args[0] == "open") && strings.HasPrefix(strings.ToUpper(args[1]), "WF") && a.inWeChatLibrary() {
		args = []string{"wf", "vim", args[1][2:]}
	}
	if a.Panel != nil && len(args) > 0 && (args[0] == "login" || args[0] == "login-favorites" || strings.Contains(" "+strings.Join(args, " ")+" ", " --watch ")) {
		oldOut, oldErr := a.Out, a.Err
		a.Out, a.Err = os.Stdout, os.Stderr
		defer func() { a.Out, a.Err = oldOut, oldErr }()
	}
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
	root := &cobra.Command{Use: "x_notion", Short: "Find, create and edit Notion pages", Version: "X_WORK β", SilenceErrors: true, SilenceUsage: true, Args: cobra.NoArgs}
	root.CompletionOptions.DisableDefaultCmd = true
	var plain bool
	root.PersistentFlags().BoolVar(&plain, "no-color", false, "disable the interactive theme for this session")
	root.PersistentFlags().BoolVar(&opt.demo, "demo", a.demo, "use an isolated in-memory example")
	root.PersistentFlags().BoolVar(&opt.json, "json", false, "return structured data for reads and edits")
	root.PersistentFlags().BoolVar(&opt.fresh, "fresh", false, "bypass the session read cache")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if plain {
			a.Color = false
		}
		if a.loop && opt.demo != a.demo {
			return errors.New("restart x_notion to change demo mode")
		}
		if a.demo != opt.demo {
			a.client = nil
			a.navigation = navigation{}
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
	a.addSidebarLogin(root)
	a.recoveryCommands(root)
	add("import-favorites", "Save a complete sidebar favorites export from stdin", cobra.NoArgs, a.importFavorites)
	add("login", "Verify and save a token in the OS credential store", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.demo {
			return errors.New("login is disabled in demo mode")
		}
		err := a.Credentials.Login(a.Streams, "default", variable, func(secret string) error {
			return api.New(secret, a.Transport).Verify(cmd.Context())
		})
		if err == nil {
			a.client = nil
			a.navigation = navigation{}
			if a.loop {
				return a.list(cmd.Context(), "", opt)
			}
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
		if a.Credentials.Env(sidebarVariable) != "" {
			fmt.Fprintln(a.Out, "Favorites · environment (MCP)")
		} else if auth, e := a.getSidebar(a.client.SidebarKey()); e != nil {
			return e
		} else if auth.Access != "" {
			fmt.Fprintln(a.Out, "Favorites · OAuth connected (not checked online)")
		} else {
			fmt.Fprintln(a.Out, "Favorites · local snapshot · run x_notion login-favorites")
		}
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
	a.navigationCommands(root, &opt)
	root.AddCommand(a.mkdirCommand(&opt))
	root.AddCommand(a.taskCommand(), a.wechatCommand())
	add("read [PAGE]", "Show the current note or one from the list", cobra.MaximumNArgs(1), func(cmd *cobra.Command, args []string) error {
		id, err := a.resolve(firstOrCurrent(args))
		if err != nil {
			return err
		}
		return a.display(cmd.Context(), view{page: id, ref: firstOrCurrent(args)}, opt)
	}).Aliases = []string{"cat"}
	for _, spec := range []struct {
		use, desc string
		max       int
	}{
		{"edit [PAGE [OLD NEW]]", "Edit the note, or preview an exact replacement", 3},
		{"vim [PAGE]", "Vim · :wq saves locally then syncs to Notion · --local to keep a draft", 1},
	} {
		var apply, local bool
		edit := add(spec.use, spec.desc, cobra.MaximumNArgs(spec.max), func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 {
				return errors.New("provide both OLD and NEW, or neither")
			}
			id, err := a.resolve(firstOrCurrent(args))
			if err != nil {
				return err
			}
			if len(args) <= 1 && (!a.TTY || opt.json) {
				return errors.New("editor requires a terminal; provide OLD and NEW for scripts")
			}
			var replacement []string
			if len(args) > 1 {
				replacement = args[1:]
			}
			if local && (apply || len(replacement) > 0) {
				return errors.New("--local is for interactive drafts only")
			}
			return a.update(cmd.Context(), id, replacement, apply, opt.json, cmd.Name() == "vim", local)
		})
		edit.Flags().BoolVar(&apply, "apply", false, "submit the change after rechecking the page")
		edit.Flags().BoolVar(&local, "local", false, "keep this edit on this computer")
	}
	add("next", "Get the next page of the most recent list", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.listing == nil || a.listing.next == "" {
			return errors.New("no next page")
		}
		v := *a.listing
		v.prior = a.listing
		v.cursor = v.next
		return a.display(cmd.Context(), v, opt)
	})
	add("prev", "Return to the preceding list page", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.listing == nil || a.listing.prior == nil {
			return errors.New("no previous page")
		}
		return a.display(cmd.Context(), *a.listing.prior, opt)
	})
	add("refresh", "Repeat the last read or search without cache", cobra.NoArgs, func(cmd *cobra.Command, _ []string) error {
		if a.last == nil {
			opt.fresh = true
			return a.move(cmd.Context(), "/", opt)
		}
		opt.fresh = true
		return a.display(cmd.Context(), *a.last, opt)
	})
	return root
}

func (a *App) display(ctx context.Context, v view, opt options) error {
	c, err := a.service()
	if err != nil {
		return err
	}
	if v.page != "" && !v.browse {
		page, err := c.Read(ctx, v.page, opt.fresh)
		if err != nil {
			return err
		}
		a.last = &v
		if opt.json {
			return json.NewEncoder(a.Out).Encode(page)
		}
		if page.Incomplete() {
			fmt.Fprintln(a.Err, a.Paint(console.Coral, "Incomplete page · editing disabled"))
		}
		body := page.Markdown
		if a.loop && !v.opening && v.ref != "" && v.ref != "." && strings.Contains(body, "<database") {
			// Expand an embedded database once. Never resolve an old row number on refresh.
			ref := v.ref
			v.ref = ""
			if err := a.move(ctx, ref, opt); err != nil {
				fmt.Fprintln(a.Err, console.Safe(err.Error()))
			}
		}
		if a.TTY || a.loop {
			body = console.Safe(body)
			if strings.TrimSpace(body) == "" && !page.Incomplete() {
				body = "Empty page · 暂无正文"
			}
			if !strings.HasSuffix(body, "\n") {
				body += "\n"
			}
		}
		_, err = fmt.Fprint(a.Out, a.markdown(body))
		return err
	}
	var res api.Results
	switch {
	case !v.browse:
		res, err = c.Search(ctx, v.query, v.cursor, v.limit, opt.fresh)
	case v.page == "":
		res, err = a.favorites(ctx, c, v.cursor, opt.fresh)
	default:
		res, err = c.Level(ctx, api.Item{ID: v.page, Kind: v.kind}, v.cursor, opt.fresh)
	}
	if err != nil {
		return err
	}
	v.next = res.Next
	v.posts = res.Posts
	a.last = &v
	a.recent = res.Items
	a.listing = &v
	if opt.json {
		return json.NewEncoder(a.Out).Encode(res)
	}
	a.renderList(v, res.Items)
	if a.loop && v.prior != nil {
		fmt.Fprintln(a.Err, a.Paint(console.Soft, "Previous page · ")+a.Strong(console.Amber, "prev"))
	}
	if res.Next != "" {
		if a.loop {
			fmt.Fprintln(a.Err, a.Paint(console.Soft, "More pages · ")+a.Strong(console.Amber, "next"))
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
		a.mountTodo()
		a.welcome(prefix)
		if _, err := a.service(); err != nil {
			fmt.Fprintln(a.Out, a.Paint("221", "★ Favorites  /  sign in to get started"))
			fmt.Fprintln(a.Out, "  login   ·   https://www.notion.so/my-integrations")
			fmt.Fprintln(a.Out, "  Share pages with your connection. Try x_notion --demo offline.")
		} else if err := a.list(ctx, "", options{}); err != nil {
			fmt.Fprintln(a.Err, console.Safe(err.Error()))
		}
	}
	return a.Loop(func() string { return prefix + " " + a.shortPath() }, func(words []string) []console.Hint {
		var h []console.Hint
		if len(words) == 0 {
			for _, c := range root.Commands() {
				if c.IsAvailableCommand() {
					h = append(h, console.Hint{Text: c.Name(), Description: c.Short})
				}
			}
			return append(h, console.Hint{Text: "exit", Description: "Close session"})
		}
		if len(words) == 1 && (words[0] == "wf" || words[0] == "wechatfile") {
			for _, op := range []string{"list", "status", "vim", "sync"} {
				h = append(h, console.Hint{Text: op})
			}
		}
		if len(words) == 1 && (words[0] == "vim" || words[0] == "open" || words[0] == "read") && a.inWeChatLibrary() {
			if root, err := a.fileRoot(a.client); err == nil {
				docs, _ := localDocuments(root)
				for i, doc := range docs {
					h = append(h, console.Hint{Text: fmt.Sprintf("WF%02d", i+1), Description: console.Safe(doc.name)})
				}
			}
		}
		if len(words) == 1 && (words[0] == "cd" || words[0] == "open" || words[0] == "read" || words[0] == "cat" || words[0] == "edit" || words[0] == "vim") {
			if words[0] == "cd" {
				h = append(h, console.Hint{Text: "..", Description: "Parent"}, console.Hint{Text: "/", Description: "Library"}, console.Hint{Text: "-", Description: "Previous location"})
			}
			for i, p := range a.recent {
				h = append(h, console.Hint{Text: strconv.Itoa(i + 1), Description: strings.Join(strings.Fields(console.Safe(p.Title)), " ")})
			}
		}
		return h
	}, func(args []string) error {
		if len(args) == 1 {
			if args[0] == "/" || args[0] == ".." {
				args = []string{"cd", args[0]}
			} else if _, err := strconv.Atoi(args[0]); err == nil {
				args = []string{"open", args[0]}
			}
		}
		return a.Execute(ctx, args)
	})
}
