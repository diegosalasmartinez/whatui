//go:build whisper_cgo

package main

import (
	"log"

	gowhisper "github.com/diegosalasmartinez/go-whisper"

	"github.com/diegosalasmartinez/whatui/internal/config"
)

// newTranscriber builds the in-process whisper.cpp transcriber, loading the
// model once for the daemon's lifetime. Selected by the whisper_cgo build tag.
func newTranscriber(cfg config.VoiceConfig, model string) gowhisper.Transcriber {
	t, err := gowhisper.NewNativeTranscriber(model)
	if err != nil {
		log.Printf("voice transcription disabled: %v", err)
		return nil
	}
	if cfg.Language != "" {
		t.Language = cfg.Language
	}
	log.Printf("voice transcription enabled: native whisper.cpp (model %s)", model)
	return t
}
