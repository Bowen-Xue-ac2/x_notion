package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	names := []string{"vim", "nvim"}
	if runtime.GOOS == "windows" {
		for _, key := range []string{"ProgramFiles", "ProgramW6432"} {
			if dir := os.Getenv(key); dir != "" {
				names = append(names, filepath.Join(dir, "Git", "usr", "bin", "vim.exe"))
			}
		}
	} else {
		names = append(names, "vi")
	}
	for _, name := range names {
		exe, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if name == "vi" {
			return []string{exe}, nil
		}
		// Avoid persisting page text or evaluating modelines from shared notes.
		return []string{exe, "-n", "-i", "NONE", "--cmd", "set nomodeline nobackup nowritebackup noundofile nofixendofline", "-c", "setlocal filetype=markdown number wrap linebreak"}, nil
	}
	return nil, errors.New("Vim not found; install Vim or Neovim, or set EDITOR and use edit")
}
func (a *App) runEditor(body string, forceVim bool) (string, error) {
	parts, err := editorArgs(forceVim)
	if err != nil {
		return "", err
	}

	file, err := os.CreateTemp("", "x_notion-*.md")
	if err != nil {
		return "", err
	}
	path := file.Name()
	defer os.Remove(path)
	_, err = file.WriteString(body)
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	editor := exec.Command(parts[0], append(parts[1:], path)...)
	editor.Stdin, editor.Stdout, editor.Stderr = a.In, a.Out, a.Err
	if a.Panel != nil {
		editor.Stdin, editor.Stdout, editor.Stderr = os.Stdin, os.Stdout, os.Stderr
	}
	if err := editor.Run(); err != nil {
		return "", fmt.Errorf("editor: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errors.New("save the page as UTF-8")
	}
	return strings.TrimPrefix(string(data), "\ufeff"), nil
}

func (a *App) update(ctx context.Context, id string, args []string, apply, jsonOut, forceVim bool) error {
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
	var change api.Change
	if len(args) == 0 {
		var edited string
		if forceVim {
			edited, err = a.runEditor(original.Markdown, true)
		} else {
			edited, err = a.Editor(original.Markdown)
		}
		if err != nil {
			return err
		}
		if strings.ReplaceAll(edited, "\r\n", "\n") == original.Markdown {
			fmt.Fprintln(a.Out, "No changes.")
			return nil
		}
		change, err = original.Difference(edited)
		if err != nil {
			return err
		}
	} else {
		change = api.Change{Old: args[0], New: args[1]}
		if err := original.Validate(change); err != nil {
			return err
		}
	}
	if !apply {
		if jsonOut {
			return json.NewEncoder(a.Out).Encode(map[string]any{"preview": change, "page": id})
		}
		fmt.Fprintf(a.Out, "%s  %s\n%s\n%s\n", a.Paint("147", "Preview"), id, a.Paint("203", "− "+console.Safe(change.Old)), a.Paint("114", "+ "+console.Safe(change.New)))
		if len(args) > 0 {
			fmt.Fprintln(a.Out, "Preview only · add --apply to submit.")
			return nil
		}
		fmt.Fprint(a.Err, "Apply this edit? [y/N] ")
		answer, err := bufio.NewReader(a.In).ReadString('\n')
		if err != nil || !strings.EqualFold(strings.TrimSpace(answer), "y") {
			return nil
		}
	}
	page, err := c.Apply(ctx, original, change)
	if err != nil {
		return err
	}
	a.last = &view{page: id}
	if jsonOut {
		return json.NewEncoder(a.Out).Encode(page)
	}
	fmt.Fprintln(a.Out, a.Paint("114", "Updated"), id)
	return nil
}
