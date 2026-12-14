# 🇷🇺 Rus Tili Akademiyasi — Telegram Bot + Mini App

O‘zbek tilida so‘zlashuvchi o‘quvchilar uchun rus tilini o‘rgatuvchi **Go + SQLite (WAL) + Gemini AI + Telegram Mini App** platformasi.

## ⚡ Nima uchun Go + SQLite WAL?
- **Minimal RAM:** bo‘sh turganda ~15–25 MB, faol yuklamada `GOMEMLIMIT=96MiB` / `MemoryMax=128M` chegarasida barqaror ishlaydi.
- **Zero external DB server:** SQLite WAL (`modernc.org/sqlite`) bitta faylda ishlaydi, `CGO_ENABLED=0` bilan sof statik bitta binary chiqadi.
- **Hammasi ichida (`go:embed`):** SQLite migratsiyalari, A1–B1 darslar, 105 ta lug‘at so‘zi, testlar va Telegram Mini App SPA bitta binary ichiga joylangan.

## ✨ Imkoniyatlar
- **📚 Bosqichma-bosqich darslar (A1, A2, B1):** O‘zbekcha tushuntirish, urg‘ular (`ударение`), fonetik yordam, dialog va audio iboralar.
- **🃏 Aqlli so‘z yodlash (SM-2 SRS):** Qayta / Qiyin / Yaxshi / Oson tugmalari va takrorlash oralig‘i prognozi.
- **🎯 Kunlik test va 🧭 Daraja aniqlash testi:** 12 savolli placement test natijasiga ko‘ra A1/A2/B1 darajasini avtomatik belgilash.
- **🤖 Gemini AI Repetitor:** Erkin ruscha suhbat (`chat`), grammatik xato tekshirish (`fix`), aqlli tarjima (`translate`) va kunlik AI limit nazorati.
- **🎙 Ovozli talaffuz tahlili + TTS kesh:** Telegram ovozli xabarlari yoki Mini App mikrofoni orqali talaffuzni baholash, hamda `<DATA_DIR>/tts_cache/` disk keshli Gemini TTS (API kalit bo‘lmasa Mini App brauzer `ru-RU` ovoziga avtomatik tushadi).
- **🏆 Streak & Reyting:** Toshkent vaqti (`UTC+5`) bo‘yicha kunlik streak, XP maqsadi va umumiy reyting.

---

## 💻 Lokal ishga tushirish

1. `.env.example` dan `.env` yarating:
   ```powershell
   Copy-Item .env.example .env
   ```
2. Faqat Mini App ni brauzerda ko‘rish uchun `.env` da `DEV_MODE=true` qiling (`TELEGRAM_BOT_TOKEN` bo‘sh bo‘lsa ham HTTP server `http://localhost:8080` da ishga tushadi).
3. Telegram botni ulash uchun `@BotFather` dan olingan tokenni `TELEGRAM_BOT_TOKEN=...` ga yozing, AI va ovoz funksiyalari uchun `GEMINI_API_KEY=...` qo‘shing (`DEV_MODE=false`).
4. Ishga tushiring:
   ```powershell
   go run ./cmd/bot
   ```

---

## 🚀 VPS ga Deploy qilish (Ubuntu/Debian)

1. Windows’dan statik Linux binary yig‘ing:
   ```powershell
   .\deploy\build-linux.ps1
   ```
2. Serverga yuklang:
   ```bash
   sudo mkdir -p /opt/rus-tili-bot/data
   scp dist/rus-tili-bot-linux-amd64 root@YOUR_VPS_IP:/opt/rus-tili-bot/
   scp .env.example root@YOUR_VPS_IP:/opt/rus-tili-bot/.env
   ```
3. Serverda `/opt/rus-tili-bot/.env` ni to‘ldiring (`TELEGRAM_BOT_TOKEN`, `GEMINI_API_KEY`, `WEBAPP_URL=https://sizning-domeningiz.uz`, webhook kerak bo‘lsa `TELEGRAM_WEBHOOK_URL=https://sizning-domeningiz.uz`).
4. `systemd` servisini yoqing:
   ```bash
   sudo useradd -r -s /bin/false rusbot || true
   sudo chown -R rusbot:rusbot /opt/rus-tili-bot
   sudo chmod +x /opt/rus-tili-bot/rus-tili-bot-linux-amd64
   sudo cp deploy/rus-tili-bot.service /etc/systemd/system/
   sudo systemctl daemon-reload
   sudo systemctl enable --now rus-tili-bot
   sudo systemctl status rus-tili-bot
   ```
5. HTTPS (Telegram Mini App va Webhook uchun majburiy) uchun **Caddy** (`deploy/Caddyfile.example`) ni sozlang — Let’s Encrypt sertifikatini avtomatik oladi.
