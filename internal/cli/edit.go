package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
)

func (a *App) editFile(body string) (string, error) {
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
	command := os.Getenv("VISUAL")
	if command == "" {
		command = os.Getenv("EDITOR")
	}
	if command == "" {
		command = "vi"
		if runtime.GOOS == "windows" {
			command = "notepad.exe"
		}
	}
	parts, err := console.Split(command)
	if _, statErr := os.Stat(command); statErr == nil {
		parts = []string{command}
		err = nil
	}
	if err != nil || len(parts) == 0 {
		return "", errors.New("invalid VISUAL or EDITOR")
	}
	editor := exec.Command(parts[0], append(parts[1:], path)...)
	editor.Stdin, editor.Stdout, editor.Stderr = a.In, a.Out, a.Err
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

func (a *App) update(ctx context.Context, id string, args []string, apply, jsonOut bool) error {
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
		edited, err := a.Editor(original.Markdown)
		if err != nil {
			return err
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
