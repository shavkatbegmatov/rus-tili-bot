package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
)

const audioTranscriptFallback = "[Ovozli xabar]"

// ChatAudio sends a learner voice note in chat mode and returns the transcribed user text and reply.
func (c *Client) ChatAudio(ctx context.Context, mode, userLevel string, history []ChatMessage, audioBytes []byte, mimeType string) (transcript, reply string, err error) {
	sysPrompt := buildSystemPrompt(mode, userLevel) + "\n\n" + audioTurnFormatInstruction
	return c.converseAudio(ctx, "chat_audio", sysPrompt, history, audioBytes, mimeType, 0.6)
}

// RolePlayReplyAudio sends a learner voice note inside a role-play and returns the transcript and in-character reply.
func (c *Client) RolePlayReplyAudio(ctx context.Context, setup RolePlaySetup, userLevel string, history []ChatMessage, audioBytes []byte, mimeType string) (transcript, reply string, err error) {
	sysPrompt := buildRolePlayPrompt(setup, userLevel) + "\n\n" + audioTurnFormatInstruction
	return c.converseAudio(ctx, "roleplay_audio", sysPrompt, history, audioBytes, mimeType, 0.7)
}

const audioTurnFormatInstruction = `MUHIM (ovozli xabar): Foydalanuvchi matn emas, ovozli xabar yubordi.
Javobing aynan shunday boshlansin:
1-qator: 🎤 <o'quvchi ruscha nima deganini so'zma-so'z yoz>
2-qator: bo'sh qator
3-qatordan boshlab: yuqoridagi qoidaga muvofiq odatdagi javobing.`

func (c *Client) converseAudio(ctx context.Context, op, sysPrompt string, history []ChatMessage, audioBytes []byte, mimeType string, temp float64) (string, string, error) {
	if !c.IsEnabled() {
		return "", "", ErrDisabled
	}
	cleanMime := normalizeAudioMime(mimeType)
	encoded := base64.StdEncoding.EncodeToString(audioBytes)

	contents := make([]geminiContent, 0, len(history)+2)
	if len(history) > 0 && history[0].Role == "model" {
		contents = append(contents, geminiContent{Role: "user", Parts: []geminiPart{{Text: conversationStartMarker}}})
	}
	for _, h := range history {
		role := h.Role
		if role != "model" {
			role = "user"
		}
		contents = append(contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: h.Content}},
		})
	}
	contents = append(contents, geminiContent{
		Role: "user",
		Parts: []geminiPart{
			{InlineData: &inlineData{MimeType: cleanMime, Data: encoded}},
			{Text: "O'quvchining ovozli javobini tingla, avval 🎤 qatorda eshitilgan matnni yoz, keyin javob ber."},
		},
	})

	resp, err := c.callWithFallback(ctx, op, func(model string) geminiRequest {
		return geminiRequest{
			SystemInstruction: &geminiContent{Parts: []geminiPart{{Text: sysPrompt}}},
			Contents:          contents,
			GenerationConfig: &genConfig{
				Temperature:     &temp,
				MaxOutputTokens: 2048,
				ThinkingConfig:  fastThinkingConfig(model),
			},
		}
	})
	if err != nil {
		return "", "", err
	}
	txt := extractText(resp)
	if txt == "" {
		return "", "", errors.New("empty audio response from gemini")
	}
	tr, rep := ParseAudioTurnResponse(txt)
	return tr, rep, nil
}

// ParseAudioTurnResponse splits a Gemini audio-turn reply into the learner transcript and the AI reply.
// If the leading "🎤 ..." line is missing, transcript falls back to "[Ovozli xabar]".
func ParseAudioTurnResponse(raw string) (transcript, reply string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return audioTranscriptFallback, ""
	}
	lines := strings.Split(trimmed, "\n")
	first := strings.TrimSpace(lines[0])
	if strings.HasPrefix(first, "🎤") {
		tr := strings.TrimSpace(strings.TrimPrefix(first, "🎤"))
		rest := strings.TrimSpace(strings.Join(lines[1:], "\n"))
		if tr == "" {
			tr = audioTranscriptFallback
		}
		if rest == "" {
			return tr, trimmed
		}
		return tr, rest
	}
	return audioTranscriptFallback, trimmed
}
