package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Bowen-Xue-ac2/x_work/drafts"
	"os"
	"os/exec"
	"strings"
	"unicode/utf8"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
)

func (a *App) editFile(body string) (string, error) {
	return a.runEditor(body, false)
}

func editorArgs(forceVim bool) ([]string, error) {
	if !forceVim {
		command := os.Getenv("VISUAL")
		if command == "" {
			command = os.Getenv("EDITOR")
		}
		if command != "" {
			if f, err := os.Stat(command); err == nil && !f.IsDir() {
				return []string{command}, nil
			}
			parts, err := console.Split(command)
			if err != nil || len(parts) == 0 {
				return nil, errors.New("invalid VISUAL or EDITOR")
			}
			return parts, nil
		}
	}
	args, err := drafts.Vim()
	if err != nil {
		return nil, err
	}
	return append(args, "-c", "setlocal filetype=markdown"), nil
}
func (a *App) runEditor(body string, forceVim bool) (string, error) {
	parts, err := editorArgs(forceVim)
	if err != nil {
		return "", err
	}

	entry := a.checkpoint
	if entry == nil {
		return "", errors.New("missing local draft")
	}
	path, err := a.store.Begin(entry, ".md", []byte(body))
	if err != nil {
		return "", err
	}
	editor := exec.Command(parts[0], append(parts[1:], path)...)
	editor.Stdin, editor.Stdout, editor.Stderr = a.In, a.Out, a.Err
	if a.Panel != nil {
		editor.Stdin, editor.Stdout, editor.Stderr = os.Stdin, os.Stdout, os.Stderr
	}
	runErr := editor.Run()
	if err := a.store.Finish(entry); err != nil {
		return "", fmt.Errorf("draft %s · %w", entry.ID, err)
	}
	if runErr != nil {
		return "", fmt.Errorf("editor stopped · draft %s · %w", entry.ID, runErr)
	}
	if !utf8.Valid(entry.Body) {
		return "", fmt.Errorf("draft %s · export and convert to UTF-8", entry.ID)
	}
	return normalize(entry.Body), nil
}

func normalize(b []byte) string {
	return strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n")
}

func (a *App) update(ctx context.Context, id string, args []string, apply, jsonOut, forceVim, local bool) error {
	c, err := a.service()
	if err != nil {
		return err
	}
	original, err := c.Read(ctx, id, true)
	if err != nil {
		return err
	}
	if original.Incomplete() {
		return errors.New("cannot edit a truncated page or unknown blocks")
	}
	if len(args) == 0 {
		return a.writeNote(ctx, c, original, original.Markdown, forceVim, local)
	}
	change := api.Change{Old: args[0], New: args[1]}
	if err = original.Validate(change); err != nil {
		return err
	}
	if !apply {
		if jsonOut {
			return json.NewEncoder(a.Out).Encode(map[string]any{"preview": change, "page": id})
		}
		fmt.Fprintf(a.Out, "%s  %s\n%s\n%s\n", a.Paint("147", "Preview"), id, a.Paint("203", "− "+console.Safe(change.Old)), a.Paint("114", "+ "+console.Safe(change.New)))
		fmt.Fprintln(a.Out, "Preview only · add --apply to submit.")
		return nil
	}
	edited := strings.Replace(original.Markdown, change.Old, change.New, 1)
	e, err := a.noteDraft(c, original)
	if err != nil {
		return err
	}
	e.Body = []byte(edited)
	if err = a.store.Save(e); err != nil {
		return err
	}
	return a.syncNote(ctx, c, e, jsonOut)
}

func (a *App) noteDraft(c *api.Client, original api.Page) (*drafts.Entry, error) {
	if err := a.openStore(); err != nil {
		return nil, err
	}
	id, err := api.PageID(original.ID)
	if err != nil {
		return nil, err
	}
	label := id
	for _, p := range append(append([]api.Item{}, a.path...), a.recent...) {
		if ref, _ := api.PageID(p.ID); ref == id {
			label = titleOf(p)
			break
		}
	}
	e := drafts.New("notion", c.SidebarKey(), id, label)
	e.Base = []byte(original.Markdown)
	return e, nil
}

func (a *App) writeNote(ctx context.Context, c *api.Client, original api.Page, initial string, vim, local bool) error {
	e, err := a.noteDraft(c, original)
	if err != nil {
		return err
	}
	a.checkpoint = e
	defer func() { a.checkpoint = nil }()
	var edited string
	if vim {
		edited, err = a.runEditor(initial, true)
	} else {
		edited, err = a.Editor(initial)
	}
	if err != nil {
		return err
	}
	edited = normalize([]byte(edited))
	if edited == initial {
		if e.Body != nil {
			_ = a.store.Drop(e.ID)
		}
		fmt.Fprintln(a.Out, "No changes.")
		return nil
	}
	e.Body = []byte(edited)
	if err = a.store.Save(e); err != nil {
		return fmt.Errorf("local checkpoint %s · %w", e.ID, err)
	}
	if local {
		fmt.Fprintf(a.Out, "Local draft · %s · recover %s --apply\n", e.ID, e.ID)
		return nil
	}
	return a.syncNote(ctx, c, e, false)
}

func (a *App) syncNote(ctx context.Context, c *api.Client, e *drafts.Entry, jsonOut bool) error {
	if !utf8.Valid(e.Body) {
		return errors.New("use drafts export ID FILE and convert to UTF-8")
	}
	page := api.Page{ID: e.Target, Markdown: string(e.Base)}
	wanted := normalize(e.Body)
	change, err := page.Difference(wanted)
	if err != nil {
		return fmt.Errorf("local draft %s · %w", e.ID, err)
	}
	e.State = "pending"
	if err = a.store.Save(e); err != nil {
		return err
	}
	result, err := c.Apply(ctx, page, change)
	if err != nil {
		e.State = "unconfirmed"
		if bytes.Equal(e.Base, []byte(result.Markdown)) && result.ID != "" {
			e.State = "local"
		}
		_ = a.store.Save(e)
		return fmt.Errorf("local draft %s · recover %s · %w", e.ID, e.ID, err)
	}
	return a.noteSaved(e, result, jsonOut)
}

func (a *App) noteSaved(e *drafts.Entry, page api.Page, jsonOut bool) error {
	a.last = &view{page: e.Target}
	e.State = "synced"
	if normalize([]byte(page.Markdown)) != normalize(e.Body) {
		e.State = "review"
	}
	if err := a.store.Save(e); err != nil {
		return fmt.Errorf("Notion accepted the edit · local receipt failed · draft %s", e.ID)
	}
	if jsonOut {
		return json.NewEncoder(a.Out).Encode(page)
	}
	if e.State == "review" {
		fmt.Fprintf(a.Out, "Notion accepted · returned Markdown differs · review with cat · local copy %s\n", e.ID)
	} else {
		fmt.Fprintln(a.Out, a.Paint("114", "Updated"), "· Notion ·", e.Label, "· local copy", e.ID)
	}
	return nil
}
