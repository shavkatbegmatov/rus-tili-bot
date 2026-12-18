# 🇷🇺 Rus Tili Akademiyasi — Telegram Bot + Mini App

O‘zbek tilida so‘zlashuvchi o‘quvchilar uchun rus tilini o‘rgatuvchi **Go + SQLite (WAL) + Gemini AI + Telegram Mini App** platformasi.

## ⚡ Nima uchun Go + SQLite WAL?
- **Minimal RAM:** bo‘sh turganda ~15–25 MB, faol yuklamada `GOMEMLIMIT=96MiB` / `MemoryMax=128M` chegarasida barqaror ishlaydi.
- **Zero external DB server:** SQLite WAL (`modernc.org/sqlite`) bitta faylda ishlaydi, `CGO_ENABLED=0` bilan sof statik bitta binary chiqadi.
- **Hammasi ichida (`go:embed`):** SQLite migratsiyalari, A1–B1 darslar (33 ta), 225 ta lug‘at so‘zi, 9 ta rol o‘yini, 72 ta kelishik mashqi, testlar va Telegram Mini App SPA bitta binary ichiga joylangan.

## ✨ Imkoniyatlar
- **📚 Bosqichma-bosqich darslar (A1, A2, B1):** O‘zbekcha tushuntirish, urg‘ular (`ударение`), fonetik yordam, dialog va audio iboralar.
- **🃏 Aqlli so‘z yodlash (SM-2 SRS):** Qayta / Qiyin / Yaxshi / Oson tugmalari va takrorlash oralig‘i prognozi.
- **🎯 Kunlik test va 🧭 Daraja aniqlash testi:** 12 savolli placement test natijasiga ko‘ra A1/A2/B1 darajasini avtomatik belgilash.
- **🧩 Kelishik trenajyori (`/cases`):** 6 kelishikning har biri uchun qisqa qoida (savollar, qachon ishlatilishi, qo‘shimchalar, urg‘uli misollar) va jami 72 ta mashq: gapdagi bo‘sh joyga so‘zning to‘g‘ri shaklini tanlash, javobdan keyin tarjima va izoh. Bitta kelishik bo‘yicha 6 ta yoki aralash 8 ta savol; avval o‘quvchi darajasidagi va kam to‘g‘ri javob berilgan gaplar so‘raladi. Xato qilingan gaplar «Xatolarim» bo‘limida qayta so‘raladi va to‘g‘ri javobdan keyin ro‘yxatdan chiqadi. Menyuda har bir kelishik bo‘yicha to‘g‘ri javoblar ulushi ko‘rinadi. AI ishlatilmaydi. Hozircha faqat botda.
- **🤖 Gemini AI Repetitor:** Erkin ruscha suhbat (`chat`), grammatik xato tekshirish (`fix`), aqlli tarjima (`translate`) va kunlik AI limit nazorati.
- **🎭 Rol o‘yinlari (`/roleplay`):** 9 ta hayotiy vaziyat (A1: kafe, bozor, taksi; A2: shifokor, kvartira ijarasi, kiyim do‘koni; B1: ish suhbati, bankka shikoyat, patent uchun hujjat). AI suhbatdosh rolini o‘ynaydi, har javobda o‘zbekcha tarjima va xato bo‘lsa tuzatish beradi; 8 ta javobdan keyin yoki istalgan payt baho (X/10), vazifa bajarilishi, xatolar va foydali iboralar bilan tahlil. Hozircha faqat botda.
- **🎙 Ovozli talaffuz tahlili:** Telegram ovozli xabarlari yoki Mini App mikrofoni orqali talaffuzni 10 ballik tizimda baholash.
- **🔊 Audio (TTS):** Gemini TTS → arzonroq Gemini TTS modeli → lokal **Piper** (`ru_RU-irina-medium`, bepul va cheksiz) → brauzerning `ru-RU` ovozi. Audio `<DATA_DIR>/tts_cache/` da keshlanadi.
- **🏆 Streak & Reyting:** Toshkent vaqti (`UTC+5`) bo‘yicha kunlik streak va XP maqsadi. Reyting (`/leaderboard`, Mini App) ikki xil: **haftalik** — dushanbadan yakshanbagacha to‘plangan XP, har dushanba 00:00 da hamma 0 dan boshlaydi, o‘tgan hafta g‘oliblari ham ko‘rsatiladi; **umumiy** — jami XP. Reytingda va profilda streak joriy holati bilan ko‘rsatiladi (uzilgan streak — 0).
- **🧊 Streak muzlatish (`/streak`, Mini App):** 100 XP evaziga olinadi, bir vaqtda ko‘pi bilan 2 ta. O‘quvchi bir yoki bir necha kun mashq qilmasa, qaytganida har o‘tkazib yuborilgan kun uchun bittadan muzlatish sarflanadi va streak uzilmaydi; muzlatish yetmasa, streak 1 dan boshlanadi va muzlatishlar saqlanib qoladi. XP umumiy hisobdan olinadi, haftalik reyting va kunlik maqsaddagi XP kamaymaydi. Eslatma xabari muzlatish streakni saqlab turganini aytadi.
- **⏰ Kunlik eslatma:** Kunlik XP maqsadi bajarilmagan kuni bot o‘quvchi tanlagan soatda (standart 20:00) bitta eslatma yuboradi: streak, maqsadgacha qolgan XP va takrorlash kutayotgan so‘zlar soni bilan. Vaqt `/reminder` yoki profil orqali o‘zgartiriladi yoki o‘chiriladi. Bir hafta mashq qilmagan yoki oxirgi bir soatda botdan foydalangan o‘quvchiga eslatma yuborilmaydi, botni bloklaganlar o‘tkazib yuboriladi.
- **📈 Admin statistikasi (`/stats`):** Faqat `ADMIN_TELEGRAM_IDS` dagi foydalanuvchilarga, shaxsiy chatda. O‘quvchilar, yangi va faollar soni, ertasi kuni / birinchi haftada qaytganlar ulushi, darslar, testlar, AI sarfi va eslatmalar holati. Faqat umumiy sonlar ko‘rsatiladi, hech kimning ismi yoki ID’si chiqmaydi.
- **🚨 Xatolar haqida xabar:** Prod'da jiddiy xato bo‘lsa (Mini App 500, panic, zaxira yoki eslatma xatosi), bot adminlarga Telegram'da yozadi. Bir xil xato 30 daqiqada bir marta yuboriladi, qolganlari soni keyingi xabarda ko‘rsatiladi.

