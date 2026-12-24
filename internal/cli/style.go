package cli

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
)

func (a *App) shortcuts(parts ...string) string {
	var out []string
	for i := 0; i+1 < len(parts); i += 2 {
		out = append(out, a.Strong(console.Amber, parts[i])+" "+a.Paint(console.Soft, parts[i+1]))
	}
	return strings.Join(out, a.Paint(console.Steel, "  ·  "))
}
func (a *App) welcome(prefix string) {
	fmt.Fprintln(a.Out, "\n "+a.Strong(console.Mint, "◆ "+strings.ToUpper(prefix))+
		a.Paint(console.Steel, "   /   ")+a.Paint(console.Iris, "Markdown v2"))
	fmt.Fprintln(a.Out, " "+a.shortcuts("1", "open", "cd 1", "enter", "cat", "read", "vim", "edit", "..", "up"))
	fmt.Fprintln(a.Out, " "+a.shortcuts("Tab", "complete", "↑↓", "history", "home", "favorites", "help", "commands", "exit", "quit"))
}

func (a *App) listHeader(v view, items []api.Item) {
	name, detail, location := "Search", "", v.query
	if v.browse {
		name, location = "Library", a.pwd()
		if v.posts {
			name, detail = "Posts", " · newest first"
		}
		if v.page == "" {
			name = "Favorites"
			if !a.demo && !a.sidebarLive {
				detail = " · local snapshot"
			} else if !a.demo {
				detail = " · live"
			}
		}
	}
	symbol := a.Paint(console.Azure, "◆ ")
	if name == "Favorites" {
		symbol = a.Strong(console.Amber, "★ ")
	}
	fmt.Fprintln(a.Out, "\n "+symbol+a.Strong(console.Mint, name)+"  "+a.Paint(console.Iris, console.Safe(location))+
		a.Paint(console.Amber, fmt.Sprintf("  [%d]", len(items)))+a.Paint(console.Steel, detail))
	fmt.Fprintln(a.Out, a.Paint(console.Azure, " ────────────────────────────────"))
}
func (a *App) coloredRow(i int, p api.Item, suffix string) {
	shade, mark := console.Sky, "▤"
	if p.Container {
		shade, mark = console.Iris, "▸"
	}
	fmt.Fprintln(a.Out, " "+a.Strong(console.Amber, fmt.Sprintf("%2d", i+1))+
		a.Paint(console.Steel, "  │  ")+a.Paint(console.Mint, mark)+" "+a.Paint(shade, titleOf(p))+
		a.Paint(console.Iris, "  "+suffix))
}

var inline = regexp.MustCompile("\x60[^\x60]+\x60|\\*\\*[^*]+\\*\\*|\\[[^\\]]+\\]\\([^)]+\\)|https?://[^\\s]+|@[\\pL\\pN_.-]+")
var listStart = regexp.MustCompile(`^(\s*)([-*+] \[[ xX]\]|[-*+]|\d+[.)])(\s+)`)

// Style only the terminal copy. The editor, change preview and API keep the exact Markdown.
func (a *App) markdown(text string) string {
	if !a.Color {
		return text
	}
	lines := strings.Split(text, "\n")
	fence := ""
	for i, line := range lines {
		raw := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(raw, "\x60\x60\x60") || strings.HasPrefix(raw, "~~~") {
			if fence == "" {
				fence = raw[:3]
			} else if strings.HasPrefix(raw, fence) {
				fence = ""
			}
			lines[i] = a.Paint(console.Iris, line)
			continue
		}
		if fence != "" {
			lines[i] = a.Paint(console.Sand, line)
			continue
		}
		if heading, _, ok := strings.Cut(raw, " "); ok && len(heading) > 0 && len(heading) <= 6 && strings.Trim(heading, "#") == "" {
			shades := []string{console.Mint, console.Iris, console.Sky, console.Amber}
			lines[i] = a.Strong(shades[min(len(heading)-1, 3)], line)
			continue
		}
		prefix := ""
		if parts := listStart.FindStringSubmatch(line); parts != nil {
			color := console.Amber
			if strings.HasSuffix(strings.ToLower(parts[2]), "[x]") {
				color = console.Mint
			}
			prefix = parts[1] + a.Strong(color, parts[2]) + parts[3]
			line = line[len(parts[0]):]
		} else if strings.HasPrefix(raw, ">") {
			prefix = line[:len(line)-len(raw)] + a.Strong(console.Iris, ">")
			line = raw[1:]
		}
		lines[i] = prefix + inline.ReplaceAllStringFunc(line, func(token string) string {
			switch token[0] {
			case '*':
				return a.Strong(console.Sand, token)
			case '\x60':
				return a.Paint(console.Amber, token)
			case '@':
				return a.Paint(console.Iris, token)
			default:
				return a.Paint(console.Sky, token)
			}
		})
	}
	return strings.Join(lines, "\n")
}
