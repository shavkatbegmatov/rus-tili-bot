package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	defaultGeminiBaseURL = "https://generativelanguage.googleapis.com"
	fastFallbackModel    = "gemini-3.5-flash-lite"
	fastTTSFallbackModel = "gemini-3.8-flash-lite-tts"
)

var (
	// ErrDisabled is returned when GEMINI_API_KEY is not configured.
	ErrDisabled = errors.New("gemini api is not configured")
)

// ChatMessage represents a single turn in conversation history.
type ChatMessage struct {
	Role    string `json:"role"` // "user" or "model"
	Content string `json:"content"`
}

// Client calls the Gemini REST API for text tutoring, multimodal pronunciation coaching, and TTS.
type Client struct {
	apiKey   string
	model    string
	ttsModel string
	ttsVoice string
	baseURL  string
	http     *http.Client
}

// NewClient constructs a Gemini API client. Empty apiKey leaves the client disabled without error.
func NewClient(apiKey, model, ttsModel, ttsVoice string) *Client {
	if model == "" {
		model = fastFallbackModel
	}
	if ttsModel == "" {
		ttsModel = "gemini-3.8-flash-tts"
	}
	if ttsVoice == "" {
		ttsVoice = "Kore"
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", addr)
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 35 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &Client{
		apiKey:   strings.TrimSpace(apiKey),
		model:    model,
		ttsModel: ttsModel,
		ttsVoice: ttsVoice,
		baseURL:  defaultGeminiBaseURL,
		http:     &http.Client{Timeout: 40 * time.Second, Transport: transport},
	}
}

// SetBaseURL overrides the API base URL (used in tests).
func (c *Client) SetBaseURL(u string) {
	c.baseURL = strings.TrimRight(u, "/")
}

// IsEnabled reports whether an API key is configured.
func (c *Client) IsEnabled() bool {
	return c != nil && c.apiKey != ""
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  *genConfig      `json:"generationConfig,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text           string          `json:"text,omitempty"`
	Thought        bool            `json:"thought,omitempty"`
	InlineData     *inlineData     `json:"inlineData,omitempty"`
	SpeechMetadata *speechMetadata `json:"speechMetadata,omitempty"`
}

type speechMetadata struct {
	Speaker string `json:"speaker,omitempty"`
	Style   string `json:"style,omitempty"`
}

type inlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type genConfig struct {
	Temperature        *float64        `json:"temperature,omitempty"`
	MaxOutputTokens    int             `json:"maxOutputTokens,omitempty"`
	ThinkingConfig     *thinkingConfig `json:"thinkingConfig,omitempty"`
	ResponseModalities []string        `json:"responseModalities,omitempty"`
	SpeechConfig       *speechConfig   `json:"speechConfig,omitempty"`
}

type thinkingConfig struct {
	ThinkingLevel  string `json:"thinkingLevel,omitempty"`
	ThinkingBudget *int   `json:"thinkingBudget,omitempty"`
}

type speechConfig struct {
	VoiceConfig voiceConfig `json:"voiceConfig"`
}

type voiceConfig struct {
	PrebuiltVoiceConfig prebuiltVoiceConfig `json:"prebuiltVoiceConfig"`
}

type prebuiltVoiceConfig struct {
	VoiceName string `json:"voiceName"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

// Chat sends a tutoring request in mode ("chat", "fix", or "translate") adapted to userLevel.
func (c *Client) Chat(ctx context.Context, mode, userLevel string, history []ChatMessage, userText string) (string, error) {
	return c.converse(ctx, "chat", buildSystemPrompt(mode, userLevel), history, userText, 0.6)
}

// AnalyzeWord returns a concise Uzbek grammatical breakdown (stress, declension/conjugation, examples) for a Russian word.
func (c *Client) AnalyzeWord(ctx context.Context, word, userLevel string) (string, error) {
	sys := "Sen rus tili o‘qituvchisisan. Foydalanuvchi o‘zbek tilida o‘qiydi (daraja: " + normalizeLevel(userLevel) + "). " +
		"Berilgan ruscha so‘z uchun qisqa va aniq tahlil ber (Telegram uchun, markdown jadvallarsiz):\n" +
		"1) Urg‘u va talaffuz (kirillcha urg‘u belgisi + o‘zbekcha o‘qilishi)\n" +
		"2) Ma’nosi, so‘z turkumi va jinsi (ot bo‘lsa м/ж/ср, fe’l bo‘lsa НСВ/СВ juftligi)\n" +
		"3) Turlanishi (6 kelishik: И, Р, Д, В, Т, П) yoki hozirgi zamon tuslanishi (я, ты, он/она, мы, вы, они)\n" +
		"4) 2 ta qisqa hayotiy misol (ruscha + o‘zbekcha tarjima)."
	return c.converse(ctx, "word_analyze", sys, nil, strings.TrimSpace(word), 0.3)
}

// converse runs one text turn: the system prompt, the earlier turns and the new user message.
func (c *Client) converse(ctx context.Context, op, sysPrompt string, history []ChatMessage, userText string, temp float64) (string, error) {
	if !c.IsEnabled() {
		return "", ErrDisabled
	}

	contents := make([]geminiContent, 0, len(history)+2)
	if len(history) > 0 && history[0].Role == "model" {
		// Gemini expects the conversation to start with a user turn; a role-play starts with the character's line.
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
		Role:  "user",
		Parts: []geminiPart{{Text: userText}},
	})

	resp, err := c.callWithFallback(ctx, op, func(model string) geminiRequest {
		return geminiRequest{
			SystemInstruction: &geminiContent{
				Parts: []geminiPart{{Text: sysPrompt}},
			},
			Contents: contents,
			GenerationConfig: &genConfig{
				Temperature:     &temp,
				MaxOutputTokens: 2048,
				ThinkingConfig:  fastThinkingConfig(model),
			},
		}
	})
	if err != nil {
		return "", err
	}
	if txt := extractText(resp); txt != "" {
		return txt, nil
	}
	return "", errors.New("empty response from gemini")
}

// EvaluatePronunciation sends learner audio to Gemini for transcription and Uzbek pronunciation coaching.
func (c *Client) EvaluatePronunciation(ctx context.Context, userLevel, targetPhrase string, audioBytes []byte, mimeType string) (string, error) {
	if !c.IsEnabled() {
		return "", ErrDisabled
	}
	cleanMime := normalizeAudioMime(mimeType)
	var prompt strings.Builder
	prompt.WriteString("Sen o‘zbek tilida so‘zlashuvchi o‘quvchilar uchun rus tili talaffuzi bo‘yicha mehribon va aniq ustozsan. ")
	prompt.WriteString("Foydalanuvchining darajasi: " + normalizeLevel(userLevel) + ". ")
	if strings.TrimSpace(targetPhrase) != "" {
		prompt.WriteString(fmt.Sprintf("Maqsadli ruscha ibora: «%s».\n", targetPhrase))
		prompt.WriteString("Audio yozuvni tinglab quyidagi tartibda qisqa va aniq javob ber:\n")
		prompt.WriteString("1) Eshitilgan matn: (o‘quvchi aytgan ruscha gap)\n")
		prompt.WriteString("2) Talaffuz bahosi: X/10\n")
		prompt.WriteString("3) Tahlil (o‘zbekcha): urg‘u (ударение), ы/и, щ/ш, юмшоқ «ь» va «аканье» bo‘yicha aniq maslahat.\n")
		prompt.WriteString("4) Keyingi qisqa mashq gapi (ruscha + o‘zbekcha tarjima).")
	} else {
		prompt.WriteString("Audio yozuvni tinglab quyidagi tartibda javob ber:\n")
		prompt.WriteString("1) Eshitilgan matn: (ruscha)\n")
		prompt.WriteString("2) To‘g‘rilangan tabiiy variant (agar xato bo‘lsa)\n")
		prompt.WriteString("3) Talaffuz va grammatika bo‘yicha qisqa o‘zbekcha izoh + davom ettirish uchun 1 ta savol (ruscha va o‘zbekcha).")
	}

	temp := 0.4
	encodedAudio := base64.StdEncoding.EncodeToString(audioBytes)
	promptStr := prompt.String()
	resp, err := c.callWithFallback(ctx, "pronounce", func(model string) geminiRequest {
		return geminiRequest{
			Contents: []geminiContent{
				{
					Role: "user",
					Parts: []geminiPart{
						{InlineData: &inlineData{
							MimeType: cleanMime,
							Data:     encodedAudio,
						}},
						{Text: promptStr},
					},
				},
			},
			GenerationConfig: &genConfig{
				Temperature:     &temp,
				MaxOutputTokens: 2048,
				ThinkingConfig:  fastThinkingConfig(model),
			},
		}
	})
	if err != nil {
		return "", err
	}
	if txt := extractText(resp); txt != "" {
		return txt, nil
	}
	return "", errors.New("empty pronunciation evaluation from gemini")
}

// SynthesizeSpeech generates WAV audio of natural Russian pronunciation using Gemini TTS.
func (c *Client) SynthesizeSpeech(ctx context.Context, text string) ([]byte, error) {
	if !c.IsEnabled() {
		return nil, ErrDisabled
	}
	cleanText := strings.TrimSpace(text)
	if cleanText == "" {
		return nil, errors.New("empty tts text")
	}

	resp, err := c.generateContent(ctx, c.ttsModel, buildTTSRequest(c.ttsModel, c.ttsVoice, cleanText))
	if err != nil && isRetryableOrNotFound(err) && ctx.Err() == nil {
		slog.Warn("gemini tts failed", "model", c.ttsModel, "err", err)
		retryModel := c.ttsModel
		if c.ttsModel != fastTTSFallbackModel {
			retryModel = fastTTSFallbackModel
		} else {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(400 * time.Millisecond):
			}
		}
		slog.Info("retrying gemini tts", "model", retryModel)
		resp, err = c.generateContent(ctx, retryModel, buildTTSRequest(retryModel, c.ttsVoice, cleanText))
	}
	if err != nil {
		return nil, err
	}
	for _, cand := range resp.Candidates {
		for _, p := range cand.Content.Parts {
			if p.InlineData != nil && p.InlineData.Data != "" {
				raw, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
				if err != nil {
					return nil, fmt.Errorf("decode tts audio: %w", err)
				}
				return EnsureWAV(raw, p.InlineData.MimeType), nil
			}
		}
	}
	return nil, errors.New("no audio returned from gemini tts")
}

