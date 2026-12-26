# NOTICE

USB LLMS is MIT licensed (see [LICENSE](LICENSE)). It builds on the work below. Licences were checked on 2026-11-01.

## Dependencies compiled into the binary

| Module | Licence | Used for |
|---|---|---|
| [charmbracelet/bubbletea, bubbles, lipgloss, colorprofile, x/ansi, x/cellbuf, x/term](https://github.com/charmbracelet) | MIT | the terminal interface |
| [gookit/color](https://github.com/gookit/color) v1.6.0 | MIT | colours in plain command output (off for pipes and with `NO_COLOR`) |
| [klauspost/compress](https://github.com/klauspost/compress) | BSD-3-Clause and others (see its LICENSE) | unpacking `.tar.zst` engine archives |
| [skip2/go-qrcode](https://github.com/skip2/go-qrcode) | MIT | the QR code for `web --lan` |
| atotto/clipboard | BSD-3-Clause | terminal interface dependency |
| aymanbagabas/go-osc52 | MIT | terminal interface dependency |
| clipperhouse/displaywidth, stringish, uax29 | MIT | terminal interface dependency |
| lucasb-eyer/go-colorful | MIT | terminal interface dependency |
| mattn/go-isatty, go-runewidth | MIT | terminal interface dependency |
| muesli/ansi, cancelreader, termenv | MIT | terminal interface dependency |
| rivo/uniseg | MIT | terminal interface dependency |
| xo/terminfo | MIT | terminal interface dependency |
| golang.org/x/sys | BSD-3-Clause | system calls |

## Bundled in the web interface

| Software | Licence | Where |
|---|---|---|
| [@google/model-viewer](https://github.com/google/model-viewer) 4.4.0 (UMD build, includes [three.js](https://github.com/mrdoob/three.js), MIT, and [fflate](https://github.com/101arrowz/fflate), MIT) | Apache-2.0 | `internal/web/ui/vendor/model-viewer.min.js`, licence text beside it; loaded only when a 3D result is shown. Its optional decoder URLs are blocked by the page's CSP |

## Downloaded at run time (not part of this repository)

| Software | Licence | When |
|---|---|---|
| [Ollama](https://github.com/ollama/ollama) | MIT | `usb-llms setup`. This is the engine |
| [omni.cpp](https://github.com/Gitguy268/omni.cpp) (rolling `latest` release; on macOS with [MLX](https://github.com/ml-explore/mlx), MIT) | MIT | `usb-llms engine install omni`; checked against the sha256 digest GitHub publishes |
| [shimmy](https://github.com/Michael-A-Kuykendall/shimmy) v2.6.7 | Apache-2.0 | `usb-llms engine install shimmy`; checked against the sha256 digest GitHub publishes |
| [colibri](https://github.com/JustVugg/colibri) v2.4.0 | Apache-2.0 | `usb-llms engine install colibri`; checked against a sha256 pinned in `internal/engines/engines.go` |
| [mistral.rs](https://github.com/EricLBuehler/mistral.rs) v0.9.5 | MIT | `usb-llms engine install mistralrs`; checked against a sha256 pinned in `internal/engines/engines.go` |
| [brutal-llm](https://github.com/Gitguy268/brutal-llm) v0.3.1 | Apache-2.0 | `usb-llms engine install brutal`; checked against the sha256 digest GitHub publishes |
| [Strata](https://github.com/Niko1221/Strata), [exo](https://github.com/exo-explore/exo), [ktransformers](https://github.com/kvcache-ai/ktransformers) | MIT, Apache-2.0, Apache-2.0 | never downloaded by usb-llms: it starts a Strata installed on the computer, or connects to exo and ktransformers |
| [llama-cpp-python](https://github.com/abetlen/llama-cpp-python), [faster-whisper](https://github.com/SYSTRAN/faster-whisper) (with [CTranslate2](https://github.com/OpenNMT/CTranslate2)) and [pydantic-monty](https://github.com/pydantic/monty) 1.7.0 | MIT; Monty also Python-2.0.1 and Apache-2.0 parts | `usb-llms engine install python`, in a uv-made env on the drive; run by our own `internal/engines/pyengine.py` |
| [Open WebUI](https://github.com/open-webui/open-webui) | [Open WebUI License](https://github.com/open-webui/open-webui/blob/main/LICENSE), a custom licence with a branding clause | `usb-llms webui install`. Installed unmodified from PyPI with its branding intact. Never bundled or restyled |
| [uv](https://github.com/astral-sh/uv) | MIT or Apache-2.0 | `usb-llms webui install` |
| Python | PSF-2.0 | `usb-llms webui install` |
| [LvW-harness](https://github.com/Gitguy268/LvW-harness) | MIT | `usb-llms lvw install`, when you choose to add it |
| [stable-diffusion.cpp](https://github.com/leejet/stable-diffusion.cpp) `sd-server` (release `master-1058-7bcd4ce`) | MIT | `usb-llms media install image` or `video`; checked against the sha256 digest GitHub publishes |
| [TripoSR](https://github.com/VAST-AI-Research/TripoSR) source (commit `107cefd`) and weights `stabilityai/TripoSR` | MIT | `usb-llms media install 3d`. Run by our own `internal/media/media3d.py`, which swaps its compiled `torchmcubes` for PyMCubes |
| [PyTorch](https://pytorch.org), [transformers](https://github.com/huggingface/transformers), [trimesh](https://github.com/mikedh/trimesh), [PyMCubes](https://github.com/pmneila/PyMCubes) | BSD-3-Clause, Apache-2.0, MIT, BSD-3-Clause | the 3D engine's Python env |
| [rembg](https://github.com/danielgatis/rembg) and its U²-Net weights | MIT, Apache-2.0 | the 3D engine's Python env, for background removal |
| [ACE-Step 1.5](https://github.com/ace-step/ACE-Step-1.5) code (tag `v0.1.8`) and weights | MIT | `usb-llms media install music`, with its own `uv sync` |
| Media models (Z-Image-Turbo, Qwen3-4B text encoder, FLUX VAE via Comfy-Org, SD 1.5 GGUF, Wan 2.1 1.3B, UMT5-XXL GGUF, LFM3 Audio/Omni, Phonon) | Apache-2.0; SD 1.5: CreativeML OpenRAIL-M; LFM models: LFM Open License 1.0; Phonon voices: partly CC BY-NC 4.0 | `usb-llms media pull`; each licence is shown in `usb-llms media ls` |
| Models | each model's own licence, shown in the catalogue | when you add one |

Two catalogue models carry terms beyond open-source licences: Llama (Meta's community licence) and Gemma (Google's terms). NemoMix Unleashed states no licence on its model page. You're responsible for following each model's terms.

## Ideas, no code

USB LLMS was written from scratch. These projects supplied the ideas.

| Project | Licence | Idea used |
|---|---|---|
| [techjarves/USB-Uncensored-LLM](https://github.com/techjarves/USB-Uncensored-LLM) | **No licence (all rights reserved).** Nothing was copied: not its code, chat page, model list or prompts | one shared model folder used by every system, a phone-friendly local web chat |
| [techjarves/Portable-AI-USB](https://github.com/techjarves/Portable-AI-USB) (MIT, © 2026) | MIT | running from an exFAT stick, leaving no trace on the host, choosing models at setup |
| [odysseus](https://github.com/odysseus-dev/odysseus) | **AGPL-3.0** | the RAM fit warning, seen via LvW-harness. Ideas only |
| [eyez](https://github.com/tech-thinker/eyez) | **GPL-3.0** | showing pictures inside the terminal: `usb-llms make image` draws the result in iTerm2, WezTerm, kitty and Ghostty. Ideas only |

The model spec syntax (`hf:`, `gh:`) follows [LvW-harness](https://github.com/Gitguy268/LvW-harness), by the same author, so one spec works in both tools.

## Trademarks

Ollama, Open WebUI, Hugging Face, GitHub, Llama, Gemma, Qwen, Mistral, Phi and other names are trademarks of their owners. USB LLMS isn't affiliated with or endorsed by any of them.
