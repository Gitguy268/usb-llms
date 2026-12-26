// Package engines runs downloaded models on engines other than Ollama: omni.cpp, shimmy (Rust),
// brutal-llm (Rust), a Python engine (llama-cpp-python, faster-whisper and the Monty sandbox), colibri and mistral.rs.
// They read the same GGUF files Ollama keeps on the drive, so a model is stored once whichever
// engine runs it. Strata, exo and ktransformers run only their own models: usb-llms starts a
// Strata installed on the computer, or connects to exo and ktransformers, and uses the model id
// set with `usb-llms engine use NAME ID`.
package engines

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gitguy268/usb-llms/internal/drive"
	"github.com/Gitguy268/usb-llms/internal/engine"
	"github.com/Gitguy268/usb-llms/internal/netguard"
	"github.com/Gitguy268/usb-llms/internal/webui"
)

// Name is a chat engine. "ollama" is the default and lives in package engine.
type Name string

const (
	Ollama Name = "ollama"
	Omni   Name = "omni"
	Shimmy Name = "shimmy"
	Python Name = "python"
	// Colibri streams very large MoE GGUFs from disk; its `coli` launcher is a Python script.
	Colibri   Name = "colibri"
	Mistralrs Name = "mistralrs"
	Brutal    Name = "brutal"
	// Strata, Exo and KT have their own model catalogs.
	Strata Name = "strata"
	Exo    Name = "exo"
	KT     Name = "kt"
)

// All lists the engines in the order menus show them.
var All = []Name{Ollama, Omni, Shimmy, Python, Colibri, Mistralrs, Brutal, Strata, Exo, KT}

// Extra are the engines this package runs.
var Extra = []Name{Omni, Shimmy, Python, Colibri, Mistralrs, Brutal, Strata, Exo, KT}

// Ports, after usb-llms' own 11435 (engine) to 11440 (music). Exo and KT are their own defaults.
var ports = map[Name]int{Omni: 11441, Shimmy: 11442, Python: 11443, Colibri: 11444, Mistralrs: 11445, Strata: 11446, Brutal: 11447, Exo: 52415, KT: 30000}

// OwnModels says the engine runs only its own models, picked by id; it never gets a file.
func OwnModels(n Name) bool { return n == Strata || n == Exo || n == KT }

// attachOnly engines are started by the user; usb-llms only connects to them.
func attachOnly(n Name) bool { return n == Exo || n == KT }

const (
	omniRepo      = "Gitguy268/omni.cpp"
	omniTag       = "latest"
	shimmyRepo    = "Michael-A-Kuykendall/shimmy"
	shimmyTag     = "v2.6.7"
	colibriRepo   = "JustVugg/colibri"
	colibriTag    = "v2.4.0"
	mistralrsRepo = "EricLBuehler/mistral.rs"
	mistralrsTag  = "v0.9.5"
	brutalRepo    = "Gitguy268/brutal-llm"
	brutalTag     = "v0.3.1"
	montyPin      = "pydantic-monty==1.7.0"
	contextLen    = 8192
)

// pinned holds the sha256 of each colibri and mistral.rs download, checked on top of GitHub's digest.
var pinned = map[string]string{
	"colibri-v2.4.0-macos-arm64.tar.gz":              "987a337afdf6de744b5d47ca641457ae0431c8347b12bd51aed3fc9a9f0369ef",
	"colibri-v2.4.0-linux-x86_64.tar.gz":             "0391c357e8100bdc45c31dfa90aca9968a8012fd359171c6fd174b49ce105a76",
	"colibri-v2.4.0-linux-aarch64.tar.gz":            "42c12f1617d7b97e688c2f04a562769508c0fdaf6c65eca34103ecc6df84c3c8",
	"colibri-v2.4.0-windows-x86_64.zip":              "7ca472458bb8770c10f3cc6aebda528a9af97e92fc5dcce2c547a831612a5bd0",
	"mistralrs-metal-aarch64-apple-darwin.tar.gz":    "dcfb2e6c43692e391e3bfa8a0f1e3140447a492d5af0ae00731476eb67641815",
	"mistralrs-cpu-x86_64-unknown-linux-gnu.tar.gz":  "9b542da90b6541abd599ff275e3246fa6e144885bdcd67d1f0aefdba1729f7b5",
	"mistralrs-cpu-aarch64-unknown-linux-gnu.tar.gz": "760f10bf201a1b26ce6b1caa6cd9f09b091f7ba3252af40493975ab50312ec1a",
	"mistralrs-cpu-x86_64-pc-windows-msvc.zip":       "64d567c299a5c97ef265aa0362649aafb968af47706810df640f74fe8ea4702a",
}

