package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/spf13/cobra"
)

func (a *App) favoriteFile(c *api.Client) (string, error) {
	dir := a.FavoritesDir
	if dir == "" {
		root, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(root, "x_notion")
	}
	return filepath.Join(dir, c.SidebarKey()+".favorites.json"), nil
}

func (a *App) favorites(ctx context.Context, c *api.Client, cursor string, fresh bool) (api.Results, error) {
	if a.demo {
		return api.DemoFavorites(), nil
	}
	if access := a.Credentials.Env("NOTION_MCP_ACCESS_TOKEN"); access != "" {
		return c.LiveFavorites(ctx, access, cursor, fresh)
	}
	if cursor != "" {
		return api.Results{}, errors.New("saved favorites have no cursor")
	}
	path, err := a.favoriteFile(c)
	if err != nil {
		return api.Results{}, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return api.Results{Items: []api.Item{}}, nil
	}
	if err != nil {
		return api.Results{}, errors.New("could not read saved favorites")
	}
	return api.ParseFavorites(data)
}

func (a *App) importFavorites(cmd *cobra.Command, _ []string) error {
	if a.demo || a.loop || a.TTY {
		return errors.New("pipe a complete favorites export into x_notion import-favorites")
	}
	c, err := a.service()
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(a.In, 8<<20))
	if err != nil {
		return err
	}
	result, err := api.ParseFavorites(data)
	if err != nil {
		return err
	}
	if result.Next != "" {
		return errors.New("incomplete list; collect all favorite pages first")
	}
	path, err := a.favoriteFile(c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".sidebar-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(result)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Saved %d favorites locally.\n", len(result.Items))
	return nil
}
