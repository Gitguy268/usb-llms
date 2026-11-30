package engines

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gitguy268/usb-llms/internal/drive"
)

// pyengine.py is shared with LvW-harness and glyphium; change all three copies together and
// update this hash.
const pyengineSHA256 = "853b076b720d88c9c514831babc1d31ddface025595a3c36b503f6c4a0f2695f"

func TestPyengineIsTheSharedCopy(t *testing.T) {
	// Windows checkouts may turn LF into CRLF; the copies are compared as LF text.
	sum := sha256.Sum256(bytes.ReplaceAll(pyengine, []byte("\r\n"), []byte("\n")))
	if got := hex.EncodeToString(sum[:]); got != pyengineSHA256 {
		t.Fatalf("pyengine.py differs from the shared copy (sha256 %s); update it in LvW-harness and glyphium too", got)
	}
}

func TestAsset(t *testing.T) {
	cases := map[[3]string]string{
		{"omni", "darwin", "arm64"}:    "omni-macos-arm64.tar.gz",
		{"omni", "linux", "arm64"}:     "omni-linux-arm64.tar.gz",
		{"shimmy", "windows", "amd64"}: "shimmy-windows-x86_64.zip",
		{"shimmy", "linux", "amd64"}:   "shimmy-linux-x86_64.tar.gz",
	}
	for in, want := range cases {
		got, err := Asset(Name(in[0]), in[1], in[2])
		if err != nil || got != want {
			t.Errorf("%v: got %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := Asset(Omni, "windows", "amd64"); err == nil {
		t.Error("omni has no Windows build yet; Asset should say so")
	}
}

func TestParse(t *testing.T) {
	if n, err := Parse(" Omni "); err != nil || n != Omni {
		t.Fatal(n, err)
	}
	if _, err := Parse("vllm"); err == nil {
		t.Fatal("unknown engines are refused")
	}
}

func TestModelFilesBothLayouts(t *testing.T) {
	d := &drive.Drive{Root: t.TempDir()}
	manifest := `{"layers":[{"mediaType":"application/vnd.ollama.image.model","digest":"sha256:aaa"},{"mediaType":"application/vnd.ollama.image.projector","digest":"sha256:bbb"}]}`
	for _, p := range []string{
		filepath.Join(d.Models(), "manifests", "registry.ollama.ai", "library", "qwen3", "latest"),
		filepath.Join(d.Models(), "manifests-v2", "hf.co", "owner", "repo", "Q4_K_M"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"qwen3", "hf.co/owner/repo:Q4_K_M"} {
		g, p, err := ModelFiles(d, name)
		if err != nil {
			t.Fatal(name, err)
		}
		if filepath.Base(g) != "sha256-aaa" || filepath.Base(p) != "sha256-bbb" {
			t.Errorf("%s: %s %s", name, g, p)
		}
	}
	if _, _, err := ModelFiles(d, "missing"); err == nil {
		t.Error("a missing model is an error")
	}
}