//go:embed pyengine.py
var pyengine []byte

// About says what an engine is, for menus.
func About(n Name) string {
	switch n {
	case Omni:
		return "omni.cpp: GGUF and ONNX, MLX on Apple silicon"
	case Shimmy:
		return "shimmy " + shimmyTag + " (Rust); tested by its authors on Qwen3 and Llama 3.2"
	case Python:
		return "Python: llama-cpp-python, faster-whisper, Monty sandbox"
	case Colibri:
		return "colibri " + colibriTag + ": big MoE GGUFs streamed from disk (needs Python 3; libomp on macOS)"
	case Mistralrs:
		return "mistral.rs " + mistralrsTag + " (Rust), GGUF"
	case Brutal:
		return "brutal-llm " + brutalTag + " (Rust): Llama, Qwen and some MoE GGUFs; no pictures or tools"
	case Strata:
		return "Strata: its own Qwen packs, from a strata installed on this computer"
	case Exo:
		return "exo: connects to the exo app on 127.0.0.1:52415"
	case KT:
		return "ktransformers: connects to its server on 127.0.0.1:30000 (Linux + NVIDIA)"
	}
	return "Ollama (the default)"
}

// Parse accepts an engine name.
func Parse(s string) (Name, error) {
	for _, n := range All {
		if string(n) == strings.ToLower(strings.TrimSpace(s)) {
			return n, nil
		}
	}
	return "", fmt.Errorf("unknown engine %q; choose ollama, omni, shimmy, python, colibri, mistralrs, brutal, strata, exo or kt", s)
}

// Current is the engine the drive's config chooses.
func Current(d *drive.Drive) Name {
	cfg, _ := d.LoadConfig()
	if n, err := Parse(cfg.Engine); err == nil {
		return n
	}
	return Ollama
}

// Dir is where an engine lives on the drive for this machine.
func Dir(d *drive.Drive, n Name) string { return filepath.Join(d.Engine(), string(n)) }

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func venvPython(d *drive.Drive) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(Dir(d, Python), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(Dir(d, Python), "venv", "bin", "python")
}

// Binary returns the engine's program on the drive, if it is installed. Strata's is the one
// installed on this computer; exo and ktransformers have none and count as there.
func Binary(d *drive.Drive, n Name) (string, bool) {
	switch n {
	case Exo, KT:
		return "", true
	case Strata:
		p := findStrata()
		return p, p != ""
	}
	program := exe(string(n))
	switch n {
	case Colibri:
		program = "coli"
	case Brutal:
		program = exe("brutal-llm")
	}
	if n == Python {
		if _, err := os.Stat(filepath.Join(Dir(d, Python), "ready")); err != nil {
			return "", false
		}
		return venvPython(d), true
	}
	hit := ""
	_ = filepath.WalkDir(Dir(d, n), func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() && e.Name() == program {
			hit = p
			return filepath.SkipAll
		}
		return nil
	})
	return hit, hit != ""
}

