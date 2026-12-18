package curriculum

// LessonExample illustrates a grammar point with Russian text, stress mark, phonetic hint, and Uzbek translation.
type LessonExample struct {
	Ru       string `json:"ru"`
	Stress   string `json:"stress"`
	Phonetic string `json:"phonetic"`
	Uz       string `json:"uz"`
}

// GrammarSection is one structured explanation block inside a lesson.
type GrammarSection struct {
	Heading       string          `json:"heading"`
	ExplanationUz string          `json:"explanation_uz"`
	Examples      []LessonExample `json:"examples"`
}

// DialogueLine represents a turn in a short Russian dialogue.
type DialogueLine struct {
	Speaker string `json:"speaker"`
	Ru      string `json:"ru"`
	Uz      string `json:"uz"`
}

// PracticePhrase is a sentence/phrase ready for TTS listening or pronunciation drills.
type PracticePhrase struct {
	Ru     string `json:"ru"`
	Stress string `json:"stress"`
	Uz     string `json:"uz"`
}

// Lesson defines a structured A1/A2/B1 Russian lesson explained in Uzbek.
type Lesson struct {
	ID              string           `json:"id"`
	Level           string           `json:"level"`
	Order           int              `json:"order"`
	TitleUz         string           `json:"title_uz"`
	TitleRu         string           `json:"title_ru"`
	SummaryUz       string           `json:"summary_uz"`
	XPReward        int              `json:"xp_reward"`
	GrammarSections []GrammarSection `json:"grammar_sections"`
	Dialogue        []DialogueLine   `json:"dialogue"`
	PracticePhrases []PracticePhrase `json:"practice_phrases"`
}

// VocabWord is a flashcard entry used in the SM-2 SRS deck.
type VocabWord struct {
	ID        string `json:"id"`
	Level     string `json:"level"`
	Topic     string `json:"topic"`
	Ru        string `json:"ru"`
	Stress    string `json:"stress"`
	Phonetic  string `json:"phonetic"`
	Uz        string `json:"uz"`
	POS       string `json:"pos"`
	ExampleRu string `json:"example_ru"`
	ExampleUz string `json:"example_uz"`
}

// QuizQuestion is used for both placement tests and daily/level quizzes.
type QuizQuestion struct {
	ID            string   `json:"id"`
	Level         string   `json:"level"`
	PromptUz      string   `json:"prompt_uz"`
	PromptRu      string   `json:"prompt_ru"`
	Options       []string `json:"options"`
	CorrectIndex  int      `json:"correct_index"`
	ExplanationUz string   `json:"explanation_uz"`
}

// PronunciationDrill is a curated Russian sentence targeting difficult sounds for Uzbek learners.
type PronunciationDrill struct {
	ID         string `json:"id"`
	Level      string `json:"level"`
	Ru         string `json:"ru"`
	Stress     string `json:"stress"`
	Uz         string `json:"uz"`
	FocusTipUz string `json:"focus_tip_uz"`
}

type quizzesFile struct {
	Placement           []QuizQuestion       `json:"placement"`
	Questions           []QuizQuestion       `json:"questions"`
	PronunciationDrills []PronunciationDrill `json:"pronunciation_drills"`
}

// RolePlayPhrase is a ready-made phrase shown to the learner before a role-play.
type RolePlayPhrase struct {
	Ru     string `json:"ru"`
	Stress string `json:"stress"`
	Uz     string `json:"uz"`
}

// RolePlay is a real-life situation in which the AI plays a character and the learner answers in Russian.
type RolePlay struct {
	ID        string           `json:"id"`
	Level     string           `json:"level"`
	Emoji     string           `json:"emoji"`
	TitleUz   string           `json:"title_uz"`
	RoleUz    string           `json:"role_uz"`
	RoleRu    string           `json:"role_ru"`
	SettingUz string           `json:"setting_uz"`
	GoalsUz   []string         `json:"goals_uz"`
	PersonaRu string           `json:"persona_ru"` // facts and manner for the AI character; not shown to the learner
	OpeningRu string           `json:"opening_ru"`
	OpeningUz string           `json:"opening_uz"`
	NoteUz    string           `json:"note_uz,omitempty"`
	Phrases   []RolePlayPhrase `json:"phrases"`
}
