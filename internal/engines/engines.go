// Package engines runs downloaded models on engines other than Ollama: omni.cpp, shimmy (Rust)
// and a Python engine (llama-cpp-python, faster-whisper and the Monty sandbox). They read the same
// GGUF files Ollama keeps on the drive, so a model is stored once whichever engine runs it.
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
)

// All lists the engines in the order menus show them.
var All = []Name{Ollama, Omni, Shimmy, Python}

// Extra are the engines this package runs.
var Extra = []Name{Omni, Shimmy, Python}

// Ports, after usb-llms' own 11435 (engine) to 11440 (music).
var ports = map[Name]int{Omni: 11441, Shimmy: 11442, Python: 11443}

const (
	omniRepo   = "Gitguy268/omni.cpp"
	omniTag    = "latest"
	shimmyRepo = "Michael-A-Kuykendall/shimmy"
	shimmyTag  = "v2.6.7"
	montyPin   = "pydantic-monty==1.7.0"
	contextLen = 8192
)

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
	return "", fmt.Errorf("unknown engine %q; choose ollama, omni, shimmy or python", s)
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

// Binary returns the engine's program on the drive, if it is installed.
func Binary(d *drive.Drive, n Name) (string, bool) {
	if n == Python {
		if _, err := os.Stat(filepath.Join(Dir(d, Python), "ready")); err != nil {
			return "", false
		}
		return venvPython(d), true
	}
	hit := ""
	_ = filepath.WalkDir(Dir(d, n), func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() && e.Name() == exe(string(n)) {
			hit = p
			return filepath.SkipAll
		}
		return nil
	})
	return hit, hit != ""
}

// Asset picks the release file for this machine.
func Asset(n Name, goos, goarch string) (string, error) {
	switch {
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
// sha256 digest GitHub publishes for them.
func Install(ctx context.Context, d *drive.Drive, client *http.Client, n Name, out io.Writer, progress func(done, total int64)) error {
	if !d.Online() {
		return netguard.ErrOffline
	}
	if n == Python {
		return installPython(ctx, d, client, out)
	}
	repo, tag := omniRepo, omniTag
	if n == Shimmy {
		repo, tag = shimmyRepo, shimmyTag
	} else if n != Omni {
		return fmt.Errorf("%s isn't installed this way", n)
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

// Stop ends an engine if it runs.
func Stop(d *drive.Drive, n Name) error {
	s, ok := Running(d, n)
	defer os.Remove(statePath(d, n))
	if !ok {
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

// Ensure starts the engine with model (an Ollama model name on the drive), or reuses it.
func Ensure(d *drive.Drive, n Name, model string) (State, error) {
	online := d.Online()
	if s, ok := Running(d, n); ok && s.Model == model && s.Online == online {
		return s, nil
	}
	_ = Stop(d, n)
	bin, ok := Binary(d, n)
	if !ok {
		return State{}, fmt.Errorf("%s isn't on this drive for %s yet; run `usb-llms engine install %s` while online", n, drive.Platform(), n)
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
	s := State{PID: cmd.Process.Pid, Port: port, Model: model, ID: model, Online: online, Hostname: host}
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
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) > 12 {
		lines = lines[len(lines)-12:]
	}
	return strings.Join(lines, "\n")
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
