package style

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeExtractor struct {
	profile string
	calls   int
}

func (f *fakeExtractor) ExtractStyle(_ context.Context, _ []string) (string, error) {
	f.calls++
	return f.profile, nil
}

type fakeSource struct{ texts []string }

func (f *fakeSource) RecentSentTexts(_ context.Context, limit int) ([]string, error) {
	if limit < len(f.texts) {
		return f.texts[:limit], nil
	}
	return f.texts, nil
}

func sample(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "message"
	}
	return out
}

func TestRefreshLearnsAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "style.txt")
	ex := &fakeExtractor{profile: "writes in Spanish, short, no slang"}
	l := NewLearner(ex, &fakeSource{texts: sample(20)}, path, time.Hour, 100)

	if err := l.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if l.Current() != ex.profile {
		t.Errorf("Current() = %q, want %q", l.Current(), ex.profile)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("profile not written: %v", err)
	}
	if strings.TrimSpace(string(b)) != ex.profile {
		t.Errorf("persisted %q, want %q", strings.TrimSpace(string(b)), ex.profile)
	}
}

func TestRefreshSkipsBelowMinSamples(t *testing.T) {
	ex := &fakeExtractor{profile: "x"}
	l := NewLearner(ex, &fakeSource{texts: sample(minSamples - 1)}, filepath.Join(t.TempDir(), "s.txt"), time.Hour, 100)

	if err := l.Refresh(context.Background()); err == nil {
		t.Fatal("expected error with too few samples")
	}
	if ex.calls != 0 {
		t.Errorf("extractor called %d times, want 0", ex.calls)
	}
	if l.Current() != "" {
		t.Errorf("Current() = %q, want empty", l.Current())
	}
}

func TestNewLearnerLoadsPersistedProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "style.txt")
	if err := os.WriteFile(path, []byte("saved profile\n"), 0600); err != nil {
		t.Fatal(err)
	}
	l := NewLearner(&fakeExtractor{}, &fakeSource{}, path, time.Hour, 100)
	if l.Current() != "saved profile" {
		t.Errorf("Current() = %q, want %q", l.Current(), "saved profile")
	}
}
