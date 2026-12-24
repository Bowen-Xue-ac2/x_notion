package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const base = "https://api.notion.com/v1"
const requestLimit = 500000

func headers(req *http.Request) { req.Header.Set("Notion-Version", "2026-12-01") }

type Client struct {
	connection
	pages    cache[Page]
	searches cache[Results]
}

func New(token string, rt http.RoundTripper) *Client { return &Client{connection: connect(token, rt)} }

func (c *Client) Verify(ctx context.Context) error {
	var user struct {
		ID string `json:"id"`
	}
	if err := c.request(ctx, "GET", base+"/users/me", nil, &user); err != nil {
		return err
	}
	if user.ID == "" {
		return errors.New("missing integration identity")
	}
	return nil
}

var idPattern = regexp.MustCompile(`(?i)^(?:[a-f0-9]{32}|[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12})$`)

func PageID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if u, err := url.Parse(id); err == nil && u.Scheme == "https" && u.Hostname() != "" {
		path := strings.TrimRight(u.Path, "/")
		id = path[strings.LastIndex(path, "/")+1:]
		if !idPattern.MatchString(id) && len(id) > 32 && id[len(id)-33] == '-' {
			id = id[len(id)-32:]
		}
	}
	if !idPattern.MatchString(id) {
		return "", errors.New("expected a Notion page ID or a page URL")
	}
	return strings.ToLower(strings.ReplaceAll(id, "-", "")), nil
}

