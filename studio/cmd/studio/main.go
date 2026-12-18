package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/pipeline"
	"videocreator/studio/internal/server"
)

func main() {
	if len(os.Args) < 2 {
		runServe(nil)
		return
	}

	switch os.Args[1] {
	case "serve":
		runServe(os.Args[2:])
	case "synth":
		runSynth(os.Args[2:])
	case "transcribe":
		runTranscribe(os.Args[2:])
	case "reverse":
		runReverse(os.Args[2:])
	case "prepare":
		runPrepare(os.Args[2:])
	case "publish":
		runPublish(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "Usage: studio <serve|synth|transcribe|reverse|prepare|publish> [flags]\n")
		os.Exit(2)
	}
}

func boot() *pipeline.Orchestrator {
	cfg, err := config.Load("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}
	bus := logbus.New()
	return pipeline.NewOrchestrator(cfg, bus)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.String("port", "", "HTTP listen port")
	_ = fs.Parse(args)

	orch := boot()
	if *port != "" {
		orch.Cfg.Port = *port
	}
	orch.StartScheduler()

	if orch.Cfg.SynthAutoStart {
		go func() {
			sCtx, sCancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer sCancel()
			if err := orch.Synth.EnsureRunning(sCtx); err != nil {
				orch.Bus.Warnf("synth", "Auto-start ABC Synthesizer warning: %v", err)
			}
		}()
	}

	addr := "127.0.0.1:" + orch.Cfg.Port
	srv := &http.Server{
		Addr:    addr,
		Handler: server.New(orch),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		fmt.Printf("YouTube Music Studio (ABC Ambient Synth + Studio DAW) running at http://%s\n", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "http server error: %v\n", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	_ = orch.Synth.Stop()
	shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shCtx)
}

func runSynth(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: studio synth <start|stop|status|rescan>")
		os.Exit(2)
	}
	orch := boot()
	ctx := context.Background()
	switch args[0] {
	case "start":
		if err := orch.Synth.EnsureRunning(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "synth start failed: %v\n", err)
			os.Exit(1)
		}
		b, _ := json.MarshalIndent(orch.Synth.RefreshStatus(ctx), "", "  ")
		fmt.Println(string(b))
	case "stop":
		if err := orch.Synth.Stop(); err != nil {
			fmt.Fprintf(os.Stderr, "synth stop failed: %v\n", err)
			os.Exit(1)
		}
	case "status":
		b, _ := json.MarshalIndent(orch.Synth.RefreshStatus(ctx), "", "  ")
		fmt.Println(string(b))
	case "rescan":
		if err := orch.Synth.EnsureRunning(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "synth rescan failed: %v\n", err)
			os.Exit(1)
		}
		res, err := orch.SynthClient.RescanSounds(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "synth rescan failed: %v\n", err)
			os.Exit(1)
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(b))
	default:
		fmt.Fprintf(os.Stderr, "unknown synth subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runTranscribe(args []string) {
	fs := flag.NewFlagSet("transcribe", flag.ExitOnError)
	filePath := fs.String("file", "", "local audio or video file (WAV/MP3/FLAC/M4A/MP4)")
	ytURL := fs.String("youtube", "", "YouTube video URL")
	mode := fs.String("mode", "accurate", "transcription mode: accurate (4-stem ONNX) | fast (single-pass)")
	startSec := fs.Float64("start", 0, "optional start offset in seconds")
	durSec := fs.Float64("duration", 0, "optional duration in seconds (0 = full song up to 6 min)")
	preset := fs.String("preset", "", "optional mastering preset override")
	title := fs.String("title", "", "optional song title override")
	saveTo := fs.String("save", "", "optional project album name to save rendered WAV")
	force := fs.Bool("force", false, "bypass cached stems/MIDI and recompute")
	_ = fs.Parse(args)

	if strings.TrimSpace(*filePath) == "" && strings.TrimSpace(*ytURL) == "" {
		fmt.Fprintln(os.Stderr, "Usage: studio transcribe (--file <path> | --youtube <url>) [--mode accurate|fast] [--start 0] [--duration 0] [--preset jazz_club] [--save <album>]")
		os.Exit(2)
	}

	orch := boot()
	defer func() { _ = orch.Synth.Stop() }()

	req := pipeline.YouTubeToABCRequest{
		YouTubeURL:     strings.TrimSpace(*ytURL),
		FilePath:       strings.TrimSpace(*filePath),
		Mode:           *mode,
		StartSec:       *startSec,
		DurationSec:    *durSec,
		Preset:         *preset,
		Title:          *title,
		ForceRecompute: *force,
		SaveToAlbum:    *saveTo,
	}
	if req.FilePath != "" {
		req.SourceType = "file"
	} else {
		req.SourceType = "youtube"
	}

	res, err := orch.TranscribeAudioToABC(context.Background(), req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "transcribe failed: %v\n", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(b))
}

func runReverse(args []string) {
	fs := flag.NewFlagSet("reverse", flag.ExitOnError)
	filePath := fs.String("file", "", "local audio or video file")
	ytURL := fs.String("youtube", "", "YouTube video URL")
	multi := fs.Bool("multi", true, "multi-sample long videos")
	startSec := fs.Float64("start", 0, "manual start seconds")
	sampleSec := fs.Float64("duration", 60, "sample window seconds")
	_ = fs.Parse(args)

	orch := boot()
	req := model.ReferenceRequest{
		SourceType:  "file",
		FilePath:    *filePath,
		YouTubeURL:  *ytURL,
		MultiSample: *multi,
		SampleCount: 3,
		StartSec:    *startSec,
		SampleSec:   *sampleSec,
		Temperature: 0.3,
	}
	if strings.TrimSpace(*ytURL) != "" {
		req.SourceType = "youtube"
	}
	res, err := orch.RefPlan.AnalyzeReference(context.Background(), req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "reverse failed: %v\n", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(b))
}

func runPrepare(args []string) {
	fs := flag.NewFlagSet("prepare", flag.ExitOnError)
	project := fs.String("project", "", "project name or slug")
	targetMin := fs.Int("minutes", 60, "target length in minutes (0=natural)")
	fade := fs.Float64("crossfade", 5.0, "crossfade seconds")
	_ = fs.Parse(args)

	if *project == "" {
		fmt.Fprintln(os.Stderr, "--project is required")
		os.Exit(2)
	}
	orch := boot()
	st, err := orch.PrepareDraft(context.Background(), *project, pipeline.PrepareRequest{
		TargetMinutes:    *targetMin,
		CrossfadeSec:     *fade,
		ChannelBrandName: orch.Cfg.ChannelBrandName,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "prepare failed: %v\n", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	fmt.Println(string(b))
}

func runPublish(args []string) {
	fs := flag.NewFlagSet("publish", flag.ExitOnError)
	project := fs.String("project", "", "project name or slug")
	privacy := fs.String("privacy", "private", "private|unlisted|public")
	_ = fs.Parse(args)

	if *project == "" {
		fmt.Fprintln(os.Stderr, "--project is required")
		os.Exit(2)
	}
	orch := boot()
	st, err := orch.GetProject(context.Background(), *project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "project not found: %v\n", err)
		os.Exit(1)
	}
	pub := st.PublishConfig
	pub.PrivacyStatus = *privacy
	out, err := orch.ApproveAndPublish(context.Background(), st.Slug, pub)
	if err != nil {
		fmt.Fprintf(os.Stderr, "publish failed: %v\n", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(b))
}
