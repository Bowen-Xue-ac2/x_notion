package cli

import (
	"context"
	"fmt"
	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"github.com/spf13/cobra"
	"slices"
	"strings"
	"time"
)

func (a *App) taskCommand() *cobra.Command {
	return &cobra.Command{Use: "todo [N | . | add TITLE | done T01 | undo | sync]", Short: "Tag a note or manage the shared Todoist board", RunE: func(cmd *cobra.Command, args []string) error { return a.runTask(cmd.Context(), args) }}
}
func (a *App) taskSource(ref string) (string, todo.Origin, error) {
	p, e := a.pick(ref)
	if e != nil {
		return "", todo.Origin{}, e
	}
	id, e := api.PageID(p.ID)
	if e != nil {
		return "", todo.Origin{}, e
	}
	id = strings.ReplaceAll(id, "-", "")
	return titleOf(p), todo.Origin{App: "notion", Item: id, URL: "https://www.notion.so/" + id}, nil
}

func (a *App) mountTodo() {
	if !a.TTY || !desk.Enabled(a.Out) {
		return
	}
	a.Panel = desk.NewShell(a.demo, a.Color)
	a.Panel.StartAtTop = true
	a.Panel.HasParent = func() bool { return len(a.path) > 0 }
	a.Panel.Bookmark = func(line string) func() bool {
		f := strings.Fields(line)
		if len(f) == 0 || line == "cd .." || slices.Contains([]string{"pwd", "ls", "posts", "next", "prev", "refresh", "sync", "login", "logout", "login-favorites", "vim", "edit", "mkdir", "new"}, f[0]) {
			return nil
		}
		if f[0] == "cd" && strings.Contains(line, "/") {
			return nil
		}
		before := a.navigation
		before.path = slices.Clone(before.path)
		before.previous = slices.Clone(before.previous)
		before.recent = slices.Clone(before.recent)
		if before.last != nil {
			v := *before.last
			before.last = &v
		}
		if before.listing != nil {
			v := *before.listing
			before.listing = &v
		}
		return func() bool { a.navigation = before; return true }
	}
	a.Out = &a.Panel.Capture
	a.Err = &a.Panel.Capture

}
func (a *App) runTask(ctx context.Context, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if a.Panel != nil {
		return a.Panel.Todo(ctx, args, a.taskSource)
	}
	var b *todo.Board
	if a.demo {
		b = todo.Demo()
	} else {
		var err error
		b, err = todo.Open()
		if err != nil {
			return err
		}
	}
	snapshot, e := b.Read()
	if e != nil {
		return e
	}
	changed, e := b.Execute(ctx, snapshot, args, a.taskSource)
	if e != nil {
		return e
	}
	fmt.Fprintln(a.Out, changed.List())
	return nil
}
