package curriculum

import (
	"math/rand"
	"strings"
	"testing"
)

func TestPracticeGenerators(t *testing.T) {
	cat := mustLoad(t)
	rng := rand.New(rand.NewSource(42))

	listen := cat.PickListeningItems("A1", 5, rng)
	if len(listen) != 5 {
		t.Fatalf("expected 5 listening items, got %d", len(listen))
	}
	for _, it := range listen {
		if !cat.IsTTSPhrase(it.Ru) {
			t.Errorf("listening phrase %q not in TTS allowlist", it.Ru)
		}
		if len(it.Options) != 4 || it.Options[it.CorrectIndex] != it.Uz {
			t.Errorf("invalid listening options for %s: %+v", it.ID, it)
		}
	}

	build := cat.PickBuilderItems("A1", 5, rng)
	if len(build) != 5 {
		t.Fatalf("expected 5 builder items, got %d", len(build))
	}
	for _, it := range build {
		if len(it.Tokens) < 3 || len(it.Tokens) > 7 {
			t.Errorf("builder %s token count out of range: %v", it.ID, it.Tokens)
		}
		if got := NormalizeSentence(it.Ru); got == "" || !strings.Contains(got, " ") {
			t.Errorf("invalid normalized sentence for %s: %q", it.ID, got)
		}
		if _, ok := cat.BuilderByID(it.ID); !ok {
			t.Errorf("BuilderByID(%s) not found", it.ID)
		}
	}
}