func buildTTSRequest(model, voice, cleanText string) geminiRequest {
	var part geminiPart
	if strings.HasPrefix(strings.ToLower(model), "gemini-2.5") {
		part = geminiPart{
			Text: "Read aloud clearly in natural standard Russian at a comfortable pace for a language learner, with accurate word stress: " + cleanText,
		}
	} else {
		// Gemini 3.8+ TTS treats text as a strict verbatim transcript; style lives in speechMetadata.
		part = geminiPart{
			Text: cleanText,
			SpeechMetadata: &speechMetadata{
				Style: "clear, warm standard Russian pronunciation at a comfortable pace for a language learner",
			},
		}
	}

	return geminiRequest{
		Contents: []geminiContent{
			{
				Role:  "user",
				Parts: []geminiPart{part},
			},
		},
		GenerationConfig: &genConfig{
			ResponseModalities: []string{"AUDIO"},
			SpeechConfig: &speechConfig{
				VoiceConfig: voiceConfig{
					PrebuiltVoiceConfig: prebuiltVoiceConfig{VoiceName: voice},
				},
			},
		},
	}
}

func (c *Client) generateContent(ctx context.Context, model string, payload geminiRequest) (geminiResponse, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return geminiResponse{}, err
	}

	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.baseURL, model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return geminiResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return geminiResponse{}, errors.New("gemini javob berish vaqti tugadi (timeout)")
		}
		return geminiResponse{}, fmt.Errorf("gemini ulanish xatosi (%s): %v", model, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 12*1024*1024))
	if err != nil {
		return geminiResponse{}, fmt.Errorf("read gemini response: %w", err)
	}

	var parsed geminiResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return geminiResponse{}, fmt.Errorf("gemini status %d: invalid json", resp.StatusCode)
	}
	if resp.StatusCode >= 400 || parsed.Error != nil {
		msg := fmt.Sprintf("http %d", resp.StatusCode)
		if parsed.Error != nil && parsed.Error.Message != "" {
			msg = fmt.Sprintf("code %d: %s", parsed.Error.Code, parsed.Error.Message)
		}
		return geminiResponse{}, &apiError{statusCode: resp.StatusCode, msg: msg}
	}
	return parsed, nil
}

