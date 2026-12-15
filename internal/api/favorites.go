package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Keep a different local sidebar per REST connection, without storing its token.
func (c *Client) SidebarKey() string {
	sum := sha256.Sum256([]byte("x_notion/sidebar/v1/" + c.token))
	return fmt.Sprintf("%x", sum[:16])
}

func ParseFavorites(data []byte) (Results, error) {
	var raw struct {
		Results  []struct{ URL, Title, Type, ID string }
		Next     string `json:"nextCursor"`
		NextREST string `json:"next_cursor"`
		HasMore  bool   `json:"has_more"`
	}
	if err := json.Unmarshal(data, &raw); err != nil || raw.Results == nil {
		return Results{}, errors.New("expected notion-list-pages results")
	}
	if raw.Next == "" {
		raw.Next = raw.NextREST
	}
	if raw.HasMore && raw.Next == "" {
		return Results{}, errors.New("missing favorites cursor")
	}
	out := Results{Items: []Item{}, Next: raw.Next}
	for _, f := range raw.Results {
		page := f.URL
		if page == "" {
			page = f.ID
		}
		id, err := PageID(page)
		if err != nil {
			return Results{}, errors.New("invalid favorite page URL or ID")
		}
		out.Items = append(out.Items, Item{ID: id, Title: f.Title, URL: "https://www.notion.so/" + id})
	}
	return out, nil
}

// Only the separately authorized MCP connection can read a personal sidebar.
// No REST token is forwarded to the MCP endpoint.
func (c *Client) LiveFavorites(ctx context.Context, access, cursor string, fresh bool) (Results, error) {
	if access == "" {
		return Results{}, errors.New("missing Notion MCP access token")
	}
	return c.searches.get(fmt.Sprintf("favorites:%x:%s", sha256.Sum256([]byte(access)), cursor), fresh, 20*time.Second, func() (Results, error) {
		const version = "2026-07-28"
		const name = "notion-list-pages"
		args := map[string]any{"source": "favorites", "limit": 200}
		if cursor != "" {
			args["cursor"] = cursor
		}
		meta := map[string]any{"io.modelcontextprotocol/protocolVersion": version, "io.modelcontextprotocol/clientCapabilities": map[string]any{}, "io.modelcontextprotocol/clientInfo": map[string]string{"name": "x_notion", "version": "0.3.0"}}
		payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args, "_meta": meta}})
		req, err := http.NewRequestWithContext(ctx, "POST", "https://mcp.notion.com/mcp", bytes.NewReader(payload))
		if err != nil {
			return Results{}, err
		}
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", version)
		req.Header.Set("Mcp-Method", "tools/call")
		req.Header.Set("Mcp-Name", name)
		resp, err := c.http.Do(req)
		if err != nil {
			return Results{}, errors.New("could not reach Notion MCP")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return Results{}, fmt.Errorf("Notion MCP HTTP %d; check the MCP connection", resp.StatusCode)
		}
		data, err := mcpResult(resp.Body, strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream"))
		if err != nil {
			return Results{}, err
		}
		result, err := ParseFavorites(data)
		if cursor != "" && cursor == result.Next {
			return Results{}, errors.New("repeated favorites cursor")
		}
		return result, err
	})
}

func mcpResult(body io.Reader, stream bool) ([]byte, error) {
	type envelope struct {
		ID     int
		Result struct {
			IsError           bool
			StructuredContent json.RawMessage
			Content           []struct{ Type, Text string }
		}
	}
	var msg envelope
	r := io.LimitReader(body, responseLimit)
	if stream {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 4096), responseLimit)
		var data []string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data:") {
				data = append(data, strings.TrimSpace(line[5:]))
			}
			if line == "" && len(data) > 0 {
				var e envelope
				if json.Unmarshal([]byte(strings.Join(data, "\n")), &e) == nil && e.ID == 1 {
					msg = e
					break
				}
				data = nil
			}
		}
	} else if err := json.NewDecoder(r).Decode(&msg); err != nil {
		return nil, errors.New("invalid Notion MCP response")
	}
	if msg.ID == 1 && !msg.Result.IsError {
		if len(msg.Result.StructuredContent) > 0 && string(msg.Result.StructuredContent) != "null" {
			return msg.Result.StructuredContent, nil
		}
		for _, part := range msg.Result.Content {
			if part.Type == "text" {
				return []byte(part.Text), nil
			}
		}
	}
	return nil, errors.New("Notion MCP did not return favorites")
}

func DemoFavorites() Results {
	return Results{Items: []Item{{ID: demoID, Title: "Release plan"}, {ID: "00000000000000000000000000000005", Title: "Field notes"}}}
}
