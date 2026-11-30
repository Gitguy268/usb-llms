package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

// inlineProtocol says how this terminal draws pictures: iTerm2's escape code (iTerm2, WezTerm) or
// kitty's graphics protocol (kitty, Ghostty, Konsole), or "" when it can't or output isn't a
// terminal. USB_LLMS_INLINE_IMAGES=0 turns it off. The idea comes from tech-thinker/eyez (GPL-3.0);
// no code from it.
func inlineProtocol(getenv func(string) string) string {
	if getenv("USB_LLMS_INLINE_IMAGES") == "0" {
		return ""
	}
	switch {
	case getenv("TERM_PROGRAM") == "iTerm.app" || getenv("TERM_PROGRAM") == "WezTerm":
		return "iterm"
	case getenv("KITTY_WINDOW_ID") != "" || getenv("TERM") == "xterm-kitty" || getenv("TERM_PROGRAM") == "ghostty" || getenv("KONSOLE_VERSION") != "":
		return "kitty"
	}
	return ""
}

// inlineSequence is the escape sequence that draws a PNG about cols characters wide.
func inlineSequence(png []byte, protocol string, cols int) string {
	b64 := base64.StdEncoding.EncodeToString(png)
	if protocol == "iterm" {
		return fmt.Sprintf("\x1b]1337;File=inline=1;width=%d;preserveAspectRatio=1;size=%d:%s\a\n", cols, len(png), b64)
	}
	var b strings.Builder
	for i := 0; i < len(b64); i += 4096 {
		end := min(i+4096, len(b64))
		more := 0
		if end < len(b64) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Gf=100,a=T,c=%d,m=%d;%s\x1b\\", cols, more, b64[i:end])
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, b64[i:end])
		}
	}
	return b.String() + "\n"
}

// showInline draws a PNG result in the terminal when it can.
func showInline(path string) {
	if !strings.HasSuffix(strings.ToLower(path), ".png") {
		return
	}
	if st, err := os.Stdout.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return
	}
	protocol := inlineProtocol(os.Getenv)
	if protocol == "" {
		return
	}
	if raw, err := os.ReadFile(path); err == nil {
		fmt.Print(inlineSequence(raw, protocol, 40))
	}
}