type apiError struct {
	statusCode int
	msg        string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("gemini api error (%s)", e.msg)
}

func (c *Client) callWithFallback(ctx context.Context, op string, buildReq func(model string) geminiRequest) (geminiResponse, error) {
	attemptCtx := ctx
	var cancel context.CancelFunc
	if c.model != fastFallbackModel {
		attemptCtx, cancel = context.WithTimeout(ctx, 22*time.Second)
	}
	start := time.Now()
	resp, err := c.generateContent(attemptCtx, c.model, buildReq(c.model))
	if cancel != nil {
		cancel()
	}
	if err == nil {
		return resp, nil
	}
	slog.Warn("gemini call failed", "op", op, "model", c.model, "elapsed_ms", time.Since(start).Milliseconds(), "err", err)

	if ctx.Err() != nil || !isRetryableOrNotFound(err) {
		return geminiResponse{}, err
	}

	retryModel := c.model
	if c.model != fastFallbackModel && (op == "pronounce" || isTimeoutErr(err) || isStatusRetryable(err) || isNotFoundErr(err)) {
		retryModel = fastFallbackModel
	}

	if retryModel == c.model {
		select {
		case <-ctx.Done():
			return geminiResponse{}, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	slog.Info("retrying gemini call", "op", op, "model", retryModel)
	retryStart := time.Now()
	resp2, err2 := c.generateContent(ctx, retryModel, buildReq(retryModel))
	if err2 != nil {
		slog.Warn("gemini retry failed", "op", op, "model", retryModel, "elapsed_ms", time.Since(retryStart).Milliseconds(), "err", err2)
		return geminiResponse{}, err2
	}
	return resp2, nil
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "timeout")
}

func isStatusRetryable(err error) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.statusCode == http.StatusTooManyRequests || ae.statusCode >= 500
	}
	return false
}