### XP qoidalari
| Faoliyat | XP |
|---|---|
| Darsni yakunlash | darsdagi `xp_reward`, faqat birinchi marta |
| Daraja testi | `30 + 5 × to‘g‘ri javob`, faqat birinchi marta |
| Kunlik test | `15 + 10 × to‘g‘ri javob`, kuniga 5 tagacha |
| Kelishik trenajyori | `5 × to‘g‘ri javob`, kuniga 5 ta mashqqacha |
| So‘z takrorlash (SRS) | 5 XP, har bir so‘z uchun kuniga bir marta |
| AI suhbat / talaffuz tahlili | 5 / 15 XP, kunlik AI limiti doirasida |
| Streak muzlatish | −100 XP (sotib olish), umumiy hisobdan |
| Rol o‘yini | har javob uchun 5 XP; tahlil olinganda yana 20 XP (kamida 3 ta javob bo‘lsa) |

Testlar server bergan savollar bo‘yicha baholanadi va har bir test sessiyasi bir marta topshiriladi.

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
5. Testlar:
   ```powershell
   go vet ./... ; go test ./...
   ```

## ⚙️ Sozlamalar (`.env`)

| O‘zgaruvchi | Standart | Izoh |
|---|---|---|
| `TELEGRAM_BOT_TOKEN` | — | `@BotFather` tokeni |
| `TELEGRAM_WEBHOOK_URL` | — | HTTPS domen. Bo‘sh bo‘lsa long polling ishlaydi va `/telegram/webhook` yopiq |
| `TELEGRAM_WEBHOOK_SECRET` | tasodifiy | Faqat `A-Z a-z 0-9 _ -`. Webhook rejimida bo‘sh qolsa, har ishga tushishda yangisi yaratiladi |
| `WEBAPP_URL` | — | Mini App HTTPS manzili |
| `HTTP_ADDR` | `:8080` | HTTP server manzili |
| `DATA_DIR` | `./data` | Baza, TTS kesh va zaxira nusxalari papkasi |
| `GEMINI_API_KEY` | — | Bo‘sh bo‘lsa AI repetitor va Gemini TTS o‘chiq |
| `GEMINI_MODEL` | `gemini-3.5-flash-lite` | Suhbat va talaffuz modeli |
| `GEMINI_TTS_MODEL` / `GEMINI_TTS_VOICE` | `gemini-3.8-flash-tts` / `Kore` | TTS modeli va ovozi |
| `AI_DAILY_LIMIT` | `40` | Foydalanuvchiga kunlik AI so‘rovlar. Gemini xato bersa, so‘rov limitga qaytariladi |
| `TTS_CACHE_MAX_MB` | `512` | Audio keshi chegarasi. Oshsa, eng uzoq ishlatilmagan fayllar o‘chiriladi |
| `BACKUP_INTERVAL_HOURS` / `BACKUP_KEEP` | `24` / `7` | Baza zaxirasi oralig‘i va saqlanadigan nusxalar soni (`0` zaxirani o‘chiradi) |
| `BACKUP_S3_ENDPOINT` / `BACKUP_S3_BUCKET` | — | Nusxani S3-mos xizmatga ham yuklash (R2: `https://<ACCOUNT_ID>.r2.cloudflarestorage.com`) |
| `BACKUP_S3_ACCESS_KEY_ID` / `BACKUP_S3_SECRET_ACCESS_KEY` | — | S3 kalitlari. To‘rttala `BACKUP_S3_*` birga beriladi, aks holda bot ishga tushmaydi |
| `BACKUP_S3_REGION` / `BACKUP_S3_PREFIX` | `auto` / `rus-tili-bot/` | R2 uchun `auto` |
| `BACKUP_TELEGRAM_CHAT_ID` | — | Nusxani shu Telegram chatiga ham yuborish. ID’ni bilish uchun botga `/chatid` yozing |
| `ADMIN_TELEGRAM_IDS` | — | `/stats` ishlata oladigan Telegram foydalanuvchi ID’lari, vergul bilan. O‘z ID’ingizni bilish uchun botga shaxsiy chatda `/chatid` yozing |
| `REMINDERS_ENABLED` | `true` | Kunlik eslatmalarni butunlay o‘chirish uchun `false` |
| `ALERTS_ENABLED` | `true` | Jiddiy xatolar (Mini App 500, panic, zaxira xatosi) haqida `ADMIN_TELEGRAM_IDS` ga Telegram xabari. Bir xil xato 30 daqiqada bir marta, soatiga 20 tagacha |
| `WORKER_COUNT` | `8` | Telegram update’larni qayta ishlovchi goroutine’lar |
| `PIPER_BIN` / `PIPER_MODEL` | `/app/piper/...` | Lokal Piper TTS (Docker image ichida tayyor) |
| `DEV_MODE` | `false` | Telegram `initData` siz lokal sinov. **Productionda doim `false`** |