func findStrata() string {
	if p, err := exec.LookPath("strata"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil { // where Strata's install.sh puts it
		if p := filepath.Join(home, ".local", "bin", exe("strata")); exists(p) {
			return p
		}
	}
	return ""
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// findPython is a Python 3 for colibri's `coli`: the computer's, or the drive's Python engine.
func findPython(d *drive.Drive) string {
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	if p, ok := Binary(d, Python); ok {
		return p
	}
	return ""
}

// Needs says what this computer lacks to run an engine, or "".
func Needs(d *drive.Drive, n Name) string {
	switch n {
	case Colibri:
		if findPython(d) == "" {
			return "Python 3 (colibri's launcher is a Python script; `usb-llms engine install python` also works)"
		}
		if runtime.GOOS == "darwin" && !exists("/opt/homebrew/opt/libomp/lib/libomp.dylib") && !exists("/usr/local/opt/libomp/lib/libomp.dylib") {
			return "libomp: run `brew install libomp` once on this Mac"
		}
	case Strata:
		if findStrata() == "" {
			return "Strata, installed on this computer from https://github.com/Niko1221/Strata"
		}
	}
	return ""
}

// Asset picks the release file for this machine.
func Asset(n Name, goos, goarch string) (string, error) {
	switch {
	case n == Colibri && goos == "darwin" && goarch == "arm64":
		return "colibri-v2.4.0-macos-arm64.tar.gz", nil
	case n == Colibri && goos == "linux" && goarch == "amd64":
		return "colibri-v2.4.0-linux-x86_64.tar.gz", nil
	case n == Colibri && goos == "linux" && goarch == "arm64":
		return "colibri-v2.4.0-linux-aarch64.tar.gz", nil
	case n == Colibri && goos == "windows" && goarch == "amd64":
		return "colibri-v2.4.0-windows-x86_64.zip", nil
	case n == Mistralrs && goos == "darwin" && goarch == "arm64":
		return "mistralrs-metal-aarch64-apple-darwin.tar.gz", nil
	case n == Mistralrs && goos == "linux" && goarch == "amd64":
		return "mistralrs-cpu-x86_64-unknown-linux-gnu.tar.gz", nil
	case n == Mistralrs && goos == "linux" && goarch == "arm64":
		return "mistralrs-cpu-aarch64-unknown-linux-gnu.tar.gz", nil
	case n == Mistralrs && goos == "windows" && goarch == "amd64":
		return "mistralrs-cpu-x86_64-pc-windows-msvc.zip", nil
	case n == Brutal && goos == "darwin" && goarch == "arm64":
		return "brutal-llm-macos-arm64.tar.gz", nil
	case n == Brutal && goos == "linux" && goarch == "amd64":
		return "brutal-llm-linux-x86_64.tar.gz", nil
	case n == Brutal && goos == "windows" && goarch == "amd64":
		return "brutal-llm-windows-x86_64.zip", nil
	case n == Omni && goos == "darwin" && goarch == "arm64":
		return "omni-macos-arm64.tar.gz", nil
	case n == Omni && goos == "linux" && goarch == "amd64":
		return "omni-linux-x86_64.tar.gz", nil
	case n == Omni && goos == "linux" && goarch == "arm64":
		return "omni-linux-arm64.tar.gz", nil
	case n == Shimmy && goos == "darwin" && goarch == "arm64":
		return "shimmy-macos-arm64.tar.gz", nil
	case n == Shimmy && goos == "linux" && goarch == "amd64":
		return "shimmy-linux-x86_64.tar.gz", nil
	case n == Shimmy && goos == "linux" && goarch == "arm64":
		return "shimmy-linux-arm64.tar.gz", nil
	case n == Shimmy && goos == "windows" && goarch == "amd64":
		return "shimmy-windows-x86_64.zip", nil
	}
	return "", fmt.Errorf("%s has no build for %s/%s", n, goos, goarch)
}

type ghAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
}

// Install puts an engine on the drive for this machine. Release files are checked against the
// sha256 digest GitHub publishes for them, and colibri and mistral.rs also against sums pinned here.
func Install(ctx context.Context, d *drive.Drive, client *http.Client, n Name, out io.Writer, progress func(done, total int64)) error {
	if !d.Online() {
		return netguard.ErrOffline
	}
	if n == Python {
		return installPython(ctx, d, client, out)
	}
	var repo, tag string
	switch n {
	case Omni:
		repo, tag = omniRepo, omniTag
	case Shimmy:
		repo, tag = shimmyRepo, shimmyTag
	case Colibri:
		repo, tag = colibriRepo, colibriTag
	case Mistralrs:
		repo, tag = mistralrsRepo, mistralrsTag
	case Brutal:
		repo, tag = brutalRepo, brutalTag
	case Strata:
		return errors.New("Strata installs itself on the computer (it is an app with its own updates): get it from https://github.com/Niko1221/Strata")
	default:
		return fmt.Errorf("%s isn't installed by usb-llms: start its server yourself and usb-llms connects to it", n)
	}
	name, err := Asset(n, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+repo+"/releases/tags/"+tag, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("GitHub answered %d for %s %s", res.StatusCode, repo, tag)
	}
	var rel struct {
		Assets []ghAsset `json:"assets"`
	}
	if err := json.NewDecoder(res.Body).Decode(&rel); err != nil {
		return err
	}
	var a *ghAsset
	for i := range rel.Assets {
		if rel.Assets[i].Name == name {
			a = &rel.Assets[i]
		}
	}
	if a == nil {
		return fmt.Errorf("%s %s has no %s", repo, tag, name)
	}
	want, ok := strings.CutPrefix(a.Digest, "sha256:")
	if pin, isPinned := pinned[name]; isPinned {
		if ok && want != pin {
			return fmt.Errorf("%s on GitHub no longer matches the checksum pinned in usb-llms; not installing it", name)
		}
		want, ok = pin, true
	}
	if !ok {
		return fmt.Errorf("GitHub gave no checksum for %s; not installing it", name)
	}
	if err := os.MkdirAll(d.Tmp(), 0o755); err != nil {
		return err
	}
	archive := filepath.Join(d.Tmp(), name)
	defer os.Remove(archive)
	fmt.Fprintf(out, "Downloading %s…\n", name)
	if err := engine.Download(ctx, client, a.URL, archive, progress); err != nil {
		return err
	}
	got, err := engine.HashFile(archive)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", name, got, want)
	}
	dest := Dir(d, n)
	tmp := dest + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := engine.Unpack(archive, tmp); err != nil {
		return err
	}
	_ = os.RemoveAll(dest)
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	bin, ok := Binary(d, n)
	if !ok {
		return fmt.Errorf("the %s download has no %s program", n, exe(string(n)))
	}
	// exFAT keeps no mode bits, but other drives do.
	_ = os.Chmod(bin, 0o755)
	if n == Colibri {
		_ = os.Chmod(filepath.Join(filepath.Dir(bin), exe("colibri")), 0o755)
	}
	return nil
}

