package ai

import "testing"

func TestParseAudioTurnResponse(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantTr   string
		wantRep  string
	}{
		{
			name:    "with microphone header",
			raw:     "🎤 Я хочу плов и чай.\n\nХорошо! Сейчас принесу.\n🇺🇿 Yaxshi! Hozir olib kelaman.",
			wantTr:  "Я хочу плов и чай.",
			wantRep: "Хорошо! Сейчас принесу.\n🇺🇿 Yaxshi! Hozir olib kelaman.",
		},
		{
			name:    "missing header fallback",
			raw:     "Здравствуйте! Чем могу помочь?\n🇺🇿 Assalomu alaykum! Qanday yordam bera olaman?",
			wantTr:  "[Ovozli xabar]",
			wantRep: "Здравствуйте! Чем могу помочь?\n🇺🇿 Assalomu alaykum! Qanday yordam bera olaman?",
		},
		{
			name:    "empty transcript after icon",
			raw:     "🎤   \n\nПовторите, пожалуйста.",
			wantTr:  "[Ovozli xabar]",
			wantRep: "Повторите, пожалуйста.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr, rep := ParseAudioTurnResponse(tc.raw)
			if tr != tc.wantTr || rep != tc.wantRep {
				t.Fatalf("got (%q, %q), want (%q, %q)", tr, rep, tc.wantTr, tc.wantRep)
			}
		})
	}
}
