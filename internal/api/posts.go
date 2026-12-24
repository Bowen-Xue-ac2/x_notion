package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Level expands one unambiguous database in place. Mixed pages keep the
// database as a separate folder. Never infer write targets from the listing.
func (c *Client) Level(ctx context.Context, parent Item, cursor string, fresh bool) (Results, error) {
	if parent.Kind == "source" {
		return c.posts(ctx, parent.ID, cursor, fresh)
	}
	if parent.Kind == "database" {
		return c.database(ctx, parent.ID, cursor, fresh)
	}
	blockCursor := cursor
	sub, inside := strings.CutPrefix(cursor, "posts:")
	if inside {
		blockCursor = ""
	}
	r, e := c.Children(ctx, parent.ID, blockCursor, fresh)
	if e != nil {
		return Results{}, e
	}
	if len(r.Items) == 1 && r.Items[0].Kind == "database" && r.Next == "" && blockCursor == "" {
		if !inside {
			sub = ""
		}
		rows, e := c.database(ctx, r.Items[0].ID, sub, fresh)
		if e != nil {
			return Results{}, e
		}
		if rows.Next != "" {
			rows.Next = "posts:" + rows.Next
		}
		return rows, nil
	}
	if inside {
		return Results{}, errors.New("database changed · run ls to refresh")
	}
	return r, nil
}
func (c *Client) database(ctx context.Context, raw, cursor string, fresh bool) (Results, error) {
	id, e := PageID(raw)
	if e != nil {
		return Results{}, e
	}
	url := base + "/databases/" + id
	sources, e := c.searches.get(url, fresh, 30*time.Second, func() (Results, error) {
		var db struct {
			ID      string
			Sources []struct{ ID, Name string } `json:"data_sources"`
		}
		if e := c.request(ctx, "GET", url, nil, &db); e != nil {
			return Results{}, fmt.Errorf("cannot read database · %w", e)
		}
		if got, _ := PageID(db.ID); got != id {
			return Results{}, errors.New("unexpected database identity")
		}
		if len(db.Sources) == 0 {
			return Results{}, errors.New("database has no accessible sources")
		}
		var out Results
		for _, s := range db.Sources {
			sid, e := PageID(s.ID)
			if e != nil {
				return Results{}, errors.New("invalid source identity")
			}
			out.Items = append(out.Items, Item{ID: sid, ParentID: id, Kind: "source", Container: true, Title: s.Name})
		}
		return out, nil
	})
	if e != nil {
		return Results{}, e
	}
	if len(sources.Items) != 1 {
		if cursor != "" {
			return Results{}, errors.New("select a data source first")
		}
		return sources, nil
	}
	return c.posts(ctx, sources.Items[0].ID, cursor, fresh)
}
func (c *Client) posts(ctx context.Context, raw, cursor string, fresh bool) (Results, error) {
	id, e := PageID(raw)
	if e != nil {
		return Results{}, e
	}
	url := base + "/data_sources/" + id + "/query"
	return c.searches.get(url+"?"+cursor, fresh, 20*time.Second, func() (Results, error) {
		body := map[string]any{"page_size": 30, "sorts": []map[string]string{{"timestamp": "created_time", "direction": "descending"}}}
		if cursor != "" {
			body["start_cursor"] = cursor
		}
		var response struct {
			Next    string `json:"next_cursor"`
			More    bool   `json:"has_more"`
			Results []struct {
				ID, URL, Object string
				Created         string `json:"created_time"`
				Archived        bool
				Trash           bool `json:"in_trash"`
				Parent          struct {
					Source string `json:"data_source_id"`
				} `json:"parent"`
				Properties map[string]struct {
					Type  string
					Title []struct {
						Text string `json:"plain_text"`
					}
				}
			}
		}
		if e := c.request(ctx, "POST", url, body, &response); e != nil {
			return Results{}, fmt.Errorf("cannot list database posts · %w", e)
		}
		if response.Results == nil {
			return Results{}, errors.New("invalid database response")
		}
		out := Results{Items: []Item{}, Posts: true}
		if response.More {
			if response.Next == "" || response.Next == cursor {
				return Results{}, errors.New("invalid post cursor")
			}
			out.Next = response.Next
		}
		for _, row := range response.Results {
			if row.Archived || row.Trash || row.Object != "page" {
				continue
			}
			if row.Parent.Source != "" {
				if source, _ := PageID(row.Parent.Source); source != id {
					return Results{}, errors.New("unexpected data source")
				}
			}
			pid, e := PageID(row.ID)
			if e != nil {
				return Results{}, errors.New("invalid post ID")
			}
			var title strings.Builder
			for _, p := range row.Properties {
				if p.Type != "title" {
					continue
				}
				for _, part := range p.Title {
					title.WriteString(part.Text)
				}
				break
			}
			out.Items = append(out.Items, Item{ID: pid, ParentID: id, Title: title.String(), Kind: "post", URL: row.URL, Created: row.Created})
		}
		return out, nil
	})
}
