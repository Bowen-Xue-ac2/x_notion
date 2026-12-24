package cli

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWeChatImportIsolation(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "native", "downloads")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(base, "library")
	path := filepath.Join(dir, "abcde00123456789-示例.md")
	os.WriteFile(path, []byte("# 文档"), 0600)
	for i := 0; i < 2; i++ {
		if _, e := storeDownload(root, path, "示例.md"); e != nil {
			t.Fatal(e)
		}
	}
	items, e := localDocuments(root)
	if e != nil || len(items) != 1 {
		t.Fatal("not idempotent")
	}
	os.WriteFile(filepath.Join(filepath.Dir(items[0].path), ".unconfirmed"), nil, 0600)
	if e := items[0].sync(context.Background(), nil, ""); e == nil {
		t.Fatal("unknown write retried")
	}
	if _, e = storeDownload(root, path, "another.md"); e == nil {
		t.Fatal("mismatched name")
	}
}
func TestReadableWord(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "example.docx")
	stream, _ := os.Create(path)
	z := zip.NewWriter(stream)
	f, _ := z.Create("word/document.xml")
	_, _ = f.Write([]byte(`<document><p><t>第一行</t></p><p><t>Text</t></p></document>`))
	z.Close()
	stream.Close()
	preview, ft, cleanup, e := documentReader(path)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(preview)
	cleanup()
	if ft != "text" || !strings.Contains(string(raw), "第一行\nText") {
		t.Fatal("text extraction")
	}
	if _, e = os.Stat(preview); !os.IsNotExist(e) {
		t.Fatal("stale temporary text")
	}
	clx := make([]byte, 21)
	clx[0] = 2
	le := binary.LittleEndian
	le.PutUint32(clx[1:], 16)
	le.PutUint32(clx[9:], 2)
	if got, e := pieceText([]byte{0x2d, 0x4e, 0x87, 0x65}, clx, 2); e != nil || got != "中文" {
		t.Fatal("UTF-16 Word text")
	}
	if _, e := pieceText([]byte{1}, clx, 2); e == nil {
		t.Fatal("corrupt document")
	}
}
