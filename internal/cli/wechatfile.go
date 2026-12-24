package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bowen-Xue-ac2/x_notion/internal/api"
	"github.com/Bowen-Xue-ac2/x_notion/internal/console"
	"github.com/spf13/cobra"
)

const wechatFolder = "WeChatFile"

func (a *App) inWeChatLibrary() bool {
	return !a.demo && a.client != nil && len(a.path) == 1 && !a.path[0].Container && strings.EqualFold(strings.TrimSpace(a.path[0].Title), wechatFolder)
}

var fileKey = regexp.MustCompile(`^[0-9a-f]{64}$`)
var downloadPrefix = regexp.MustCompile(`^[0-9a-f]{16}-$`)

type libraryFile struct {
	path, name string
	created    time.Time
}

func (a *App) fileRoot(c *api.Client) (string, error) {
	config, e := a.favoriteFile(c)
	if e != nil {
		return "", e
	}
	return filepath.Join(filepath.Dir(config), wechatFolder, c.SidebarKey()), nil
}
func (a *App) filePage(ctx context.Context, c *api.Client) (string, error) {
	if a.demo {
		return "", errors.New("WeChat file upload unavailable in demo")
	}
	found := ""
	cursor := ""
	for pages := 0; pages < 50; pages++ {
		items, e := a.favorites(ctx, c, cursor, true)
		if e != nil {
			return "", e
		}
		if !a.sidebarLive {
			return "", errors.New("connect live favorites with login-favorites")
		}
		for _, p := range items.Items {
			if !strings.EqualFold(strings.TrimSpace(p.Title), wechatFolder) {
				continue
			}
			id, e := api.PageID(p.ID)
			if e != nil || found != "" && found != id {
				return "", errors.New("WeChatFile favorite is ambiguous")
			}
			found = id
		}
		if items.Next == "" {
			break
		}
		if items.Next == cursor || pages == 49 {
			return "", errors.New("incomplete favorites list")
		}
		cursor = items.Next
	}
	if found == "" {
		return "", errors.New("favorite a single WeChatFile page first")
	}
	cursor = ""
	for pages := 0; pages < 50; pages++ {
		hits, e := c.Search(ctx, wechatFolder, cursor, 100, true)
		if e != nil {
			return "", e
		}
		for _, p := range hits.Items {
			if id, e := api.PageID(p.ID); e == nil && id == found && strings.EqualFold(strings.TrimSpace(p.Title), wechatFolder) {
				return id, nil
			}
		}
		if hits.Next == "" || hits.Next == cursor {
			break
		}
		cursor = hits.Next
	}
	return "", errors.New("share the exact favorite WeChatFile page with the Notion connection")
}
func localDocuments(root string) ([]libraryFile, error) {
	dirs, e := os.ReadDir(root)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var out []libraryFile
	for _, entry := range dirs {
		if !entry.IsDir() || !fileKey.MatchString(entry.Name()) {
			continue
		}
		files, e := os.ReadDir(filepath.Join(root, entry.Name()))
		if e != nil {
			return nil, e
		}
		for _, item := range files {
			if item.Type()&os.ModeSymlink != 0 || strings.HasPrefix(item.Name(), ".") || api.DocumentMIME(item.Name()) == "" {
				continue
			}
			stat, e := item.Info()
			if e != nil || !stat.Mode().IsRegular() {
				continue
			}
			out = append(out, libraryFile{filepath.Join(root, entry.Name(), item.Name()), item.Name(), stat.ModTime()})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].created.After(out[j].created) })
	return out, nil
}
func storeDownload(root, path, name string) (libraryFile, error) {
	// Only accept the regular, message-keyed download produced by x_chat.
	var item libraryFile
	base := filepath.Base(path)
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Base(filepath.Dir(path)), "downloads") || !strings.EqualFold(filepath.Base(filepath.Dir(filepath.Dir(path))), "native") || len(base) < 18 || !downloadPrefix.MatchString(base[:17]) || base[17:] != name || strings.HasPrefix(name, ".") || api.DocumentMIME(name) == "" {
		return item, errors.New("select a supported attachment with x_chat vim N")
	}
	stat, e := os.Lstat(path)
	if e != nil || !stat.Mode().IsRegular() || stat.Size() < 1 || stat.Size() > 5<<30 {
		return item, errors.New("invalid WeChat download")
	}
	in, e := os.Open(path)
	if e != nil {
		return item, e
	}
	defer in.Close()
	if e = os.MkdirAll(root, 0700); e != nil {
		return item, e
	}
	temp, e := os.CreateTemp(root, ".incoming-")
	if e != nil {
		return item, e
	}
	defer os.Remove(temp.Name())
	h := sha256.New()
	size, e := io.Copy(io.MultiWriter(temp, h), io.LimitReader(in, stat.Size()+1))
	closed := temp.Close()
	if e != nil || closed != nil || size != stat.Size() {
		return item, errors.New("WeChat file copy incomplete")
	}
	folder := filepath.Join(root, fmt.Sprintf("%x", h.Sum(nil)))
	if e = os.MkdirAll(folder, 0700); e != nil {
		return item, e
	}
	entries, e := os.ReadDir(folder)
	if e != nil {
		return item, e
	}
	for _, v := range entries {
		if v.Type().IsRegular() && !strings.HasPrefix(v.Name(), ".") && api.DocumentMIME(v.Name()) != "" {
			return libraryFile{filepath.Join(folder, v.Name()), v.Name(), time.Now()}, nil
		}
	}
	target := filepath.Join(folder, name)
	if e = os.Rename(temp.Name(), target); e != nil {
		return item, e
	}
	return libraryFile{target, name, time.Now()}, nil
}
func (item libraryFile) state() string {
	for _, k := range []string{"synced", "unconfirmed"} {
		if _, e := os.Stat(filepath.Join(filepath.Dir(item.path), "."+k)); e == nil {
			return k
		}
	}
	return "local"
}
func (item libraryFile) sync(ctx context.Context, c *api.Client, id string) error {
	dir := filepath.Dir(item.path)
	if item.state() == "synced" {
		return nil
	}
	src, e := os.Open(item.path)
	if e != nil {
		return e
	}
	defer src.Close()
	h := sha256.New()
	size, e := io.Copy(h, src)
	if e != nil || fmt.Sprintf("%x", h.Sum(nil)) != filepath.Base(dir) {
		return errors.New("local document changed, upload canceled")
	}
	if _, e = src.Seek(0, io.SeekStart); e != nil {
		return e
	}
	pending := filepath.Join(dir, ".unconfirmed")
	claim, e := os.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return errors.New("sync in progress or unconfirmed · check the Notion page before retrying")
	}
	if e = claim.Close(); e != nil {
		return e
	}
	if item.state() == "synced" {
		_ = os.Remove(pending)
		return nil
	}
	block, e := c.AttachDocument(ctx, id, item.name, src, size)
	if e != nil {
		return e
	}
	if e = os.WriteFile(pending, []byte(id+"/"+block), 0600); e != nil {
		return errors.New("upload confirmed but receipt unavailable")
	}
	return os.Rename(pending, filepath.Join(dir, ".synced"))
}
func (a *App) wechatCommand() *cobra.Command {
	return &cobra.Command{Use: "wechatfile [list | status | vim N | sync N]", Aliases: []string{"wf", "wechatfiles"}, Short: "WeChatFile · documents from x_chat", RunE: func(cmd *cobra.Command, args []string) error {
		if a.demo {
			return errors.New("WeChatFile requires a local account")
		}
		ctx := cmd.Context()
		c, e := a.service()
		if e != nil {
			return e
		}
		root, e := a.fileRoot(c)
		if e != nil {
			return e
		}
		op := "list"
		if len(args) > 0 {
			op = args[0]
		}
		if op == "status" {
			if _, e = a.filePage(ctx, c); e != nil {
				return e
			}
			fmt.Fprintln(a.Out, "WeChatFile · favorite and API page match")
			return nil
		}
		var item libraryFile
		if op == "import" && len(args) == 3 {
			item, e = storeDownload(root, args[1], args[2])
			if e != nil {
				return e
			}
		} else {
			docs, e := localDocuments(root)
			if e != nil {
				return e
			}
			if op == "ls" || op == "list" {
				fmt.Fprintln(a.Out, "  ◆ WeChatFile · wf vim N · wf sync N")
				for i, v := range docs {
					fmt.Fprintf(a.Out, "  %02d  %-12s  %s\n", i+1, v.state(), console.Safe(v.name))
				}
				if len(docs) == 0 {
					fmt.Fprintln(a.Out, "  x_chat → 3 → open N → vim 文件消息编号")
				}
				return nil
			}
			if len(args) != 2 || (op != "vim" && op != "read" && op != "sync") {
				return errors.New("wf [list | status | vim N | sync N]")
			}
			i, e := strconv.Atoi(args[1])
			if e != nil || i < 1 || i > len(docs) {
				return errors.New("choose a file from wf list")
			}
			item = docs[i-1]
		}
		var syncErr error
		if item.state() == "unconfirmed" {
			syncErr = errors.New("上次上传未确认，未重复上传")
		}
		if item.state() == "local" {
			id, e := a.filePage(ctx, c)
			if e == nil {
				e = item.sync(ctx, c, id)
			}
			syncErr = e
		}
		if op != "sync" {
			if e = vimDocument(item.path); e != nil {
				return e
			}
		}
		if syncErr != nil {
			return fmt.Errorf("WeChatFile · 本机已保留 · %w", syncErr)
		}
		fmt.Fprintln(a.Out, "WeChatFile · synced")
		return nil
	}}
}
