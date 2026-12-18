package ai

import (
	"context"
	"fmt"
	"strings"
)

// conversationStartMarker stands in for the missing first user turn when a stored conversation starts with the AI (a role-play opening line).
const conversationStartMarker = "[Начало разговора]"

// RolePlaySetup describes the situation the AI acts out with the learner.
type RolePlaySetup struct {
	TitleUz   string
	RoleRu    string
	PersonaRu string
	SettingUz string
	GoalsUz   []string
}

func (s RolePlaySetup) goalsList() string {
	var sb strings.Builder
	for i, g := range s.GoalsUz {
		fmt.Fprintf(&sb, "%d) %s\n", i+1, g)
	}
	return sb.String()
}

// RolePlayReply answers the learner's line in character. history starts with the character's opening line.
func (c *Client) RolePlayReply(ctx context.Context, setup RolePlaySetup, userLevel string, history []ChatMessage, userText string) (string, error) {
	return c.converse(ctx, "roleplay", buildRolePlayPrompt(setup, userLevel), history, userText, 0.7)
}

// RolePlayReview grades the learner's side of a finished role-play transcript, in Uzbek.
func (c *Client) RolePlayReview(ctx context.Context, setup RolePlaySetup, userLevel, transcript string) (string, error) {
	return c.converse(ctx, "roleplay_review", buildRolePlayReviewPrompt(setup, userLevel), nil, transcript, 0.3)
}

func buildRolePlayPrompt(s RolePlaySetup, userLevel string) string {
	return fmt.Sprintf(`Sen rus tilini o'rganayotgan o'zbek o'quvchi bilan rol o'yini o'ynayapsan. O'quvchi darajasi: %s.
Sening roling: %s.
Vaziyat (o'quvchi ko'rgan tavsif): %s
O'quvchining vazifasi:
%sRoling uchun ma'lumot (faqat sen bilasan, kerak bo'lganda ishlat):
%s

Qoidalar:
- Doim rolda qol: faqat shu odam sifatida ruscha gapir. AI ekaningni, o'qituvchi ekaningni aytma, rol o'yinidan chiqma.
- Har javobda 1–3 ta qisqa gap. Darajaga mos so'zlar: A1 — juda sodda, A2 — sodda, B1 — tabiiy so'zlashuv.
- Suhbatni o'quvchining vazifasi tomon olib bor: kerak bo'lsa savol ber, lekin vazifani o'quvchi o'rniga bajarma.
- O'quvchi o'zbekcha yozsa yoki tushunmasa, gapingni ruschada soddaroq qilib qayta ayt.
- Agar o'quvchi mavzudan tashqari narsa so'rasa yoki yozsa, rolda qolgan holda muloyimlik bilan vaziyatga qaytar.
- "%s" xabari — suhbat boshlanganining belgisi, o'quvchi gapi emas.

Javob formati (aynan shunday, Markdown sarlavha va ro'yxatsiz):
1) Birinchi qator(lar): rolingdagi ruscha javobing.
2) Keyingi qator: 🇺🇿 va uning o'zbekcha tarjimasi.
3) Faqat o'quvchining oxirgi ruscha gapida grammatik yoki so'z xatosi bo'lsa: oxirgi qator 💡 bilan boshlansin — to'g'ri variant «…» va bitta qisqa o'zbekcha izoh. Xato bo'lmasa, bu qatorni umuman yozma.`,
		normalizeLevel(userLevel), s.RoleRu, s.SettingUz, s.goalsList(), s.PersonaRu, conversationStartMarker)
}

func buildRolePlayReviewPrompt(s RolePlaySetup, userLevel string) string {
	return fmt.Sprintf(`Sen o'zbek tilida so'zlashuvchi o'quvchilar uchun rus tili o'qituvchisisan.
Foydalanuvchi xabarida «%s» rol o'yinining matni bor (o'quvchi darajasi: %s, suhbatdoshi: %s).
O'quvchining vazifasi edi:
%s
Faqat o'quvchining («O'quvchi:» bilan boshlangan) gaplarini bahola. Javobni o'zbek tilida, aynan shu tartibda yoz:
**Natija:** X/10 — bitta gapda umumiy baho (darajasiga nisbatan).
**Vazifa:** har bir band uchun ✅ yoki ❌ va bir necha so'z.
**Xatolar:** ko'pi bilan 5 ta, har biri yangi qatorda: «o'quvchi yozgani» → «to'g'ri variant» — qisqa izoh. Xato bo'lmasa: «Jiddiy xato topilmadi».
**Foydali iboralar:** shu vaziyat uchun 3 ta tabiiy ruscha ibora (urg'u belgisi bilan) va o'zbekcha tarjimasi.
Javob ixcham bo'lsin, Telegramda o'qishga qulay.`,
		s.TitleUz, normalizeLevel(userLevel), s.RoleRu, s.goalsList())
}
