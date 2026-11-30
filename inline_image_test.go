package main

import (
	"strings"
	"testing"
)

func TestInlineImage(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if p := inlineProtocol(env(map[string]string{"TERM_PROGRAM": "iTerm.app"})); p != "iterm" {
		t.Fatal(p)
	}
	if p := inlineProtocol(env(map[string]string{"TERM": "xterm-kitty"})); p != "kitty" {
		t.Fatal(p)
	}
	if p := inlineProtocol(env(map[string]string{"TERM_PROGRAM": "iTerm.app", "USB_LLMS_INLINE_IMAGES": "0"})); p != "" {
		t.Fatal(p)
	}
	png := []byte{0x89, 'P', 'N', 'G', 1, 2, 3}
	if s := inlineSequence(png, "iterm", 40); !strings.HasPrefix(s, "\x1b]1337;File=inline=1;") {
		t.Fatal(s)
	}
	if s := inlineSequence(png, "kitty", 40); !strings.HasPrefix(s, "\x1b_Gf=100,a=T,c=40,m=0;") {
		t.Fatal(s)
	}
}
