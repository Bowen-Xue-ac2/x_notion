package api

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
)

type block struct {
	ID, Type    string
	HasChildren bool `json:"has_children"`
	Archived    bool `json:"archived"`
	InTrash     bool `json:"in_trash"`
	ChildPage   struct {
		Title string `json:"title"`
	} `json:"child_page"`
	ChildDatabase struct {
		Title string `json:"title"`
	} `json:"child_database"`
	Toggle struct {
		RichText []struct {
			Text string `json:"plain_text"`
		} `json:"rich_text"`
	} `json:"toggle"`
}

// Fetch one level only. Containers are navigable but cannot be edited as pages.
func (c *Client) Children(ctx context.Context, raw, cursor string, fresh bool) (Results, error) {
	id, err := PageID(raw)
	if err != nil {
		return Results{}, err
	}
	q := url.Values{"page_size": {"100"}}
	if cursor != "" {
		q.Set("start_cursor", cursor)
	}
	target := base + "/blocks/" + id + "/children?" + q.Encode()
	return c.searches.get(target, fresh, 20*time.Second, func() (Results, error) {
		var data struct {
			Results []block `json:"results"`
			More    bool    `json:"has_more"`
			Next    string  `json:"next_cursor"`
		}
		if err := c.request(ctx, "GET", target, nil, &data); err != nil {
			return Results{}, err
		}
		if data.Results == nil {
			return Results{}, errors.New("invalid child block response")
		}
		out := Results{Items: []Item{}}
		if data.More {
			if data.Next == "" || data.Next == cursor {
				return Results{}, errors.New("invalid child cursor")
			}
			out.Next = data.Next
		}
		for _, b := range data.Results {
			if b.Archived || b.InTrash {
				continue
			}
			item := Item{ID: b.ID, ParentID: id, Title: b.ChildPage.Title}
			if b.Type == "child_database" {
				if b.ID == "" {
					continue
				}
				item.Title = b.ChildDatabase.Title
				item.Container = true
				item.Kind = "database"
			} else if b.Type != "child_page" {
				if !b.HasChildren {
					continue
				}
				item.Container = true
				item.Title = strings.ReplaceAll(b.Type, "_", " ")
				if b.Type == "toggle" {
					var title strings.Builder
					for _, t := range b.Toggle.RichText {
						title.WriteString(t.Text)
					}
					if title.Len() > 0 {
						item.Title = title.String()
					}
				}
			}
			if _, err := PageID(item.ID); err != nil {
				return Results{}, errors.New("invalid child page ID")
			}
			out.Items = append(out.Items, item)
		}
		return out, nil
	})
}
