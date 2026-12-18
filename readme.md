# VideoCreator — YouTube Music Studio (ABC Ambient Synth × YouTube Studio)

VideoCreator is a **100% local, cross-platform (Windows-first, Linux-VPS-ready)** Go + React + Python studio application and CLI (`studio.exe`) for end-to-end AI instrumental music composition, local SFZ/FluidSynth audio synthesis, YouTube-to-ABC cover transcription and mood/instrument re-arrangement, browser-based multi-track DAW mixing, 1080p YouTube video rendering, AI art-directed thumbnail & SEO generation, and automated YouTube publishing.

The React/Vite/StyleX frontend (`studio/web`) builds directly into `studio/internal/server/static` and is embedded into the Go binary via `//go:embed all:static` (default `http://127.0.0.1:8787`), while `studio.exe serve` supervises the local Python FastAPI ABC Synthesizer sidecar (`studio/synth/`, default `http://127.0.0.1:8765`).

---

## Architecture Overview

```mermaid
flowchart LR
    UI["React Studio Web UI (studio/web)"] -->|REST + SSE /api/events| Server["Go Server & Orchestrator (studio/cmd/studio, internal/*)"]
    Server -->|Headless JSON-schema prompts| Agy["Antigravity CLI (agy.exe + studio/schemas)"]
    Server -->|HTTP /api/synth/* sidecar| Synth["Local ABC Synth FastAPI (studio/synth :8765)"]
    Synth -->|abc2midi + mido humanizer| Render["Sequential sfizz_render (SFZ) + FluidSynth (SF2/SF3) + pedalboard"]
    Server -->|FFmpeg / FFprobe / yt-dlp / Pure-Go DSP| Local["Local Audio Mastering & 1080p Video Engine"]
    Server -->|OAuth2 API v3 + go-rod Chrome| Google["YouTube Data API, Drive & Studio UI"]
```

| Layer | Location | Responsibilities |
| --- | --- | --- |
| **Go Backend & REST/SSE Server** | `studio/cmd/studio`, `studio/internal/*` | Go 1.26 `net/http` API, live SSE event bus (`/api/events`), pure-Go DSP acoustic quality analyzer, FFmpeg/FFprobe audio mastering & 1080p video rendering, Google OAuth2 clients (YouTube Data API v3 & Drive API v3), `go-rod/rod` browser automation, and sidecar synth lifecycle manager (`internal/synth`). |
| **Local ABC Ambient Synthesizer** | `studio/synth/` | 100% CPU+RAM Python FastAPI service (`abc2midi`, `mido` MIDI humanizer, sequential `sfizz_render` + `FluidSynth` stem renderer, `pedalboard` mastering rack, smart stem caching, range-capable `FileResponse` WAV streaming, and `POST /synthesize` compatibility). |
| **React Studio Web UI** | `studio/web` | React 19, TypeScript 5.8, Vite 6, StyleX (`@stylexjs/stylex`), `@astryxdesign/core` + `@astryxdesign/theme-neutral`, `lucide-react`, custom 48 kHz Web Audio API DAW engine (`DAWAudioEngine`) + canvas waveform renderer (`WaveformCanvas`), and a live log drawer. |
| **Structured AI Planning & ABC Composition** | `studio/internal/agy`, `studio/schemas` | Headless Antigravity CLI (`agy.exe`, default model `gemini-4-neon-medium`) constrained by 11 embedded JSON schemas (including `abc_track.schema.json`) for reference audio analysis, album planning, YouTube-to-ABC transcription, mood/instrument re-arrangement, ranking, SEO, and thumbnail design. |

---

## Core Workflows (The 5 Studio Tabs)

1. **Create & Generate (`InspireTab` + `ABCSynthWorkbench`)**
   - **Reference Audio Analysis & Album Planning (Steps A–C):** Analyze a local audio/video file or YouTube URL via local `yt-dlp` + FFmpeg slicing and Gemini audio listening, explore the pure-Go genre catalog, and generate multi-section instrumental album plans (up to 100 tracks).
   - **Local ABC Album Synthesis (Step D):** Uses `agy.exe` (`abc_track.schema.json`) to compose multi-voice ABC 2.1 scores track-by-track, renders stems sequentially via `sfizz_render` (hero CC0/CC-BY SFZ banks: `jRhodes3d`, `SalamanderGrandPiano`, `sneakybass`, `black-and-green-guitars`, `weresax`, `virtuosity_drums`, `vsco2-ce`) and `FluidSynth` (`MuseScore_General.sf3` / `GeneralUser-GS.sf2`), auto-retries `abc2midi` HTTP `422` syntax errors via Gemini, and scores output via pure-Go DSP.
   - **Audio / YouTube → Expressive MIDI & ABC 2.1 Transcriber + Mood/Instrument Re-Arranger:** Transcribe any YouTube URL (cached locally) or local audio/video file (up to 6 min full-song default) using ONNX 4-stem source separation (`htdemucs`), Spotify Basic Pitch ONNX (`nmp.onnx`), multi-band drum onset extraction, and DSP beat/key/chord/section analysis (with a single-pass Fast mode toggle). A fast Gemini post-pass assigns optimal SFZ/GM sounds and section labels without rewriting notes. Renders directly from expressive multi-track MIDI alongside clean quantized 1/16th + triplet ABC 2.1, with position-synced 3-way A/B auditioning (`Source Audio` vs `Transcribed MIDI` vs `Re-Arranged ABC`), chroma/onset accuracy scoring, and 1-click Save to Project.
   - **ABC Scratchpad, Demo Loader & Sound Replacement Mixer:** Load built-in demos (`midnight_jazz_quintet.abc`, `cozy_rhodes_trio.abc`, `intimate_chamber_strings.abc`), edit ABC directly, swap any voice's SFZ/GM instrument (re-rendering only that 1 stem), adjust `-12 / 0 / +12` transpose, gain, pan, mute/solo, and tweak instant-remix mastering sliders (`Jazz Club`, `Cinematic Hall`, `Intimate Room`, `Lo-Fi Tape`, `Dry`) in ~300 ms while preserving playback position.