func isNotFoundErr(err error) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.statusCode == http.StatusNotFound
	}
	return false
}

func isRetryable(err error) bool {
	if isTimeoutErr(err) || isStatusRetryable(err) {
		return true
	}
	var ae *apiError
	if errors.As(err, &ae) {
		return false
	}
	// Network/transport failure before getting an API error response.
	return true
}

func isRetryableOrNotFound(err error) bool {
	return isRetryable(err) || isNotFoundErr(err)
}

func buildSystemPrompt(mode, userLevel string) string {
	lvl := normalizeLevel(userLevel)
	switch mode {
	case "fix":
		return fmt.Sprintf(`Sen o'zbek tilida so'zlashuvchi o'quvchilar uchun rus tili grammatikasi bo'yicha ustozsan (daraja: %s).
Foydalanuvchi ruscha gap yoki matn yuboradi. Vazifang:
1) Agar xato bo'lsa, to'g'rilangan ruscha gapni yoz (muhim so'zlarda urg'u belgisi bilan).
2) Har bir xatoni o'zbek tilida sodda tushuntir (jins/род, kelishik/падеж, zamon, НСВ/СВ).
3) Agar gap allaqachon to'g'ri bo'lsa, maqtab qo'y va yanada tabiiyroq so'zlashuv variantini ko'rsat.
Javob lo'nda va tushunarli bo'lsin.`, lvl)
	case "translate":
		return fmt.Sprintf(`Sen o'zbek <-> rus tillari bo'yicha professional til o'qituvchisi va tarjimonsan (o'quvchi darajasi: %s).
Foydalanuvchi o'zbekcha yoki ruscha so'z/gap yuboradi:
- Agar o'zbekcha bo'lsa: ruscha aniq tarjimasini (urg'u belgisi bilan), talaffuz izohini va 2 ta hayotiy misol gapini ber.
- Agar ruscha bo'lsa: o'zbekcha tabiiy tarjimasini, muhim grammatik shaklini va qo'llanilish kontekstini tushuntir.
Javob qisqa, tartibli va o'zbek tilida bo'lsin.`, lvl)
	default: // "chat"
		return fmt.Sprintf(`Sen "Анна" ismli mehribon rus tili repetitorisan. O'quvchi — o'zbek tilida so'zlashuvchi, joriy darajasi: %s.
Qoidalar:
- Rus tilida o'quvchi darajasiga mos tabiiy javob yoz (A1 uchun qisqa va sodda gaplar, B1 uchun boyroq, B2 uchun tabiiy rasmiy/so'zlashuv uslubi va idiomalar).
- Agar o'quvchi ruscha yozishda xato qilsa, muloyimlik bilan to'g'ri variantni ko'rsat va o'zbekcha qisqa izoh ber.
- Ruscha javobing ostida o'zbekcha qisqa tarjimasini keltir.
- Oxirida suhbatni davom ettirish uchun bitta qiziq savol ber.
Javob hajmi ixcham bo'lsin (Telegramda o'qishga qulay).`, lvl)
	}
}

