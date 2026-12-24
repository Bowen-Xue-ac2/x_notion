package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"time"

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
	a.sidebarLive = false
	if access := a.Credentials.Env(sidebarVariable); access != "" {
		items, err := a.liveList(ctx, c, access, cursor)
		a.sidebarLive = err == nil
		return items, err
	}
	key := c.SidebarKey()
	auth, err := a.getSidebar(key)
	if err != nil {
		return api.Results{}, err
	}
	var liveErr error
	if auth.Access != "" {
		res, err := a.authorizedFavorites(ctx, c, auth, cursor)
		if err == nil {
			a.sidebarLive = true
			if cursor == "" {
				if err = a.writeFavorites(c, res); err != nil {
					fmt.Fprintln(a.Err, "Notion is live. Could not update the offline snapshot.")
				}
			}
			return res, nil
		}
		if fresh || cursor != "" || errors.Is(err, api.ErrSidebarAuth) || ctx.Err() != nil {
			return api.Results{}, err
		}
		liveErr = err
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
		if liveErr != nil {
			return api.Results{}, liveErr
		}
		return api.Results{Items: []api.Item{}}, nil
	}
	if err != nil {
		return api.Results{}, errors.New("could not read saved favorites")
	}
	saved, err := api.ParseFavorites(data)
	if err == nil && liveErr != nil {
		fmt.Fprintln(a.Err, "Notion unavailable. Showing the last local snapshot. Use refresh to retry.")
	}
	return saved, err
}

// Keep numeric selections stable in the normal prompt. Only an explicit
// foreground watch may replace the listing without another command.
func (a *App) watchFavorites(parent context.Context, opt options, interval time.Duration) error {
	if a.demo {
		return errors.New("live favorites require a Notion connection")
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt)
	defer stop()
	c, err := a.service()
	if err != nil {
		return err
	}
	var previous []api.Item
	first := true
	for {
		items, err := a.favorites(ctx, c, "", true)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if !a.sidebarLive {
			return errors.New("run login-favorites before watching the sidebar")
		}
		if first || !slices.Equal(previous, items.Items) {
			v := view{browse: true}
			if first && len(a.path) > 0 {
				a.previous, a.hasPrevious = a.path, true
			}
			a.path, a.last, a.listing, a.recent = nil, &v, &v, items.Items
			if opt.json {
				if err := json.NewEncoder(a.Out).Encode(items); err != nil {
					return err
				}
			} else {
				a.renderList(v, items.Items)
				fmt.Fprintln(a.Err, "Watching favorites · Ctrl+C to stop")
			}
			previous, first = items.Items, false
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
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
	if err = a.writeFavorites(c, result); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Saved %d favorites locally.\n", len(result.Items))
	return nil
}

func (a *App) writeFavorites(c *api.Client, result api.Results) error {
	path, err := a.favoriteFile(c)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if prior, e := os.ReadFile(path); e == nil && bytes.Equal(prior, raw) {
		return nil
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
	_, err = file.Write(raw)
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
	return nil
}

func (a *App) authorizedFavorites(ctx context.Context, c *api.Client, s api.SidebarAuth, cursor string) (api.Results, error) {
	if s.Expires == 0 || s.Expires > time.Now().Unix()+60 {
		items, err := a.liveList(ctx, c, s.Access, cursor)
		if !errors.Is(err, api.ErrSidebarAuth) {
			return items, err
		}
	}
	next, err := c.RefreshSidebar(ctx, s)
	if err != nil {
		return api.Results{}, err
	}
	if err = a.saveSidebar(c.SidebarKey(), next); err != nil {
		return api.Results{}, err
	}
	return a.liveList(ctx, c, next.Access, cursor)
}