2. **Studio DAW (`StudioDAWTab`)**
   - Browser-based multi-track timeline and mixer powered by Web Audio API (`DAWAudioEngine`) at 48 kHz with per-track and master FX (high-pass/low-pass filters, 3-band EQ, compressor, convolution room reverb, volume/pan, and LUFS normalization), peak waveform canvas (`WaveformCanvas`), clip upload, JSON session persistence (`outputs/<slug>/daw_session.json`), and server-side FFmpeg bounce.

3. **YouTube Draft (`YouTubeTab`)**
   - Crossfaded album mastering (`internal/audio/combiner.go`) to target duration with chapter timestamps; mood detection & stock artwork sourcing from Unsplash/Pexels (API keys optional; falls back to `go-rod/rod` scraping); AI art-directed dynamic thumbnails rendered via headless Chrome/Edge (`internal/imagery/dynamic_thumbnail.go`, with `fogleman/gg` fallback); SEO metadata generation; 1080p H.264 MP4 rendering (`internal/video/renderer.go`, hardware encoder auto-probe `h264_nvenc` / `h264_qsv` / `h264_amf` → `libx264`); YouTube Data API v3 upload + persistent Chrome YouTube Studio automation (`internal/rodstudio/automator.go`); and Google Drive sync.

4. **Schedule Queue (`QueueTab`)**
   - Persistent sequential background job queue (`outputs/_cache/schedule_queue.json`) for single or batch album composition, preparation, and publishing with pause, resume, run-now, and retry controls.

5. **Presets & Channels (`PresetsTab`)**
   - YouTube Channel Analyzer (`internal/youtube/channel_learn.go`) that inspects a channel's top 8 performing videos and top 5 thumbnails to automatically create reusable **Thumbnail Creative Direction Presets** and **SEO & Discovery Skill Presets**.

---

## CLI Usage

`studio.exe` (or `go run ./cmd/studio`) supports the following subcommands (running with no arguments defaults to `serve`):

```powershell
# Start the local web UI, scheduler, and auto-managed ABC Synthesizer sidecar
studio serve [--port 8787]

# Manage the Local ABC Synthesizer sidecar directly
studio synth <start|stop|status|rescan>

# Transcribe a local audio/video file or YouTube URL into expressive MIDI + ABC 2.1
studio transcribe [--file <path> | --youtube <url>] [--mode accurate|fast] [--start 0] [--duration 0] [--preset jazz_club] [--save <album>]

# Analyze a local audio/video file or YouTube URL into a reference profile
studio reverse [--file <path> | --youtube <url>] [--multi] [--start 0] [--duration 60]

# Master audio, source artwork, and prepare a YouTube draft for an existing project
studio prepare --project <name-or-slug> [--minutes 60] [--crossfade 5.0]

# Render and publish a prepared project to YouTube
studio publish --project <name-or-slug> [--privacy private|unlisted|public]
```

---

## Repository & Directory Structure