---

## 🚀 Deploy: GitHub Actions → GHCR → Coolify (asosiy yo‘l)

`main` ga har push qilinganda `.github/workflows/docker-publish.yml`:
1. `go vet` va `go test` ni ishga tushiradi.
2. Docker image yig‘adi va uni `.github/scripts/smoke-test-image.sh` bilan sinaydi: bot `app` foydalanuvchisi nomidan ishlayotgani, `/data` egasi, `/healthz` va Piper audio tekshiriladi.
3. Faqat sinov o‘tsa, image `ghcr.io/shavkatbegmatov/rus-tili-bot` ga push qilinadi.
4. Coolify deployini chaqiradi va `/api/version` yangi commit’ni ko‘rsatguncha kutadi.

Docker image haqida:
- Bot root emas, `app` (uid 10001) foydalanuvchisi nomidan ishlaydi. `deploy/docker-entrypoint.sh` ishga tushishda `/data` ni shu foydalanuvchiga o‘tkazadi.
- `/data` ni doimiy volume sifatida ulang: unda baza, TTS kesh va zaxira nusxalari turadi.
- Piper va ovoz modeli versiyaga qulflangan va sha256 bilan tekshiriladi. Yangilash uchun `Dockerfile` dagi `PIPER_*` / `VOICE_*` argumentlarini yangi qiymat va hash’ga almashtiring.

## 🖥 Muqobil: VPS’da systemd bilan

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
3. Serverda `/opt/rus-tili-bot/.env` ni to‘ldiring (`TELEGRAM_BOT_TOKEN`, `GEMINI_API_KEY`, `WEBAPP_URL=https://sizning-domeningiz.uz`, webhook kerak bo‘lsa `TELEGRAM_WEBHOOK_URL=https://sizning-domeningiz.uz`). Piper o‘rnatilmagan bo‘lsa, audio Gemini TTS yoki brauzer ovozi orqali ishlaydi.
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

---

## 💾 Zaxira va tiklash

Bot `<DATA_DIR>/backups/` ga `BACKUP_INTERVAL_HOURS` da bir marta bazaning to‘liq nusxasini yozadi (`rus_tili_bot-YYYYMMDD-HHMMSS.db`, UTC). Oxirgi `BACKUP_KEEP` ta nusxa saqlanadi. Nusxa `VACUUM INTO` bilan olinadi, shuning uchun bot to‘xtamaydi. Tez-tez deploy qilish ortiqcha nusxa yaratmaydi.

Bu nusxalar baza bilan bir diskda turadi: xato migratsiya yoki buzilgan fayldan himoya qiladi, lekin server yo‘qolishidan emas. Shuning uchun bot har yangi nusxani gzip bilan siqib, serverdan tashqariga ham yuboradi: S3-mos bucket’ga va/yoki Telegram chatiga. Yuborish xato bersa, har soatda qayta uriniladi. Qaysi nusxa qayerga yetib borgani `backups/offsite-state.json` da yoziladi, shuning uchun restartlardan keyin nusxa qayta yuborilmaydi.