func installPython(ctx context.Context, d *drive.Drive, client *http.Client, out io.Writer) error {
	uv, err := webui.FindUV(ctx, d, client)
	if err != nil {
		return fmt.Errorf("uv: %w", err)
	}
	dir := Dir(d, Python)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, "ready"))
	env := pyEnv(d, true)
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, uv, args...)
		cmd.Env, cmd.Stdout, cmd.Stderr = env, out, out
		return cmd.Run()
	}
	fmt.Fprintln(out, "Making a Python environment on the drive…")
	if err := run("venv", "--allow-existing", "--python", "3.12", filepath.Join(dir, "venv")); err != nil {
		return err
	}
	index := "https://abetlen.github.io/llama-cpp-python/whl/cpu"
	if runtime.GOOS == "darwin" {
		index = "https://abetlen.github.io/llama-cpp-python/whl/metal"
	}
	fmt.Fprintln(out, "Installing llama-cpp-python, faster-whisper and Monty…")
	if err := run("pip", "install", "--python", venvPython(d), "--extra-index-url", index, "--only-binary", "llama-cpp-python",
		"llama-cpp-python", "faster-whisper", montyPin); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "pyengine.py"), pyengine, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "ready"), []byte(time.Now().Format(time.RFC3339)), 0o644)
}

