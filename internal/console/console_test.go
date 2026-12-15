package console

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestSplitAndLoop(t *testing.T) {
	cmd := `one 'two words' "" "three \"四\"" C:\test\dir`
	want := []string{"one", "two words", "", "three \"四\"", `C:\test\dir`}
	var got []string
	s := Streams{In: strings.NewReader(cmd + "\nexit\nnever\n")}
	if err := s.Loop(nil, nil, func(args []string) error { got = append(got, args...); return nil }); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, %v", got, err)
	}
	if _, err := Split("unterminated '"); err == nil {
		t.Fatal("broken quoting allowed")
	}
	if Safe("hello\x1b]2;x\a\n\t\u202e") != "hello]2;x\n\t" {
		t.Fatal("terminal control character escaped filtering")
	}
	if s.Paint("81", "value") != "value" {
		t.Fatal("ANSI in plain output")
	}
}

func TestLoginChecksBeforeStorage(t *testing.T) {
	var buf bytes.Buffer
	s := Streams{TTY: true, Out: &buf, Err: &buf, ReadSecret: func() (string, error) { return "dummy-value", nil }}
	writes := 0
	k := Credentials{Env: func(string) string { return "" }, Set: func(service, id, token string) error {
		if service != "x_notion" || id != "test" || token != "dummy-value" {
			t.Fatal("storage binding")
		}
		writes++
		return nil
	}}
	reject := errors.New("rejected")
	if err := k.Login(s, "test", "VAR", func(string) error { return reject }); !errors.Is(err, reject) || writes != 0 {
		t.Fatal("saved rejected token")
	}
	if err := k.Login(s, "test", "VAR", func(string) error { return nil }); err != nil || writes != 1 {
		t.Fatal("missing save")
	}
	if strings.Contains(buf.String(), "dummy-value") {
		t.Fatal("credential echoed")
	}
	k.Env = func(string) string { return "override" }
	if err := k.Login(s, "test", "VAR", nil); err == nil || writes != 1 {
		t.Fatal("login hid an override")
	}
	if tok, err := k.Token("test", "VAR"); err != nil || tok != "override" {
		t.Fatal("environment token not selected")
	}
}