> ⚠️ Nusxalar shifrlanmaydi: ularda hamma foydalanuvchilarning ismi, Telegram ID’si va AI suhbatlari bor. Bucket’ni ochiq (public) qilmang, R2 kalitini va zaxira keladigan Telegram chatini begonalarga bermang, fayllarni boshqa chatlarga yubormang.

### ☁️ Cloudflare R2’ni sozlash
1. Cloudflare dashboard → **R2 Object Storage**. R2’ni yoqish uchun hisobga to‘lov usuli qo‘shilgan bo‘lishi kerak, lekin 10 GB gacha saqlash bepul.
2. **Create bucket**: nomi masalan `rus-tili-bot-backups`. Bucket’ni ochiq qilmang: `r2.dev` havolasi va custom domain kerak emas.
3. **Manage API tokens → Create API token**: ruxsat **Object Read & Write**, faqat shu bucket uchun. Token yaratilgach, **Access Key ID**, **Secret Access Key** va S3 endpoint’ni (`https://<ACCOUNT_ID>.r2.cloudflarestorage.com`) nusxalab oling. Secret faqat bir marta ko‘rsatiladi.
4. Eski nusxalar uchun: bucket → **Settings → Object lifecycle rules → Add rule**, prefiks `rus-tili-bot/`, obyektlarni 30 kundan keyin o‘chirish.

### 💬 Telegram’ni sozlash
1. Telegram’da botga `/chatid` yozing: bot shu chatning ID raqamini qaytaradi.
2. Nusxalar shu chatga hujjat bo‘lib keladi. Telegram 50 MB dan katta faylni qabul qilmaydi; nusxa undan oshsa, bot buni chatga yozib qo‘yadi va nusxa faqat S3’ga ketadi.

### ⚙️ Coolify’da yoqish
Ilovaning **Environment Variables** bo‘limiga qo‘shing va ilovani qayta deploy qiling:
```env
BACKUP_S3_ENDPOINT=https://<ACCOUNT_ID>.r2.cloudflarestorage.com
BACKUP_S3_BUCKET=rus-tili-bot-backups
BACKUP_S3_ACCESS_KEY_ID=<Access Key ID>
BACKUP_S3_SECRET_ACCESS_KEY=<Secret Access Key>
BACKUP_TELEGRAM_CHAT_ID=<"/chatid" ko‘rsatgan raqam>
```
Ishga tushgandan ~1 daqiqa o‘tib loglarda `offsite backup uploaded sink=s3` va `sink=telegram` qatorlari chiqishi kerak. `offsite backup upload failed` chiqsa, xato matnida sababi yoziladi (masalan, `InvalidAccessKeyId`).

Tiklash (Docker/Coolify):
```bash
docker stop <konteyner>
docker run --rm -v <volume>:/data debian:bookworm-slim sh -c '
  cd /data &&
  mv rus_tili_bot.db rus_tili_bot.db.old &&
  rm -f rus_tili_bot.db-wal rus_tili_bot.db-shm &&
  cp backups/rus_tili_bot-YYYYMMDD-HHMMSS.db rus_tili_bot.db'
docker start <konteyner>
```
systemd’da ham xuddi shunday: servisni to‘xtating, `data/` ichida yuqoridagi uchta buyruqni bajaring va servisni qayta ishga tushiring.

Server yo‘qolgan bo‘lsa, nusxani R2’dan (bucket → obyekt → **Download**) yoki Telegram chatidan yuklab oling va oching: `gunzip rus_tili_bot-YYYYMMDD-HHMMSS.db.gz`. Keyin uni to‘xtatilgan konteynerga ko‘chiring (`docker cp rus_tili_bot-YYYYMMDD-HHMMSS.db <konteyner>:/data/backups/`) va yuqoridagi tiklash buyruqlarini bajaring.

## 🔒 Xavfsizlik
- Webhook faqat `X-Telegram-Bot-Api-Secret-Token` to‘g‘ri bo‘lsa qabul qilinadi; polling rejimida endpoint yopiq.
- Mini App API har so‘rovda Telegram `initData` HMAC imzosini tekshiradi.
- TTS faqat darslik iboralari va foydalanuvchining o‘z AI javoblari uchun ishlaydi.
- Barcha javoblarda `Content-Security-Policy` (faqat o‘z skriptlari va Telegram WebApp SDK), `X-Content-Type-Options: nosniff` va `Referrer-Policy: no-referrer` bor.
- Reyting API Telegram ID va username’ni qaytarmaydi.