// pyEnv keeps what Python and uv write on the drive; offline adds a dead proxy.
func pyEnv(d *drive.Drive, online bool) []string {
	env := engineEnv(d, online)
	plat := Dir(d, Python)
	return append(env,
		"UV_PYTHON_INSTALL_DIR="+filepath.Join(plat, "python"),
		"UV_PYTHON_BIN_DIR="+filepath.Join(plat, "python-bin"),
		"UV_CACHE_DIR="+filepath.Join(plat, "uv-cache"),
		"UV_LINK_MODE=copy", "UV_PYTHON_PREFERENCE=only-managed",
		"HF_HOME="+filepath.Join(plat, "hf"),
	)
}

// HasANE reports whether this computer has a Neural Engine: every Apple silicon Mac does.
func HasANE() bool { return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" }

const deadProxy = "http://127.0.0.1:9"

func engineEnv(d *drive.Drive, online bool) []string {
	var out []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(key) {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY", "VIRTUAL_ENV", "PYTHONHOME", "PYTHONPATH":
			continue
		}
		out = append(out, kv)
	}
	home := filepath.Join(d.EngineHome(), "engines")
	out = append(out, "HOME="+home, "USERPROFILE="+home, "TMPDIR="+d.Tmp(), "TEMP="+d.Tmp(), "TMP="+d.Tmp())
	if !online {
		out = append(out, "HF_HUB_OFFLINE=1", "HTTP_PROXY="+deadProxy, "HTTPS_PROXY="+deadProxy, "ALL_PROXY="+deadProxy, "NO_PROXY=localhost,127.0.0.1,::1")
	}
	return out
}

// ModelFiles finds the GGUF (and vision projector) Ollama keeps for a model on the drive.
func ModelFiles(d *drive.Drive, model string) (gguf, projector string, err error) {
	name, tag, _ := strings.Cut(model, ":")
	if tag == "" {
		tag = "latest"
	}
	parts := strings.Split(name, "/")
	var rel []string
	switch len(parts) {
	case 1:
		rel = []string{filepath.Join("registry.ollama.ai", "library", name), filepath.Join("ollama.com", "library", name)}
	case 2:
		rel = []string{filepath.Join("registry.ollama.ai", parts[0], parts[1]), filepath.Join("ollama.com", parts[0], parts[1])}
	default:
		rel = []string{filepath.Join(parts...)}
	}
	for _, r := range rel {
		if !filepath.IsLocal(filepath.Join(r, tag)) {
			return "", "", fmt.Errorf("invalid model name %q", model)
		}
	}
	for _, top := range []string{"manifests", "manifests-v2"} {
		for _, r := range rel {
			raw, err := os.ReadFile(filepath.Join(d.Models(), top, r, tag))
			if err != nil {
				continue
			}
			var m struct {
				Layers []struct {
					MediaType string `json:"mediaType"`
					Digest    string `json:"digest"`
				} `json:"layers"`
			}
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			for _, l := range m.Layers {
				blob := filepath.Join(d.Models(), "blobs", strings.Replace(l.Digest, ":", "-", 1))
				switch l.MediaType {
				case "application/vnd.ollama.image.model":
					gguf = blob
				case "application/vnd.ollama.image.projector":
					projector = blob
				}
			}
			if gguf != "" {
				return gguf, projector, nil
			}
		}
	}
	return "", "", fmt.Errorf("no GGUF file for %s on this drive (pull it first)", model)
}

// State is written to data/run/<engine>.json while an engine runs.
type State struct {
	PID      int    `json:"pid"`
	Port     int    `json:"port"`
	Model    string `json:"model"`
	ID       string `json:"id"`
	Online   bool   `json:"online"`
	Hostname string `json:"hostname"`
	ANE      bool   `json:"ane,omitempty"`
	// Ours marks a Strata usb-llms started, so only that one is stopped.
	Ours bool `json:"ours,omitempty"`
}

func statePath(d *drive.Drive, n Name) string { return filepath.Join(d.Run(), string(n)+".json") }

// URL is the engine's OpenAI-style API base, ending in /v1.
func (s State) URL() string { return fmt.Sprintf("http://127.0.0.1:%d/v1", s.Port) }

func healthPath(n Name) string {
	switch n {
	case Omni:
		return "/v1/health"
	case Python:
		return "/health"
	}
	return "/v1/models"
}

