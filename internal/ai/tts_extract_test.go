package ai

import "testing"

func TestExtractRussianForTTS(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "roleplay with translation and correction",
			in:   "Здравствуйте! Что будете заказывать?\n🇺🇿 Assalomu alaykum! Nima buyurtma qilasiz?\n💡 «Я хочу плов» — to‘g‘ri variant.",
			want: "Здравствуйте! Что будете заказывать?",
		},
		{
			name: "multiline russian with markdown",
			in:   "**Привет!**\nКак _дела_?\n\nSalom, qalaysiz?",
			want: "Привет! Как дела?",
		},
		{
			name: "only latin fallback",
			in:   "Salom!",
			want: "Salom!",
		},
		{
			name: "correction line with mostly cyrillic skipped",
			in:   "Отлично, вот ваш чай.\n💡 Можно сказать: «Мне один чай, пожалуйста»",
			want: "Отлично, вот ваш чай.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractRussianForTTS(tc.in); got != tc.want {
				t.Fatalf("ExtractRussianForTTS(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
