package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"time"

	gowhisper "github.com/diegosalasmartinez/go-whisper"

	"github.com/diegosalas/whatui/internal/ai"
	"github.com/diegosalas/whatui/internal/config"
	"github.com/diegosalas/whatui/internal/ipc"
	"github.com/diegosalas/whatui/internal/notify"
	"github.com/diegosalas/whatui/internal/paths"
	"github.com/diegosalas/whatui/internal/style"
	"github.com/diegosalas/whatui/internal/whatsapp"
)

// buildTranscriber returns a whisper transcriber if a model is available, else
// nil (voice disabled). The model comes from config or ~/.whatui/ggml-base.bin.
// The backend (shell-out vs in-process CGO) is selected by build tag; see
// newTranscriber in voice_cli.go / voice_native.go.
func buildTranscriber(cfg config.VoiceConfig) gowhisper.Transcriber {
	model := cfg.Model
	if model == "" {
		if def := paths.Data("ggml-base.bin"); fileExists(def) {
			model = def
		}
	}
	if model == "" || !fileExists(model) {
		log.Println("voice transcription disabled (no whisper model found)")
		return nil
	}
	return newTranscriber(cfg, model)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// loadAIKey returns the Anthropic API key from the environment, falling back to
// ~/.whatui/.anthropic_key (launchd does not inherit the shell environment).
func loadAIKey() string {
	if k := os.Getenv("ANTHROPIC_API_KEY"); k != "" {
		return k
	}
	if b, err := os.ReadFile(paths.Data(".anthropic_key")); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}

func main() {
	f, err := os.OpenFile(paths.Data("whatuid.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open log file: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()
	log.SetOutput(f)
	log.SetFlags(log.Ltime | log.Lshortfile)
	log.Println("starting whatuid daemon")

	cfg, err := config.Load(paths.Data("config.toml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	client, err := whatsapp.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create whatsapp client: %v\n", err)
		os.Exit(1)
	}
	defer client.Disconnect()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	interval := time.Duration(cfg.Notifications.IntervalMinutes) * time.Minute
	notifier := notify.New(cfg.Notifications.Contacts, interval, cfg.Notifications.ActiveFrom, cfg.Notifications.ActiveUntil)

	// AI reply drafting is opt-in: enabled only when an API key is present.
	var aiService *ai.Service
	if key := loadAIKey(); key != "" {
		aiService = ai.NewService(ai.NewAnthropicProvider(key, cfg.AI.Model))
		log.Println("AI reply drafting enabled")
	} else {
		log.Println("AI reply drafting disabled (no ANTHROPIC_API_KEY)")
	}

	// The style learner derives how the user writes from their sent messages and
	// feeds it to the AI features. It needs AI enabled and is on unless disabled.
	var learner *style.Learner
	if aiService != nil && cfg.Style.Enabled {
		learner = style.NewLearner(
			aiService, client,
			paths.Data("style-profile.txt"),
			time.Duration(cfg.Style.IntervalHours)*time.Hour,
			cfg.Style.SampleSize,
		)
		aiService.SetStyleSource(learner.Current)
		log.Println("writing-style learning enabled")
	}

	// Voice input is opt-in: enabled when a whisper.cpp model is available.
	transcriber := buildTranscriber(cfg.Voice)

	srv := ipc.NewServer(client, notifier, cfg.AutoReplies, aiService, transcriber)

	// Start the socket before Connect() so the TUI can connect and receive the
	// QR code event while pairing is in progress.
	go func() {
		if err := srv.Listen(ctx); err != nil {
			log.Printf("ipc: server error: %v", err)
		}
	}()
	log.Printf("listening on %s", ipc.SocketPath)

	wasPaired := client.IsPaired()

	if err := client.Connect(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}

	if !wasPaired {
		if !client.IsPaired() {
			fmt.Fprintln(os.Stderr, "\nPairing did not complete — no device was linked. Run 'make pair' and scan the QR again.")
			os.Exit(1)
		}
		fmt.Println("\nPaired successfully! Run 'make install' then 'whatui'.")
		return
	}

	// Remove any downloaded media left over from a previous run.
	client.CleanupMedia()
	// Merge any existing @lid chats into their phone-JID equivalents.
	client.CleanupLIDChats(ctx)
	// Backfill group sender names left as bare numbers by an earlier history sync.
	client.BackfillGroupSenderNames(ctx)

	// Start learning the user's writing style now that message history is loaded.
	if learner != nil {
		go learner.Run(ctx)
	}

	<-ctx.Done()
	log.Println("daemon exiting")
}
