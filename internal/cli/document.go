package cli

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/richardlehane/mscfb"
)

const maxPreview = 32 << 20

var unsupportedWord = errors.New("cannot preview this Word document · original kept in WeChatFile")

func xmlDocument(path, entry string) (string, error) {
	z, e := zip.OpenReader(path)
	if e != nil {
		return "", unsupportedWord
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != entry {
			continue
		}
		if f.UncompressedSize64 > maxPreview {
			return "", errors.New("document preview exceeds 32 MiB")
		}
		src, e := f.Open()
		if e != nil {
			return "", unsupportedWord
		}
		defer src.Close()
		d := xml.NewDecoder(io.LimitReader(src, maxPreview+1))
		var buf strings.Builder
		var inText bool
		odt := entry == "content.xml"
		for {
			token, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				return "", unsupportedWord
			}
			switch v := token.(type) {
			case xml.StartElement:
				switch v.Name.Local {
				case "t":
					inText = true
				case "br", "line-break":
					buf.WriteByte('\n')
				case "tab":
					buf.WriteByte('\t')
				}
			case xml.EndElement:
				switch v.Name.Local {
				case "t":
					inText = false
				case "p", "h":
					buf.WriteByte('\n')
				case "tc":
					buf.WriteByte('\t')
				}
			case xml.CharData:
				if inText || odt {
					buf.Write(v)
				}
			}
		}
		return buf.String(), nil
	}
	return "", unsupportedWord
}

