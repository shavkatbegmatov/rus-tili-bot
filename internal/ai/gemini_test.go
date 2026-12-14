package ai

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWAVWrapper(t *testing.T) {
	pcm := []byte{1, 2, 3, 4, 5, 6}
	wav := EnsureWAV(pcm, "audio/pcm;rate=24000")
	if len(wav) != 44+len(pcm) {
		t.Fatalf("expected 50 bytes, got %d", len(wav))
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("invalid RIFF/WAVE header")
	}
	rate := binary.LittleEndian.Uint32(wav[24:28])
	if rate != 24000 {
		t.Fatalf("expected 24000 Hz, got %d", rate)
	}
	// Already WAV must not be double-wrapped.
	wav2 := EnsureWAV(wav, "audio/wav")
	if !bytes.Equal(wav, wav2) {
		t.Fatal("EnsureWAV double-wrapped existing WAV")
	}
}

func TestGeminiClientAndTTSCache(t *testing.T) {
	var ttsCalls atomic.Int32
	fakePCM := make([]byte, 100)
	fakePCM[0] = 0x11

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "tts") {
			ttsCalls.Add(1)
			rawBody, _ := io.ReadAll(r.Body)
			var reqBody geminiRequest
			if err := json.Unmarshal(rawBody, &reqBody); err != nil {
				t.Fatalf("decode tts request: %v", err)
			}
			part := reqBody.Contents[0].Parts[0]
			if strings.Contains(r.URL.Path, "3.8") {
				if part.Text != "молоко" {
					t.Fatalf("expected verbatim text 'молоко' for 3.8 TTS, got %q", part.Text)
				}
				if part.SpeechMetadata == nil || part.SpeechMetadata.Style == "" {
					t.Fatalf("expected non-empty speechMetadata.style for 3.8 TTS")
				}
			} else if strings.Contains(r.URL.Path, "2.5") {
				if part.SpeechMetadata != nil || !strings.Contains(part.Text, "молоко") {
					t.Fatalf("unexpected 2.5 TTS payload: %+v", part)
				}
			}
			resp := map[string]any{
				"candidates": []any{
					map[string]any{
						"content": map[string]any{
							"parts": []any{
								map[string]any{
									"inlineData": map[string]any{
										"mimeType": "audio/pcm;rate=24000",
										"data":     base64.StdEncoding.EncodeToString(fakePCM),
									},
								},
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{map[string]any{"text": "Привет! Всё отлично."}},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client := NewClient("test-key", "gemini-2.5-flash", "gemini-3.8-flash-tts", "Kore")
	client.SetBaseURL(srv.URL)

	reply, err := client.Chat(t.Context(), "chat", "A1", nil, "Привет")
	if err != nil || !strings.Contains(reply, "Привет") {
		t.Fatalf("Chat failed: reply=%q err=%v", reply, err)
	}

	eval, err := client.EvaluatePronunciation(t.Context(), "A1", "Здравствуйте", []byte("RIFF0000WAVE"), "audio/ogg;codecs=opus")
	if err != nil || eval == "" {
		t.Fatalf("EvaluatePronunciation failed: %v", err)
	}

	cache, err := NewTTSCache(t.TempDir(), client)
	if err != nil {
		t.Fatalf("NewTTSCache failed: %v", err)
	}

	wav1, err := cache.GetOrSynthesize(t.Context(), "молоко")
	if err != nil || string(wav1[0:4]) != "RIFF" {
		t.Fatalf("first TTS call failed: %v", err)
	}
	wav2, err := cache.GetOrSynthesize(t.Context(), "молоко")
	if err != nil || !bytes.Equal(wav1, wav2) {
		t.Fatalf("second TTS call failed: %v", err)
	}
	if ttsCalls.Load() != 1 {
		t.Fatalf("expected TTS disk cache hit (1 upstream call), got %d", ttsCalls.Load())
	}

	// Legacy 2.5 model compatibility check.
	legacyClient := NewClient("test-key", "gemini-2.5-flash", "gemini-2.5-flash-preview-tts", "Kore")
	legacyClient.SetBaseURL(srv.URL)
	if wav, err := legacyClient.SynthesizeSpeech(t.Context(), "молоко"); err != nil || string(wav[0:4]) != "RIFF" {
		t.Fatalf("legacy 2.5 TTS call failed: %v", err)
	}
}

func TestGeminiThinkingConfigAndThoughtFiltering(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req geminiRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.GenerationConfig == nil || req.GenerationConfig.ThinkingConfig == nil {
			t.Fatalf("expected thinkingConfig to be set")
		}
		tc := req.GenerationConfig.ThinkingConfig
		if strings.Contains(r.URL.Path, "gemini-4-hydrogen") {
			if tc.ThinkingLevel != "LOW" || tc.ThinkingBudget != nil {
				t.Fatalf("expected thinkingLevel=LOW and nil budget for gemini-4, got %+v", tc)
			}
			if req.GenerationConfig.MaxOutputTokens != 2048 {
				t.Fatalf("expected maxOutputTokens=2048, got %d", req.GenerationConfig.MaxOutputTokens)
			}
		} else if strings.Contains(r.URL.Path, "gemini-2.5-flash") {
			if tc.ThinkingBudget == nil || *tc.ThinkingBudget != 0 || tc.ThinkingLevel != "" {
				t.Fatalf("expected thinkingBudget=0 and empty level for gemini-2.5, got %+v", tc)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]any{"text": "internal thought process", "thought": true},
							map[string]any{"text": "Привет! Как дела?"},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	c4 := NewClient("test-key", "gemini-4-hydrogen", "gemini-3.8-flash-tts", "Kore")
	c4.SetBaseURL(srv.URL)
	reply, err := c4.Chat(t.Context(), "chat", "A1", nil, "Привет")
	if err != nil {
		t.Fatalf("gemini-4 Chat failed: %v", err)
	}
	if reply != "Привет! Как дела?" {
		t.Fatalf("expected thought part skipped, got %q", reply)
	}

	c25 := NewClient("test-key", "gemini-2.5-flash", "gemini-3.8-flash-tts", "Kore")
	c25.SetBaseURL(srv.URL)
	if _, err := c25.Chat(t.Context(), "chat", "A1", nil, "Привет"); err != nil {
		t.Fatalf("gemini-2.5 Chat failed: %v", err)
	}
}

func TestEvaluatePronunciationFallbackToFlash(t *testing.T) {
	var sawPrimary, sawFallback atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "gemini-4-hydrogen") {
			sawPrimary.Store(true)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":503,"message":"overloaded"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "gemini-2.5-flash") {
			sawFallback.Store(true)
			raw, _ := io.ReadAll(r.Body)
			var req geminiRequest
			_ = json.Unmarshal(raw, &req)
			if req.GenerationConfig == nil || req.GenerationConfig.ThinkingConfig == nil || req.GenerationConfig.ThinkingConfig.ThinkingBudget == nil || *req.GenerationConfig.ThinkingConfig.ThinkingBudget != 0 {
				t.Fatalf("expected thinkingBudget=0 on fallback 2.5-flash")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []any{
					map[string]any{
						"content": map[string]any{
							"parts": []any{map[string]any{"text": "1) Eshitilgan matn: Привет!\n2) Talaffuz bahosi: 9/10"}},
						},
					},
				},
			})
			return
		}
		t.Fatalf("unexpected path: %s", r.URL.Path)
	}))
	defer srv.Close()

	c := NewClient("test-key", "gemini-4-hydrogen", "gemini-3.8-flash-tts", "Kore")
	c.SetBaseURL(srv.URL)
	eval, err := c.EvaluatePronunciation(t.Context(), "A1", "Привет", []byte("RIFF0000WAVE"), "audio/ogg")
	if err != nil {
		t.Fatalf("expected fallback to succeed, got %v", err)
	}
	if !sawPrimary.Load() || !sawFallback.Load() {
		t.Fatalf("expected both primary (%v) and fallback (%v) called", sawPrimary.Load(), sawFallback.Load())
	}
	if !strings.Contains(eval, "9/10") {
		t.Fatalf("unexpected eval: %q", eval)
	}
}
