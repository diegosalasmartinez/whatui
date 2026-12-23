//go:build !whisper_cgo

package main

import (
	"log"
	"os/exec"
	"path/filepath"

	gowhisper "github.com/diegosalasmartinez/go-whisper"

	"github.com/diegosalasmartinez/whatui/internal/config"
)

// newTranscriber builds the shell-out transcriber (whisper-cli). This is the
// default backend; build with -tags whisper_cgo for the in-process one.
func newTranscriber(cfg config.VoiceConfig, model string) gowhisper.Transcriber {
	t := gowhisper.NewCLITranscriber(model)
	// launchd gives the daemon a minimal PATH without Homebrew, so resolve the
	// whisper-cli binary to an absolute path.
	if cfg.Binary != "" {
		t.Binary = cfg.Binary
	} else {
		t.Binary = resolveBinary("whisper-cli")
	}
	if cfg.Language != "" {
		t.Language = cfg.Language
	}
	log.Printf("voice transcription enabled: whisper-cli %s (model %s)", t.Binary, model)
	return t
}

// resolveBinary finds an executable by name, falling back to the common Homebrew
// locations that launchd's minimal PATH omits.
func resolveBinary(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if p := filepath.Join(dir, name); fileExists(p) {
			return p
		}
	}
	return name
}
