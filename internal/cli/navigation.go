package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"github.com/spf13/cobra"
)

type navigation struct {
	path, previous []api.Item
	hasPrevious    bool
	recent         []api.Item
	last, listing  *view
}

func firstOrCurrent(args []string) string {
	if len(args) == 0 {
		return "."
	}
	return args[0]
}

func titleOf(p api.Item) string {
	text := strings.Join(strings.Fields(console.Safe(p.Title)), " ")
	if text == "" {
		return "Untitled"
	}
	return text
}

func (n navigation) pwd() string {
	parts := make([]string, 0, len(n.path))
	for _, p := range n.path {
		parts = append(parts, strings.ReplaceAll(titleOf(p), "/", "∕"))
	}
	return "/" + strings.Join(parts, "/")
}

func (n navigation) shortPath() string {
	if len(n.path) == 0 {
		return "/"
	}
	title := []rune(titleOf(n.path[len(n.path)-1]))
	if len(title) > 20 {
		title = append(title[:19], '…')
	}
	if len(n.path) > 1 {
		return "/…/" + string(title)
	}
	return "/" + string(title)
}

func (n navigation) pick(ref string) (api.Item, error) {
	if ref == "." {
		if len(n.path) == 0 {
			return api.Item{}, errors.New("choose a note first with cd NUMBER")
		}
		return n.path[len(n.path)-1], nil
	}
	if id, err := api.PageID(ref); err == nil {
		for _, item := range n.recent {
			if got, _ := api.PageID(item.ID); got == id {
				return item, nil
			}
		}
		return api.Item{ID: id, Title: id[:8]}, nil
	}
	if num, err := strconv.Atoi(ref); err == nil {
		if num < 1 || num > len(n.recent) {
			return api.Item{}, errors.New("unknown number; use ls or search first")
		}
		return n.recent[num-1], nil
	}
	var match *api.Item
	for i, p := range n.recent {
		if strings.EqualFold(titleOf(p), ref) {
			if match != nil {
				return api.Item{}, errors.New("duplicate title; select a number")
			}
			match = &n.recent[i]
		}
	}
	if match == nil {
		return api.Item{}, errors.New("choose a number or title from the list, a page ID, or a URL")
	}
	return *match, nil
}
func (n navigation) resolve(ref string) (string, error) {
	item, err := n.pick(ref)
	if err != nil {
		return "", err
	}
	if item.Container {
		return "", errors.New("this is a block group; use cd to find notes inside")
	}
	return api.PageID(item.ID)
}

func (a *App) list(ctx context.Context, cursor string, opt options) error {
	v := view{browse: true, cursor: cursor}
	if len(a.path) > 0 {
		v.page = a.path[len(a.path)-1].ID
	}
	return a.display(ctx, v, opt)
}

func (a *App) renderList(v view, items []api.Item) {
	if a.Color {
		a.listHeader(v, items)
	} else if v.browse {
		label := "Library"
		if v.page == "" {
			label = "★ Favorites"
			if !a.demo && !a.sidebarLive {
				label += " · local snapshot"
			} else if !a.demo {
				label += " · live"
			}
		}
		fmt.Fprintf(a.Out, "\n%s  %s\n", a.Paint("81", label), a.Paint("147", a.pwd()))
	}
	for i, item := range items {
		suffix := console.Safe(item.ID)
		if v.browse && a.loop {
			suffix = ""
			if item.Container {
				suffix = "group"
			}
		}
		if a.Color {
			a.coloredRow(i, item, suffix)
		} else {
			fmt.Fprintf(a.Out, "  %2d  %s  %s\n", i+1, titleOf(item), suffix)
		}
	}
	if len(items) == 0 {
		switch {
		case !v.browse:
			fmt.Fprintln(a.Out, "No matching pages.")
		case v.page == "":
			if a.sidebarLive || a.demo {
				fmt.Fprintln(a.Out, "No favorites in this workspace. Use search TITLE.")
			} else {
				fmt.Fprintln(a.Out, "Run login-favorites to connect the sidebar, or use search TITLE.")
			}
		case v.next != "":
			fmt.Fprintln(a.Out, "No subnotes in this batch.")
		default:
			fmt.Fprintln(a.Out, "No subnotes on this page.")
		}
	}
	if a.TTY && v.browse && len(a.path) > 0 {
		if a.path[len(a.path)-1].Container {
			fmt.Fprintln(a.Out, "  "+a.shortcuts("cd NUMBER", "enter", "cd ..", "go up"))
		} else {
			fmt.Fprintln(a.Out, "  "+a.shortcuts("cat", "to read", "vim", "to edit", "mkdir TITLE", "create", "cd ..", "to go up"))
		}
	}
}

