package ai

import (
	"strings"
	"unicode"
)

// ExtractRussianForTTS keeps only the Russian (Cyrillic-dominant) lines of a mixed
// Russian/Uzbek AI reply, stripping markdown characters and 💡 correction notes so
// TTS reads just the Russian response aloud.
func ExtractRussianForTTS(s string) string {
	cleaned := strings.NewReplacer("*", "", "`", "", "_", "").Replace(strings.TrimSpace(s))
	lines := strings.Split(cleaned, "\n")
	var kept []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "💡") { // 💡 marks a correction note, not the reply itself
			continue
		}
		var cyr, lat int
		for _, r := range line {
			if unicode.Is(unicode.Cyrillic, r) {
				cyr++
			} else if unicode.Is(unicode.Latin, r) {
				lat++
			}
		}
		if cyr > 0 && cyr >= lat {
			kept = append(kept, line)
		}
	}
	if len(kept) == 0 {
		return cleaned
	}
	return strings.Join(kept, " ")
}