// Read the main text story in Word 97–2003 files. Never execute macros,
// hydrate external relationships, or open password-protected documents.
func binaryDocument(path string) (text string, err error) {
	defer func() {
		if recover() != nil {
			text = ""
			err = unsupportedWord
		}
	}()
	src, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer src.Close()
	stat, e := src.Stat()
	if e != nil || stat.Size() > maxPreview*2 {
		return "", unsupportedWord
	}
	file, e := mscfb.New(src)
	if e != nil {
		return "", unsupportedWord
	}
	parts := map[string][]byte{}
	for {
		item, e := file.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", unsupportedWord
		}
		if item.Name != "WordDocument" && item.Name != "0Table" && item.Name != "1Table" {
			continue
		}
		if _, exists := parts[item.Name]; exists || item.Size < 0 || item.Size > maxPreview {
			return "", unsupportedWord
		}
		chunk, e := io.ReadAll(io.LimitReader(item, maxPreview+1))
		if e != nil || len(chunk) > maxPreview {
			return "", unsupportedWord
		}
		parts[item.Name] = chunk
	}
	word := parts["WordDocument"]
	le := binary.LittleEndian
	if len(word) < 0x1aa || le.Uint16(word) != 0xa5ec || le.Uint16(word[10:])&0x8100 != 0 {
		return "", unsupportedWord
	}
	table := "0Table"
	if le.Uint16(word[10:])&0x0200 != 0 {
		table = "1Table"
	}
	pos, n := int(le.Uint32(word[0x1a2:])), int(le.Uint32(word[0x1a6:]))
	end := int(le.Uint32(word[76:]))
	if pos+n > len(parts[table]) || n < 5 || end > maxPreview {
		return "", unsupportedWord
	}
	return pieceText(word, parts[table][pos:pos+n], end)
}
func pieceText(doc, clx []byte, end int) (string, error) {
	le := binary.LittleEndian
	for len(clx) >= 3 && clx[0] == 1 {
		n := 3 + int(le.Uint16(clx[1:]))
		if n > len(clx) {
			return "", unsupportedWord
		}
		clx = clx[n:]
	}
	if len(clx) < 5 || clx[0] != 2 {
		return "", unsupportedWord
	}
	n := int(le.Uint32(clx[1:]))
	if n > len(clx)-5 || n < 16 || (n-4)%12 != 0 {
		return "", unsupportedWord
	}
	pieces := (n - 4) / 12
	data := clx[5 : 5+n]
	if pieces > 1_000_000 || end < 0 || end > maxPreview || le.Uint32(data) != 0 {
		return "", unsupportedWord
	}
	buf := []uint16{}
	for i := 0; i < pieces; i++ {
		start := int(le.Uint32(data[i*4:]))
		stop := min(int(le.Uint32(data[i*4+4:])), end)
		if start >= end {
			break
		}
		if start != len(buf) || stop < start || stop > maxPreview {
			return "", unsupportedWord
		}
		offset := (pieces+1)*4 + i*8 + 2
		code := le.Uint32(data[offset:])
		fc := int(code & 0x3fffffff)
		if code&0x40000000 != 0 {
			fc /= 2
			if fc+stop-start > len(doc) {
				return "", unsupportedWord
			}
			for _, b := range doc[fc : fc+stop-start] {
				buf = append(buf, uint16(b))
			}
		} else {
			if fc+(stop-start)*2 > len(doc) {
				return "", unsupportedWord
			}
			for k := 0; k < stop-start; k++ {
				buf = append(buf, le.Uint16(doc[fc+2*k:]))
			}
		}
	}
	if len(buf) != end {
		return "", unsupportedWord
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\v', '\f':
			return '\n'
		case 7:
			return '\t'
		}
		if r < 32 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, string(utf16.Decode(buf))), nil
}
func documentReader(path string) (string, string, func(), error) {
	empty := func() {}
	ext := strings.ToLower(filepath.Ext(path))
	var content string
	var e error
	switch ext {
	case ".docx":
		content, e = xmlDocument(path, "word/document.xml")
	case ".odt":
		content, e = xmlDocument(path, "content.xml")
	case ".doc":
		f, err := os.Open(path)
		if err != nil {
			return "", "", empty, err
		}
		var mark [5]byte
		_, _ = io.ReadFull(f, mark[:])
		_ = f.Close()
		if bytes.Equal(mark[:], []byte("{\\rtf")) {
			return path, "rtf", empty, nil
		}
		content, e = binaryDocument(path)
	default:
		ft := map[string]string{".md": "markdown", ".markdown": "markdown", ".json": "json", ".yaml": "yaml", ".yml": "yaml", ".htm": "html", ".html": "html", ".xml": "xml", ".py": "python", ".css": "css", ".js": "javascript", ".rtf": "rtf", ".ics": "icalendar", ".csv": "csv", ".tsv": "csv"}[ext]
		if ft == "" {
			ft = "text"
		}
		return path, ft, empty, nil
	}
	if e != nil {
		return "", "", empty, e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".read-*.txt")
	if e != nil {
		return "", "", empty, e
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	_, e = io.WriteString(f, content)
	closed := f.Close()
	if e != nil || closed != nil {
		cleanup()
		return "", "", empty, unsupportedWord
	}
	return f.Name(), "text", cleanup, nil
}
func vimDocument(path string) error {
	file, ft, clean, e := documentReader(path)
	if e != nil {
		return e
	}
	defer clean()
	exe := filepath.Join(os.Getenv("ProgramFiles"), "Git", "usr", "bin", "vim.exe")
	if _, e = os.Stat(exe); e != nil {
		exe, e = exec.LookPath("vim")
		if e != nil {
			return errors.New("Git Vim unavailable")
		}
	}
	args := []string{"-R", "-M", "-n", "-i", "NONE", "-u", "NONE", "-U", "NONE", "--noplugin", "--cmd", "set secure nomodeline noswapfile nobackup noundofile encoding=utf-8 shortmess+=FI", "-c", "setlocal wrap linebreak number nofoldenable"}
	if os.Getenv("NO_COLOR") == "" {
		args = append(args, "-c", "syntax on", "-c", "set background=dark", "-c", "colorscheme desert")
	}
	args = append(args, "-c", "setlocal filetype="+ft, "--", filepath.ToSlash(file))
	cmd := exec.Command(exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if cmd.Run() != nil {
		return errors.New("Git Vim could not open the saved document")
	}
	return nil
}