// Resolve the full path before changing the prompt or printing any output.
// Reuse the currently numbered list, and fetch only intermediate levels on demand.
func (a *App) walk(ctx context.Context, ref string, opt options) ([]api.Item, error) {
	switch ref {
	case "/", "~", "":
		return nil, nil
	case "-":
		if !a.hasPrevious {
			return nil, errors.New("no previous location")
		}
		return a.previous, nil
	}
	if _, err := api.PageID(ref); err == nil {
		item, err := a.pick(ref)
		if err != nil {
			return nil, err
		}
		return []api.Item{item}, nil
	}
	path := a.path
	visible := a.listing != nil
	if strings.HasPrefix(ref, "/") {
		path = nil
		visible = false
	}
	for _, part := range strings.Split(ref, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
			visible = false
			continue
		}
		var choices []api.Item
		if visible {
			choices = a.recent
			if !a.listing.browse {
				path = nil
			}
		} else {
			c, err := a.service()
			if err != nil {
				return nil, err
			}
			var res api.Results
			if len(path) == 0 {
				res, err = a.favorites(ctx, c, "", opt.fresh)
			} else {
				res, err = c.Children(ctx, path[len(path)-1].ID, "", opt.fresh)
			}
			if err != nil {
				return nil, err
			}
			choices = res.Items
		}
		item, err := (navigation{recent: choices}).pick(strings.ReplaceAll(part, "∕", "/"))
		if err != nil {
			return nil, err
		}
		path = append(path[:len(path):len(path)], item)
		visible = false
	}
	return path, nil
}

func (a *App) move(ctx context.Context, ref string, opt options) error {
	if ref == "." {
		return a.list(ctx, "", opt)
	}
	path, err := a.walk(ctx, ref, opt)
	if err != nil {
		return err
	}
	before := a.path
	a.path = path
	if err := a.list(ctx, "", opt); err != nil {
		a.path = before
		return err
	}
	a.previous = before
	a.hasPrevious = true
	return nil
}

func (a *App) navigationCommands(root *cobra.Command, opt *options) {
	var cursor string
	ls := &cobra.Command{Use: "ls [PAGE]", Short: "List the current location or a page's children", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return a.list(cmd.Context(), cursor, *opt)
		}
		if a.loop {
			return errors.New("use cd PAGE to enter a note, then ls")
		}
		id, err := api.PageID(args[0])
		if err != nil {
			return err
		}
		a.path = []api.Item{{ID: id, Title: id[:8]}}
		return a.list(cmd.Context(), cursor, *opt)
	}}
	ls.Flags().StringVar(&cursor, "cursor", "", "next_cursor from the previous listing")
	var watch bool
	home := &cobra.Command{Use: "library", Aliases: []string{"lib", "home", "favorites", "fav"}, Short: "Return to sidebar favorites", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if watch {
			if cursor != "" {
				return errors.New("watch reads the complete sidebar without a cursor")
			}
			return a.watchFavorites(cmd.Context(), *opt, 10*time.Second)
		}
		if cursor != "" {
			if a.loop {
				return errors.New("use next for another batch")
			}
			return a.list(cmd.Context(), cursor, *opt)
		}
		return a.move(cmd.Context(), "/", *opt)
	}}
	home.Flags().StringVar(&cursor, "cursor", "", "next_cursor from a library listing")
	home.Flags().BoolVar(&watch, "watch", false, "monitor live favorites every 10s and print changes until Ctrl+C")
	pwd := &cobra.Command{Use: "pwd", Short: "Show the current navigation path", Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		if opt.json {
			return json.NewEncoder(a.Out).Encode(map[string]any{"path": a.pwd(), "trail": a.path})
		}
		fmt.Fprintln(a.Out, a.pwd())
		return nil
	}}
	cd := &cobra.Command{Use: "cd [PATH|NUMBER|TITLE|ID]", Short: "Enter a note or use .., /, - and paths like 1/2", Args: cobra.ArbitraryArgs, RunE: func(cmd *cobra.Command, args []string) error {
		if !a.loop {
			return errors.New("cd works inside x_notion; use x_notion ls PAGE for a single command")
		}
		return a.move(cmd.Context(), strings.Join(args, " "), *opt)
	}}
	open := &cobra.Command{Use: "open NOTE", Short: "Enter a note and show its Markdown (or just type a number)", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if opt.json || !a.loop {
			return errors.New("open works inside x_notion; use read PAGE for a single result")
		}
		if err := a.move(cmd.Context(), strings.Join(args, " "), *opt); err != nil {
			return err
		}
		if len(a.path) == 0 || a.path[len(a.path)-1].Container {
			return nil
		}
		return a.display(cmd.Context(), view{page: a.path[len(a.path)-1].ID}, *opt)
	}}
	root.AddCommand(ls, home, pwd, cd, open)
}
