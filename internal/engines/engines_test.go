package engines

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gitguy268/usb-llms/internal/drive"
)

// pyengine.py is shared with LvW-harness and glyphium; change all three copies together and
// update this hash.
const pyengineSHA256 = "3654fd7867e1da2a45fb5c54ff543128a1fba844b076df987a9bf1b6f281a105"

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
		{"brutal", "darwin", "arm64"}:  "brutal-llm-macos-arm64.tar.gz",
		{"brutal", "windows", "amd64"}: "brutal-llm-windows-x86_64.zip",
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

func TestColibriAndMistralrsArePinned(t *testing.T) {
	for _, n := range []Name{Colibri, Mistralrs} {
		for _, p := range [][2]string{{"darwin", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"}} {
			name, err := Asset(n, p[0], p[1])
			if err != nil {
				t.Fatal(n, p, err)
			}
			if len(pinned[name]) != 64 {
				t.Errorf("%s has no pinned sha256", name)
			}
		}
	}
	if _, err := Asset(Mistralrs, "darwin", "amd64"); err == nil {
		t.Error("mistral.rs has no Intel Mac build")
	}
}

func TestOwnModelEngines(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"qwen3.8-flash"},{"id":"mlx-community/Llama-3.2-1B"}]}`))
	}))
	defer srv.Close()
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	old := ports[Exo]
	ports[Exo] = port
	defer func() { ports[Exo] = old }()

	d := &drive.Drive{Root: t.TempDir()}
	if err := os.MkdirAll(filepath.Dir(d.ConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(d, Exo, "ignored"); err == nil || !strings.Contains(err.Error(), "qwen3.8-flash, mlx-community/Llama-3.2-1B") {
		t.Fatalf("no model id: want the list of ids, got %v", err)
	}
	cfg, _ := d.LoadConfig()
	cfg.EngineModel = "nope"
	_ = d.SaveConfig(cfg)
	if _, err := Ensure(d, Exo, ""); err == nil || !strings.Contains(err.Error(), `no model "nope"`) {
		t.Fatalf("unknown id: got %v", err)
	}
	cfg.EngineModel = "mlx-community/Llama-3.2-1B"
	_ = d.SaveConfig(cfg)
	s, err := Ensure(d, Exo, "")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "mlx-community/Llama-3.2-1B" || s.URL() != fmt.Sprintf("http://127.0.0.1:%d/v1", port) {
		t.Errorf("got %+v", s)
	}
	if _, ok := Running(d, Exo); !ok {
		t.Error("a connected exo counts as running")
	}
	if err := Stop(d, Exo); err != nil {
		t.Fatal(err)
	}
	if _, err := http.Get(srv.URL); err != nil {
		t.Error("Stop must leave exo itself alone")
	}
}

func TestModelFilesStaysOnTheDrive(t *testing.T) {
	for _, m := range []string{"a:../../../../../x", "../../../x/y:z", "a/b:../../../../../x"} {
		if _, _, err := ModelFiles(&drive.Drive{Root: t.TempDir()}, m); err == nil || !strings.Contains(err.Error(), "invalid model name") {
			t.Errorf("%q: %v", m, err)
		}
	}
}