func up(port int, path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
	res, err := netguard.Local().Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// Running returns a live engine of this kind started from this drive on this machine.
func Running(d *drive.Drive, n Name) (State, bool) {
	var s State
	raw, err := os.ReadFile(statePath(d, n))
	if err != nil || json.Unmarshal(raw, &s) != nil {
		return s, false
	}
	if host, _ := os.Hostname(); host != s.Hostname || !up(s.Port, healthPath(n)) {
		return s, false
	}
	return s, true
}

// Stop ends an engine if it runs. exo and ktransformers, and a Strata usb-llms didn't start, are left alone.
func Stop(d *drive.Drive, n Name) error {
	s, ok := Running(d, n)
	defer os.Remove(statePath(d, n))
	if !ok || attachOnly(n) {
		return nil
	}
	if n == Strata {
		if p := findStrata(); p != "" && s.Ours {
			_ = exec.Command(p, "launch", "--stop").Run()
		}
		return nil
	}
	p, err := os.FindProcess(s.PID)
	if err != nil {
		return err
	}
	_ = engine.Terminate(p)
	for i := 0; i < 50 && up(s.Port, healthPath(n)); i++ {
		time.Sleep(200 * time.Millisecond)
	}
	_ = p.Kill()
	return nil
}

// Ensure starts the engine with model (an Ollama model name on the drive), or reuses it. Engines
// with their own models ignore model and use the id from the drive's config.
func Ensure(d *drive.Drive, n Name, model string) (State, error) {
	if OwnModels(n) {
		return connect(d, n)
	}
	online := d.Online()
	cfg, err := d.LoadConfig()
	if err != nil {
		return State{}, err
	}
	ane := n == Brutal && cfg.ANE && HasANE()
	if s, ok := Running(d, n); ok && s.Model == model && s.Online == online && s.ANE == ane {
		return s, nil
	}
	_ = Stop(d, n)
	bin, ok := Binary(d, n)
	if !ok {
		return State{}, fmt.Errorf("%s isn't on this drive for %s yet; run `usb-llms engine install %s` while online", n, drive.Platform(), n)
	}
	if need := Needs(d, n); need != "" {
		return State{}, fmt.Errorf("%s needs %s", n, need)
	}
	gguf, proj, err := ModelFiles(d, model)
	if err != nil {
		return State{}, err
	}
	port, err := engine.FreePort(ports[n])
	if err != nil {
		return State{}, err
	}
	var args []string
	env := engineEnv(d, online)
	switch n {
	case Omni:
		args = []string{bin, "serve", "--port", strconv.Itoa(port), "--models", filepath.Dir(gguf)}
	case Shimmy:
		args = []string{bin, "serve", "--model-path", gguf, "--bind", "127.0.0.1:" + strconv.Itoa(port), "--ctx", strconv.Itoa(contextLen)}
	case Python:
		script := filepath.Join(Dir(d, Python), "pyengine.py")
		if err := os.WriteFile(script, pyengine, 0o644); err != nil {
			return State{}, err
		}
		args = []string{bin, script, "--port", strconv.Itoa(port), "--model", gguf, "--ctx", strconv.Itoa(contextLen)}
		env = pyEnv(d, online)
	case Colibri:
		// `coli import` writes the GGUF's absolute path into its folder, and a drive mounts at a
		// different path on each computer, so import at every start. It links, so it is quick.
		py := findPython(d)
		// One colibri runs at a time and is imported at each start, so one fixed folder will do.
		dir := filepath.Join(Dir(d, Colibri), "models", "current.colibri")
		_ = os.RemoveAll(dir)
		_ = os.MkdirAll(filepath.Dir(dir), 0o755)
		imp := exec.Command(py, bin, "import", gguf, "--out", dir)
		imp.Env = env
		if out, err := imp.CombinedOutput(); err != nil {
			return State{}, fmt.Errorf("colibri couldn't import %s: %v\n%s", model, err, lastLines(string(out), 5))
		}
		args = []string{py, bin, "serve", "--model", dir, "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--model-id", model}
	case Mistralrs:
		// Ollama's blobs have no .gguf name, so the format is given; mistral.rs listens on 0.0.0.0
		// unless told otherwise.
		args = []string{bin, "--token-source", "none", "serve", "--host", "127.0.0.1", "-p", strconv.Itoa(port), "--format", "gguf", "-m", filepath.Dir(gguf), "-f", filepath.Base(gguf)}
	case Brutal:
		args = []string{bin, "serve", "--model", gguf, "--port", strconv.Itoa(port), "--ctx", strconv.Itoa(contextLen)}
		if ane {
			args = append(args, "--ane")
			// Core ML looks here instead of at HOME for the folder it caches in, which would be the computer's.
			env = append(env, "CFFIXED_USER_HOME="+filepath.Join(d.EngineHome(), "engines"))
		}
	default:
		return State{}, fmt.Errorf("%s isn't started here", n)
	}
	_ = os.MkdirAll(filepath.Join(d.EngineHome(), "engines"), 0o755)
	_ = os.MkdirAll(d.Logs(), 0o755)
	logPath := filepath.Join(d.Logs(), string(n)+".log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return State{}, err
	}
	defer logFile.Close()
	d.CleanAppleFiles()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr, cmd.Dir = env, logFile, logFile, filepath.Dir(gguf)
	engine.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return State{}, err
	}
	host, _ := os.Hostname()
	s := State{PID: cmd.Process.Pid, Port: port, Model: model, ID: model, Online: online, Hostname: host, ANE: ane}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.Now().Add(3 * time.Minute)
	for !up(port, healthPath(n)) {
		select {
		case err := <-exited:
			return State{}, fmt.Errorf("%s stopped while starting (%v). Last log lines:\n%s", n, err, tail(logPath))
		case <-time.After(300 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return State{}, fmt.Errorf("%s didn't answer within 3 minutes; see %s", n, logPath)
		}
	}
	switch n {
	case Mistralrs:
		s.ID = "default" // mistral.rs's name for the model it was started with
	case Omni:
		opts := map[string]any{"ctx": contextLen}
		if proj != "" {
			opts["mmproj"] = proj
		}
		if err := postJSON(port, "/v1/load", map[string]any{"path": filepath.Base(gguf), "options": opts}); err != nil {
			_ = cmd.Process.Kill()
			return State{}, fmt.Errorf("omni couldn't load %s: %w", model, err)
		}
	case Shimmy:
		// shimmy names the model itself.
		var list struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		res, err := netguard.Local().Get(fmt.Sprintf("http://127.0.0.1:%d/v1/models", port))
		if err == nil {
			_ = json.NewDecoder(res.Body).Decode(&list)
			res.Body.Close()
			if len(list.Data) > 0 {
				s.ID = list.Data[0].ID
			}
		}
	}
	raw, _ := json.Marshal(s)
	_ = os.MkdirAll(d.Run(), 0o755)
	return s, drive.WriteFileAtomic(statePath(d, n), raw)
}

func postJSON(port int, path string, body any) error {
	raw, _ := json.Marshal(body)
	res, err := netguard.Local().Post(fmt.Sprintf("http://127.0.0.1:%d%s", port, path), "application/json", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&e)
		if e.Error.Message != "" {
			return errors.New(e.Error.Message)
		}
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return nil
}

func tail(path string) string {
	raw, _ := os.ReadFile(path)
	return lastLines(string(raw), 12)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// modelIDs lists what an engine serves, or nil if it doesn't answer.
func modelIDs(port int) []string {
	res, err := netguard.Local().Get(fmt.Sprintf("http://127.0.0.1:%d/v1/models", port))
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&list) != nil {
		return nil
	}
	ids := make([]string, 0, len(list.Data))
	for _, m := range list.Data {
		ids = append(ids, m.ID)
	}
	return ids
}

// connect uses Strata, exo or ktransformers with the model id from the drive's config. Strata is
// started if it isn't serving (never with --yes: a missing model pack is the user's download).
func connect(d *drive.Drive, n Name) (State, error) {
	cfg, _ := d.LoadConfig()
	port := ports[n]
	host, _ := os.Hostname()
	s := State{Port: port, ID: cfg.EngineModel, Model: cfg.EngineModel, Online: d.Online(), Hostname: host}
	ids := modelIDs(port)
	if ids == nil && n == Strata {
		bin := findStrata()
		if bin == "" {
			return State{}, fmt.Errorf("strata needs %s", Needs(d, Strata))
		}
		_ = os.MkdirAll(d.Logs(), 0o755)
		logPath := filepath.Join(d.Logs(), "strata.log")
		logFile, err := os.Create(logPath)
		if err != nil {
			return State{}, err
		}
		defer logFile.Close()
		cmd := exec.Command(bin, "launch", "--access", "local", "--port", strconv.Itoa(port), "--no-tui")
		cmd.Stdout, cmd.Stderr = logFile, logFile
		engine.Detach(cmd)
		if err := cmd.Start(); err != nil {
			return State{}, err
		}
		s.Ours = true
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		deadline := time.Now().Add(10 * time.Minute)
		for ids = modelIDs(port); ids == nil; ids = modelIDs(port) {
			select {
			case err := <-exited:
				if err != nil {
					return State{}, fmt.Errorf("Strata didn't start (%v). If it has no model pack yet, run `strata launch` once yourself to pick and download one. Last log lines:\n%s", err, tail(logPath))
				}
				exited = nil // `strata launch --no-tui` returns once its server runs on its own
			case <-time.After(time.Second):
			}
			if time.Now().After(deadline) {
				return State{}, fmt.Errorf("Strata didn't answer within 10 minutes; see %s", logPath)
			}
		}
	}
	if ids == nil {
		return State{}, fmt.Errorf("%s isn't running on 127.0.0.1:%d; %s", n, port, About(n))
	}
	switch {
	case s.ID == "":
		return State{}, fmt.Errorf("pick a %s model with `usb-llms engine use %s ID`; it has: %s", n, n, strings.Join(ids, ", "))
	case !slices.Contains(ids, s.ID):
		return State{}, fmt.Errorf("%s has no model %q; it has: %s", n, s.ID, strings.Join(ids, ", "))
	}
	raw, _ := json.Marshal(s)
	_ = os.MkdirAll(d.Run(), 0o755)
	return s, drive.WriteFileAtomic(statePath(d, n), raw)
}

// RunPython runs a snippet in the Monty sandbox (no files, network or processes) with the Python
// engine's interpreter, and returns what it printed and the value of its last expression.
func RunPython(ctx context.Context, d *drive.Drive, code string) (string, error) {
	bin, ok := Binary(d, Python)
	if !ok {
		return "", errors.New("the Python engine isn't on this drive; run `usb-llms engine install python`")
	}
	const runner = `import json, sys
import pydantic_monty as pm
out = pm.CollectString()
try:
    with pm.Monty() as pool:
        with pool.checkout() as s:
            v = s.feed_run(sys.stdin.read(), print_callback=out)
    print(json.dumps({"printed": out.output, "value": None if v is None else (v if isinstance(v, str) else json.dumps(v, default=repr))}))
except Exception as e:
    print(json.dumps({"printed": out.output, "error": f"{type(e).__name__}: {e}"}))
`
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-c", runner)
	cmd.Env = pyEnv(d, false)
	cmd.Stdin = strings.NewReader(code)
	raw, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("the sandbox failed: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var r struct {
		Printed string  `json:"printed"`
		Value   *string `json:"value"`
		Error   string  `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &r); err != nil {
		return "", errors.New("the sandbox gave no answer")
	}
	text := strings.TrimRight(r.Printed, "\n")
	if r.Error != "" {
		return strings.TrimSpace(text + "\nError: " + r.Error), nil
	}
	if r.Value != nil && *r.Value != "" {
		text = strings.TrimSpace(text + "\n=> " + *r.Value)
	}
	if text == "" {
		text = "(no output)"
	}
	return text, nil
}