func normalizeLevel(lvl string) string {
	switch strings.ToUpper(strings.TrimSpace(lvl)) {
	case "A2", "B1", "B2":
		return strings.ToUpper(strings.TrimSpace(lvl))
	default:
		return "A1"
	}
}

func normalizeAudioMime(mime string) string {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	switch base {
	case "audio/ogg", "audio/wav", "audio/mp3", "audio/mpeg", "audio/webm", "audio/mp4", "audio/aac", "audio/flac":
		return base
	case "audio/x-wav":
		return "audio/wav"
	default:
		return "audio/ogg"
	}
}

func fastThinkingConfig(model string) *thinkingConfig {
	m := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(m, "gemini-2.5") {
		zero := 0
		return &thinkingConfig{ThinkingBudget: &zero}
	}
	if strings.HasPrefix(m, "gemini-3") && strings.Contains(m, "flash-lite") {
		return &thinkingConfig{ThinkingLevel: "MINIMAL"}
	}
	if strings.HasPrefix(m, "gemini-3") || strings.HasPrefix(m, "gemini-4") {
		return &thinkingConfig{ThinkingLevel: "LOW"}
	}
	return nil
}

func extractText(resp geminiResponse) string {
	var out []string
	for _, cand := range resp.Candidates {
		for _, p := range cand.Content.Parts {
			if p.Thought {
				continue
			}
			if txt := strings.TrimSpace(p.Text); txt != "" {
				out = append(out, txt)
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return strings.Join(out, "\n")
}

// IsQuotaErr reports whether err is an HTTP 429 rate/quota exhaustion error.
func IsQuotaErr(err error) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.statusCode == http.StatusTooManyRequests
	}
	return false
}

// FriendlyErrorUz returns a concise user-facing Uzbek error message without raw URLs or internal dumps.
func FriendlyErrorUz(err error) string {
	if err == nil {
		return ""
	}
	if IsQuotaErr(err) {
		return "Kunlik bepul AI limiti vaqtincha tugadi. Birozdan keyin qayta urinib ko‘ring."
	}
	if isTimeoutErr(err) {
		return "AI serveri o‘z vaqtida javob bermadi. Qayta urinib ko‘ring."
	}
	if errors.Is(err, ErrDisabled) {
		return "AI xizmati sozlanmagan."
	}
	return "AI xizmatida vaqtincha uzilish yuz berdi. Birozdan keyin qayta urinib ko‘ring."
}
