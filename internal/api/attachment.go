package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// WeChat imports are limited to Notion document types that have a local
// reader. The MIME is pinned, independent of Windows file associations.
var DocumentTypes = map[string]string{
	".md": "text/markdown", ".markdown": "text/markdown", ".txt": "text/plain",
	".csv": "text/csv", ".tsv": "text/tab-separated-values", ".json": "application/json",
	".html": "text/html", ".htm": "text/html", ".xml": "application/xml",
	".doc": "application/msword", ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".rtf": "application/rtf", ".yaml": "text/yaml", ".yml": "text/yaml",
	".css": "text/css", ".js": "application/javascript", ".py": "text/x-python",
	".ics": "text/calendar", ".odt": "application/vnd.oasis.opendocument.text",
}

func DocumentMIME(name string) string {
	if len(name) > 255 || name != filepath.Base(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:\x00") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ""
	}
	return DocumentTypes[strings.ToLower(filepath.Ext(name))]
}

type upload struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (c *Client) sendPart(ctx context.Context, id, name, typ string, n int, src io.Reader, size int64) error {
	var buf bytes.Buffer
	multi := multipart.NewWriter(&buf)
	if n > 0 {
		if e := multi.WriteField("part_number", strconv.Itoa(n)); e != nil {
			return e
		}
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": name}))
	h.Set("Content-Type", typ)
	part, e := multi.CreatePart(h)
	if e != nil {
		return e
	}
	if _, e = io.CopyN(part, src, size); e != nil {
		return errors.New("file changed during upload")
	}
	if e = multi.Close(); e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", base+"/file_uploads/"+id+"/send", &buf)
	if e != nil {
		return errors.New("invalid upload request")
	}
	headers(req)
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", multi.FormDataContentType())
	hclient := *c.http
	hclient.Timeout = 2 * time.Minute
	resp, e := hclient.Do(req)
	if e != nil {
		return errors.New("Notion upload unconfirmed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Notion file HTTP %d", resp.StatusCode)
	}
	var r upload
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r) != nil || r.ID != id || n == 0 && r.Status != "uploaded" || r.Status == "failed" {
		return errors.New("invalid Notion upload receipt")
	}
	return nil
}

// AttachDocument uploads once, then references the upload by ID in a file
// block. A lost append receipt must be reconciled before another attempt.
func (c *Client) AttachDocument(ctx context.Context, page, name string, src io.Reader, size int64) (string, error) {
	id, e := PageID(page)
	if e != nil {
		return "", e
	}
	typ := DocumentMIME(name)
	if size <= 0 || size > 5<<30 || typ == "" {
		return "", errors.New("unsupported document type, name or size")
	}
	init := map[string]any{"filename": name, "content_type": typ, "mode": "single_part"}
	const chunk int64 = 10 << 20
	parts := 0
	if size > 20<<20 {
		parts = int((size + chunk - 1) / chunk)
		init["number_of_parts"] = parts
		init["mode"] = "multi_part"
	}
	var u upload
	if e = c.request(ctx, "POST", base+"/file_uploads", init, &u); e != nil {
		return "", e
	}
	if _, e = PageID(u.ID); e != nil {
		return "", errors.New("invalid upload identifier")
	}
	if parts == 0 {
		e = c.sendPart(ctx, u.ID, name, typ, 0, src, size)
	} else {
		for n := 1; n <= parts; n++ {
			count := min(size, chunk)
			if e = c.sendPart(ctx, u.ID, name, typ, n, src, count); e != nil {
				break
			}
			size -= count
		}
		if e == nil {
			var done upload
			e = c.request(ctx, "POST", base+"/file_uploads/"+u.ID+"/complete", map[string]any{}, &done)
			if e == nil && (done.ID != u.ID || done.Status != "uploaded") {
				e = errors.New("incomplete multipart upload")
			}
		}
	}
	if e != nil {
		return "", e
	}
	file := map[string]any{"name": name, "type": "file_upload", "file_upload": map[string]any{"id": u.ID}}
	block := map[string]any{"object": "block", "type": "file", "file": file}
	var answer struct {
		Results []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"results"`
	}
	if err := c.request(ctx, "PATCH", base+"/blocks/"+id+"/children", map[string]any{"children": []any{block}}, &answer); err != nil {
		return "", err
	}
	if len(answer.Results) != 1 || answer.Results[0].Type != "file" || answer.Results[0].ID == "" {
		return "", errors.New("Notion append unconfirmed")
	}
	return answer.Results[0].ID, nil
}