type Item struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	ParentID  string `json:"-"`
	Container bool   `json:"container,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Created   string `json:"created_time,omitempty"`
}

func ValidateTitle(title string) error {
	if strings.TrimSpace(title) == "" || strings.IndexFunc(title, unicode.IsControl) >= 0 || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 2000 {
		return errors.New("use a single-line title of 1 to 2000 characters without control characters")
	}
	return nil
}

func (c *Client) CreatePage(ctx context.Context, parent, title string) (Item, error) {
	id, err := PageID(parent)
	if err != nil {
		return Item{}, err
	}
	if err := ValidateTitle(title); err != nil {
		return Item{}, err
	}
	text := map[string]any{"type": "text", "text": map[string]string{"content": title}}
	payload := map[string]any{
		"parent":     map[string]string{"type": "page_id", "page_id": id},
		"properties": map[string]any{"title": map[string]any{"type": "title", "title": []any{text}}},
	}
	var page struct {
		ID, URL string
		Parent  struct {
			ID string `json:"page_id"`
		}
	}
	// A lost response can still mean a successful write.
	delete(c.pages.items, id)
	clear(c.searches.items)
	if err := c.request(ctx, "POST", base+"/pages", payload, &page); err != nil {
		return Item{}, fmt.Errorf("create page: %w; check the parent before retrying", err)
	}
	child, err := PageID(page.ID)
	got, _ := PageID(page.Parent.ID)
	if err != nil || child == id || got != id {
		return Item{}, errors.New("unexpected creation response; check the parent before retrying")
	}
	return Item{ID: child, Title: title, ParentID: id, URL: page.URL}, nil
}

type Results struct {
	Items []Item `json:"results"`
	Next  string `json:"next_cursor,omitempty"`
	Posts bool   `json:"posts,omitempty"`
}

func (c *Client) Search(ctx context.Context, query, cursor string, limit int, fresh bool) (Results, error) {
	if limit < 1 || limit > 100 {
		return Results{}, errors.New("limit must be between 1 and 100")
	}
	key := fmt.Sprintf("%q/%q/%d", query, cursor, limit)
	return c.searches.get(key, fresh, 20*time.Second, func() (Results, error) {
		payload := map[string]any{"page_size": limit, "filter": map[string]string{"property": "object", "value": "page"}}
		if query != "" {
			payload["query"] = query
		}
		if cursor != "" {
			payload["start_cursor"] = cursor
		}
		var raw struct {
			Results []struct {
				ID, URL string
				Parent  struct {
					Page  string `json:"page_id"`
					Block string `json:"block_id"`
				} `json:"parent"`
				Properties map[string]struct {
					Type  string
					Title []struct {
						Text string `json:"plain_text"`
					}
				}
			} `json:"results"`
			Next string `json:"next_cursor"`
			More bool   `json:"has_more"`
		}
		if err := c.request(ctx, "POST", base+"/search", payload, &raw); err != nil {
			return Results{}, err
		}
		if raw.Results == nil {
			return Results{}, errors.New("invalid search response")
		}
		result := Results{Items: make([]Item, 0, len(raw.Results))}
		if raw.More {
			if raw.Next == "" || raw.Next == cursor {
				return Results{}, errors.New("invalid next search cursor")
			}
			result.Next = raw.Next
		}
		for _, item := range raw.Results {
			var title strings.Builder
			for _, p := range item.Properties {
				if p.Type == "title" {
					for _, span := range p.Title {
						title.WriteString(span.Text)
					}
					break
				}
			}
			parent := item.Parent.Page
			if parent == "" {
				parent = item.Parent.Block
			}
			result.Items = append(result.Items, Item{ID: item.ID, Title: title.String(), URL: item.URL, ParentID: parent})
		}
		return result, nil
	})
}

type Page struct {
	ID        string   `json:"id"`
	Markdown  string   `json:"markdown"`
	Truncated bool     `json:"truncated"`
	Unknown   []string `json:"unknown_block_ids"`
	Warnings  []struct {
		Code string `json:"code"`
	} `json:"warnings,omitempty"`
}

func (p Page) Incomplete() bool {
	return p.Truncated || len(p.Unknown) > 0 || strings.Contains(p.Markdown, "<unknown")
}
func (c *Client) Read(ctx context.Context, raw string, fresh bool) (Page, error) {
	id, err := PageID(raw)
	if err != nil {
		return Page{}, err
	}
	return c.pages.get(id, fresh, 15*time.Second, func() (Page, error) {
		var page Page
		err := c.request(ctx, "GET", base+"/pages/"+id+"/markdown?markdown_version=v2", nil, &page)
		if err != nil {
			return Page{}, err
		}
		if got, _ := PageID(page.ID); got != id {
			return Page{}, errors.New("unexpected page in Markdown response")
		}
		return page, nil
	})
}

type Change struct {
	Old string `json:"old_str"`
	New string `json:"new_str"`
}

func unique(text, part string) bool {
	return part != "" && strings.Index(text, part) >= 0 && strings.Index(text, part) == strings.LastIndex(text, part)
}
func (p Page) Validate(change Change) error {
	if p.Incomplete() {
		return errors.New("refusing to edit an incomplete page")
	}
	if change.Old == change.New {
		return errors.New("no change")
	}
	if p.Markdown == "" && change.Old == "" {
		return nil
	}
	if !unique(p.Markdown, change.Old) {
		return errors.New("original text must match exactly once")
	}
	if strings.TrimSpace(strings.Replace(p.Markdown, change.Old, change.New, 1)) == "" {
		return errors.New("refusing to erase the entire page")
	}
	return nil
}

// Use one exact, uniquely anchored range. Keep unchanged blocks outside the edit.
func (p Page) Difference(edited string) (Change, error) {
	edited = strings.ReplaceAll(edited, "\r\n", "\n")
	if edited == p.Markdown {
		return Change{}, errors.New("no change")
	}
	orig, next := strings.SplitAfter(p.Markdown, "\n"), strings.SplitAfter(edited, "\n")
	start := 0
	for start < len(orig) && start < len(next) && orig[start] == next[start] {
		start++
	}
	end, stop := len(orig), len(next)
	for end > start && stop > start && orig[end-1] == next[stop-1] {
		end--
		stop--
	}
	// Expand geometrically when the editor changed a repeated line or inserted text.
	for step := 1; ; step *= 2 {
		change := Change{strings.Join(orig[start:end], ""), strings.Join(next[start:stop], "")}
		if unique(p.Markdown, change.Old) || start == 0 && end == len(orig) {
			return change, p.Validate(change)
		}
		start = max(0, start-step)
		grow := min(step, len(orig)-end)
		end += grow
		stop += grow
	}
}

func (c *Client) Apply(ctx context.Context, previous Page, change Change) (Page, error) {
	if err := previous.Validate(change); err != nil {
		return Page{}, err
	}
	id, err := PageID(previous.ID)
	if err != nil {
		return Page{}, err
	}
	current, err := c.Read(ctx, id, true)
	if err != nil {
		return Page{}, err
	}
	if current.Incomplete() || current.Markdown != previous.Markdown {
		return Page{}, errors.New("page changed during editing; read it again")
	}
	payload := map[string]any{"type": "update_content", "markdown_version": "v2",
		"update_content": map[string]any{"content_updates": []Change{change}}}
	if previous.Markdown == "" {
		payload = map[string]any{"type": "insert_content", "markdown_version": "v2",
			"insert_content": map[string]any{"content": change.New, "position": map[string]string{"type": "start"}}}
	}
	// A timeout may occur after the server has applied a change. Do not retry it.
	delete(c.pages.items, id)
	clear(c.searches.items)
	var result Page
	if err := c.request(ctx, "PATCH", base+"/pages/"+id+"/markdown", payload, &result); err != nil {
		return Page{}, fmt.Errorf("update unconfirmed; read again before retrying: %w", err)
	}
	if got, _ := PageID(result.ID); got != id || len(result.Warnings) > 0 || result.Incomplete() || result.Markdown == current.Markdown {
		return result, errors.New("Notion returned warnings or an unexpected result; read the page again before further edits")
	}
	return result, nil
}
