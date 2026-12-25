package cli

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/Bowen-Xue-ac2/x_work/drafts"
	"github.com/spf13/cobra"
)

func (a *App) openStore() error {
	if a.store.Dir != "" {
		return nil
	}
	store, err := drafts.Local()
	if err != nil {
		return err
	}
	a.store = store
	return nil
}
func (a *App) recoveryCommands(root *cobra.Command) {
	var before bool
	list := &cobra.Command{Use: "drafts [list | show ID | before ID | export ID FILE [--before]]", Short: "Local Vim drafts and saved versions", RunE: func(cmd *cobra.Command, args []string) error {
		if before {
			if len(args) != 3 || args[0] != "export" {
				return errors.New("drafts export ID FILE --before")
			}
			args = append(args, "--before")
		}
		if err := a.openStore(); err != nil {
			return err
		}
		c, err := a.service()
		if err != nil {
			return err
		}
		return a.store.Run(a.Out, "notion", c.SidebarKey(), args)
	}}
	list.Flags().BoolVar(&before, "before", false, "export the version from before this edit")
	var apply, vim bool
	restore := &cobra.Command{Use: "recover ID [--apply | --vim]", Short: "Read a local draft, resume in Vim or sync after checking the original", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return a.resumeNote(cmd.Context(), args[0], apply, vim) }}
	restore.Flags().BoolVar(&apply, "apply", false, "sync only if the remote page is unchanged")
	restore.Flags().BoolVar(&vim, "vim", false, "edit the draft in Vim and sync on :wq")
	restore.MarkFlagsMutuallyExclusive("vim", "apply")
	root.AddCommand(list, restore)
}
func (a *App) resumeNote(ctx context.Context, id string, apply, vim bool) error {
	if err := a.openStore(); err != nil {
		return err
	}
	c, err := a.service()
	if err != nil {
		return err
	}
	if !apply && !vim {
		return a.store.Run(a.Out, "notion", c.SidebarKey(), []string{"show", id})
	}
	e, err := a.store.Load(id)
	if err != nil {
		return err
	}
	if e.App != "notion" || e.Account != c.SidebarKey() {
		return errors.New("different client or Notion account")
	}
	if !utf8.Valid(e.Body) {
		return errors.New("use drafts export ID FILE to inspect this draft")
	}
	current, err := c.Read(ctx, e.Target, true)
	if err != nil {
		return err
	}
	if current.Incomplete() {
		return errors.New("incomplete page · draft retained")
	}
	same := normalize([]byte(current.Markdown)) == normalize(e.Body)
	if !same && current.Markdown != string(e.Base) {
		return fmt.Errorf("Notion changed · no overwrite · drafts export %s note.md · vim %s", id, e.Target)
	}
	if vim {
		if !a.TTY {
			return errors.New("Vim requires a terminal")
		}
		return a.writeNote(ctx, c, current, normalize(e.Body), true, false)
	}
	if e.State == "editor" {
		// A still-running Vim can write again. Freeze the requested snapshot without
		// mutating its checkpoint or its working file.
		copy, err := a.noteDraft(c, current)
		if err != nil {
			return err
		}
		copy.Body = e.Body
		e = copy
		if err = a.store.Save(e); err != nil {
			return err
		}
	}
	if same {
		return a.noteSaved(e, current, false)
	}
	return a.syncNote(ctx, c, e, false)
}