```text
e:\VideoCreator\
├── .env.example              # Environment variable template
├── studio.exe                # Compiled Go studio binary (gitignored)
├── studio/
│   ├── go.mod                # Go 1.26 module (videocreator/studio)
│   ├── cmd/studio/           # CLI & HTTP server entrypoint (main.go)
│   ├── internal/
│   │   ├── agy/              # Antigravity CLI (agy.exe) JSON-schema wrapper
│   │   ├── audio/            # Combiner, DAW session/bounce, pure-Go DSP quality scorer
│   │   ├── config/           # .env loader, path discovery, and tool health checks
│   │   ├── drive/            # Google Drive API v3 OAuth2 client & project sync
│   │   ├── imagery/          # Unsplash/Pexels sourcing, presets, and dynamic thumbnails
│   │   ├── logbus/           # In-memory log & SSE progress event bus
│   │   ├── model/            # Shared project, DAW, and state models
│   │   ├── pipeline/         # End-to-end orchestrator + ABC synth workflows
│   │   ├── reference/        # FFmpeg extraction, genre catalog, album & ABC planner
│   │   ├── rodstudio/        # go-rod/rod YouTube Studio UI automator
│   │   ├── scheduler/        # Persistent background job queue manager
│   │   ├── server/           # REST/SSE handlers, synth proxy, embedded SPA (static/)
│   │   ├── synth/            # Local ABC Synth HTTP client & sidecar process manager
│   │   ├── video/            # 1080p H.264 FFmpeg renderer & progress parser
│   │   └── youtube/          # YouTube Data API v3 upload, SEO, and channel learner
│   ├── schemas/              # 11 embedded JSON schemas (incl. abc_track.schema.json)
│   ├── synth/                # Local ABC Ambient Jazz & Band Synthesizer (FastAPI + Docker)
│   │   ├── backend/          # config, models, sound_library, abc_processor, midi_humanizer,
│   │   │                     # stem_renderer, mixer_master, job_manager, main
│   │   ├── samples/          # Built-in demo ABC scores
│   │   ├── setup_windows.ps1 # Automated Windows installer for venv, binaries, SF2 & SFZ
│   │   ├── run_local.ps1     # Standalone launcher for the ABC Synth FastAPI server
│   │   └── Dockerfile        # Ubuntu 24.04 Linux VPS deployment target (port 8765)
│   └── web/                  # React 19 + TypeScript + Vite 6 + StyleX frontend
├── projects/                 # Source album folders & audio (gitignored contents)
├── outputs/                  # Masters, artwork candidates, thumbnails, MP4s, _cache/ (gitignored contents)
└── secrets/                  # client_secrets.json, OAuth tokens, rod_studio_profile/ (gitignored)
```

---

## Prerequisites & Setup

### 1. Automated Windows ABC Synth Setup
Run `studio/synth/setup_windows.ps1` once to set up the Python `.venv`, install `requirements.txt`, download `abc2midi.exe`, `sfizz_render.exe`, `fluidsynth.exe` (+ DLLs), download `MuseScore_General.sf3`, and clone the 7 open-source SFZ libraries into `studio/synth/sounds/sfz/`:

```powershell
powershell -ExecutionPolicy Bypass -File .\studio\synth\setup_windows.ps1
```

### 2. Local Tools & Credentials
- **Required for building/running:** Go `1.26+`, Node.js & npm (for frontend builds), Python `3.11+`, `ffmpeg` & `ffprobe`.
- **AI & media workflows:** Antigravity CLI (`agy.exe`), `yt-dlp`, and Google Chrome or Microsoft Edge.
- **Google OAuth2 (optional for Drive/YouTube upload):** Place Google Cloud OAuth credentials at `secrets/client_secrets.json`; UI auth flows save `secrets/youtube_token.json` and `secrets/drive_token.json`.

### 3. Environment Variables (`.env`)
Copy `.env.example` to `.env` and configure as needed:

| Variable | Default | Purpose |
| --- | --- | --- |
| `STUDIO_PORT` | `8787` | Local Go HTTP server listen port (`127.0.0.1`). |
| `CHANNEL_BRAND_NAME` | `Midnight Vinyl Lounge` | Default channel brand overlay name. |
| `ABC_SYNTH_PORT` | `8765` | Local Python ABC Synthesizer FastAPI port. |
| `ABC_SYNTH_URL` | `http://127.0.0.1:8765` | Base URL for the ABC Synth API (local or VPS). |
| `ABC_SYNTH_AUTO_START` | `true` | Auto-spawn/attach the Python ABC Synth sidecar on `studio serve`. |
| `MAX_RENDER_WORKERS` | `2` (Go) / `1` (VPS/Docker) | Max concurrent `sfizz_render` / `fluidsynth` stem workers (`1` keeps peak RAM < 600 MB). |
| `ABC2MIDI_BIN`, `SFIZZ_RENDER_BIN`, `FLUIDSYNTH_BIN`, `ABC_SYNTH_PYTHON` | *(auto-detected)* | Optional explicit binary overrides. |
| `UNSPLASH_ACCESS_KEY`, `PEXELS_API_KEY` | *(empty)* | Optional stock photo API keys (falls back to `go-rod/rod`). |
| `AGY_BIN`, `AGY_MODEL` | `agy` / `gemini-4-neon-medium` | Antigravity CLI binary and Gemini model. |
| `DRIVE_PROJECTS_DIR` | *(optional)* | Optional local Google Drive projects directory. |

---

## Building, Running & Testing

```powershell
# 1. Configure environment
Copy-Item .env.example .env

# 2. Build frontend (embeds into studio/internal/server/static)
cd studio\web
npm install
npm run build

# 3. Build & run Go studio binary (auto-starts ABC Synth on :8765)
cd ..
go build -o ..\studio.exe .\cmd\studio
cd ..
.\studio.exe serve

# 4. Run Go tests
cd studio
go test ./...
```

### Linux VPS Docker Deployment (ABC Synth Engine)
```bash
cd studio/synth
docker build -t abc-ambient-synth .
docker run -d -p 8765:8765 -v $(pwd)/sounds:/app/sounds -v $(pwd)/jobs:/app/jobs abc-ambient-synth
```
