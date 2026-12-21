package curriculum

import "strings"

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

// GrammarCase is one of the six Russian noun cases, with the rule card shown before its drills.
type GrammarCase struct {
	ID          string           `json:"id"` // nom, gen, dat, acc, ins, prep
	Emoji       string           `json:"emoji"`
	NameRu      string           `json:"name_ru"`
	NameUz      string           `json:"name_uz"`
	ShortUz     string           `json:"short_uz"` // button label
	QuestionsRu string           `json:"questions_ru"`
	SummaryUz   string           `json:"summary_uz"`
	UsesUz      []string         `json:"uses_uz"`
	EndingsUz   []string         `json:"endings_uz"`
	Examples    []PracticePhrase `json:"examples"`
}

// CaseDrill asks the learner to put Base into the right form for the gap ("___") in SentenceRu.
type CaseDrill struct {
	ID            string   `json:"id"`
	Case          string   `json:"case"`
	Level         string   `json:"level"`
	SentenceRu    string   `json:"sentence_ru"`
	Base          string   `json:"base"`
	Options       []string `json:"options"`
	CorrectIndex  int      `json:"correct_index"`
	Uz            string   `json:"uz"`
	ExplanationUz string   `json:"explanation_uz"`
}

// Answer returns the correct form, or "" when CorrectIndex is out of range.
func (d CaseDrill) Answer() string {
	if d.CorrectIndex < 0 || d.CorrectIndex >= len(d.Options) {
		return ""
	}
	return d.Options[d.CorrectIndex]
}

// CaseDrillGap marks where the answer goes in CaseDrill.SentenceRu.
const CaseDrillGap = "___"

// Filled returns the sentence with form written into the gap.
func (d CaseDrill) Filled(form string) string {
	return strings.Replace(d.SentenceRu, CaseDrillGap, form, 1)
}

type casesFile struct {
	Cases  []GrammarCase `json:"cases"`
	Drills []CaseDrill   `json:"drills"`
}

// VerbTopic is one verb-trainer category (conjugation, irregular verbs, aspect, motion).
type VerbTopic struct {
	ID         string           `json:"id"`
	Emoji      string           `json:"emoji"`
	NameRu     string           `json:"name_ru"`
	NameUz     string           `json:"name_uz"`
	ShortUz    string           `json:"short_uz"`
	SummaryUz  string           `json:"summary_uz"`
	UsesUz     []string         `json:"uses_uz"`
	PatternsUz []string         `json:"patterns_uz"`
	Examples   []PracticePhrase `json:"examples"`
}

// VerbDrill asks the learner to put Base into the right verb form for the gap ("___") in SentenceRu.
type VerbDrill struct {
	ID            string   `json:"id"`
	Topic         string   `json:"topic"`
	Level         string   `json:"level"`
	SentenceRu    string   `json:"sentence_ru"`
	Base          string   `json:"base"`
	Options       []string `json:"options"`
	CorrectIndex  int      `json:"correct_index"`
	Uz            string   `json:"uz"`
	ExplanationUz string   `json:"explanation_uz"`
}

// Answer returns the correct verb form, or "" when CorrectIndex is out of range.
func (d VerbDrill) Answer() string {
	if d.CorrectIndex < 0 || d.CorrectIndex >= len(d.Options) {
		return ""
	}
	return d.Options[d.CorrectIndex]
}

// Filled returns the sentence with form written into the gap.
func (d VerbDrill) Filled(form string) string {
	return strings.Replace(d.SentenceRu, CaseDrillGap, form, 1)
}

type verbsFile struct {
	Topics []VerbTopic `json:"topics"`
	Drills []VerbDrill `json:"drills"`
}

// StoryParagraph is one paragraph of a graded reading story with stress marks and Uzbek translation.
type StoryParagraph struct {
	Ru     string `json:"ru"`
	Stress string `json:"stress"`
	Uz     string `json:"uz"`
}

// StoryWord is a glossary word attached to a graded story.
type StoryWord struct {
	Ru     string `json:"ru"`
	Stress string `json:"stress"`
	Uz     string `json:"uz"`
}

// StoryQuestion checks comprehension of a story.
type StoryQuestion struct {
	ID            string   `json:"id"`
	PromptUz      string   `json:"prompt_uz"`
	Options       []string `json:"options"`
	CorrectIndex  int      `json:"correct_index"`
	ExplanationUz string   `json:"explanation_uz"`
}

// Story is a short A1–B2 reading story with audio, glossary, and comprehension questions.
type Story struct {
	ID         string           `json:"id"`
	Level      string           `json:"level"`
	Emoji      string           `json:"emoji"`
	TitleRu    string           `json:"title_ru"`
	TitleUz    string           `json:"title_uz"`
	SummaryUz  string           `json:"summary_uz"`
	XPReward   int              `json:"xp_reward"`
	Paragraphs []StoryParagraph `json:"paragraphs"`
	Glossary   []StoryWord      `json:"glossary"`
	Questions  []StoryQuestion  `json:"questions"`
}
