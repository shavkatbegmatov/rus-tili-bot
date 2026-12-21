(() => {
  const tg = window.Telegram && window.Telegram.WebApp ? window.Telegram.WebApp : null;
  if (tg) {
    tg.ready();
    tg.expand();
  }

  const state = {
    tab: "home",
    me: null,
    lessonSection: "lessons", // lessons | stories
    lessonLevel: "A1",
    lessons: [],
    allLessonsMeta: null,
    activeLesson: null,
    storyLevel: "A1",
    stories: [],
    activeStory: null,
    storyShowUz: false,
    storyAnswers: {},
    storyResult: null,
    activeGlossaryWord: null,
    srsSection: "cards", // cards | browse | custom
    srsLevel: "A1",
    srsCards: [],
    srsStats: null,
    srsRevealed: false,
    vocabQuery: "",
    vocabLevel: "ALL",
    vocabTopic: "ALL",
    vocabList: [],
    vocabTopics: [],
    customWords: [],
    quizSection: "quiz", // quiz | cases | verbs | listen | builder
    verbsData: null,
    verbView: "menu", // menu | rule | running | result
    activeVerb: null,
    verbTitle: "",
    verbDrills: [],
    verbIndex: 0,
    verbAnswers: [],
    verbResult: null,
    quizMode: "menu", // menu | running | result
    listenView: "menu", // menu | running | result
    listenItems: [],
    listenIndex: 0,
    listenAnswers: [],
    listenResult: null,
    listenSessionsToday: 0,
    listenMaxSessions: 5,
    builderView: "menu", // menu | running | result
    builderItems: [],
    builderIndex: 0,
    builderPicked: [], // per-item array of picked token indices
    builderResult: null,
    builderSessionsToday: 0,
    builderMaxSessions: 5,
    dictView: "menu", // menu | running | result
    dictItems: [],
    dictIndex: 0,
    dictAnswers: [],
    dictHint: false,
    dictResult: null,
    audioRate: (() => { try { return Number(localStorage.getItem("rusedu_rate")) === 0.75 ? 0.75 : 1.0; } catch (_) { return 1.0; } })(),
    quizType: "daily",
    quizQuestions: [],
    quizIndex: 0,
    quizAnswers: [],
    quizResult: null,
    casesData: null,
    caseView: "menu", // menu | rule | running | result
    activeCase: null,
    caseTitle: "",
    caseDrills: [],
    caseIndex: 0,
    caseAnswers: [],
    caseResult: null,
    aiMode: "chat",
    aiHistory: [],
    rpScenarios: [],
    rpMaxTurns: 8,
    rpActive: null,
    rpMessages: [],
    rpTurnsUsed: 0,
    rpReview: null,
    drills: [],
    drillIndex: 0,
    recording: false,
    recorderState: null,
    pronEval: "",
    lbPeriod: "week", // week | all
    dashboard: null,
    duel: null,
    exam: null,
    examLevel: "A1",
    examTimerId: null,
    wordAnalysis: null
  };

  let backAction = null;
  function setBackAction(fn) {
    backAction = fn;
    if (!tg || !tg.BackButton) return;
    if (fn) tg.BackButton.show();
    else tg.BackButton.hide();
  }
  if (tg && tg.BackButton) {
    tg.BackButton.onClick(() => {
      if (backAction) backAction();
    });
  }

  function haptic(kind = "light") {
    try {
      if (tg && tg.HapticFeedback) tg.HapticFeedback.impactOccurred(kind);
    } catch (_) {}
  }

  function showToast(msg) {
    const el = document.getElementById("toast");
    el.textContent = msg;
    el.classList.remove("hidden");
    clearTimeout(showToast._t);
    showToast._t = setTimeout(() => el.classList.add("hidden"), 2600);
  }

  function esc(str) {
    return String(str ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({}, opts.headers || {});
    if (tg && tg.initData) {
      headers["X-Telegram-Init-Data"] = tg.initData;
    }
    if (opts.json !== undefined) {
      headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(opts.json);
    }
    const res = await fetch(path, { method: opts.method || "GET", headers, body: opts.body });
    const ct = res.headers.get("content-type") || "";
    if (!res.ok) {
      let msg = `Xatolik (${res.status})`;
      if (ct.includes("application/json")) {
        const j = await res.json().catch(() => null);
        if (j && j.error) msg = j.error;
      }
      throw new Error(msg);
    }
    if (ct.includes("application/json")) {
      return res.json();
    }
    return res;
  }

  function updateSpeedPill() {
    const btn = document.getElementById("pillSpeed");
    if (btn) btn.textContent = state.audioRate === 0.75 ? "🐢 0.75x" : "1.0x";
  }

  async function playAudioBlobURL(url) {
    const audio = new Audio(url);
    audio.playbackRate = state.audioRate;
    audio.onended = () => URL.revokeObjectURL(url);
    await audio.play();
  }

  async function playDialogueAudio(lessonId) {
    haptic("light");
    showToast("Dialog audiosi tayyorlanmoqda...");
    try {
      const headers = {};
      if (tg && tg.initData) headers["X-Telegram-Init-Data"] = tg.initData;
      const res = await fetch(`/api/v1/lessons/${encodeURIComponent(lessonId)}/dialogue-audio`, { headers });
      if (!res.ok) throw new Error("Dialog audiosi yaratib bo‘lmadi");
      const blob = await res.blob();
      await playAudioBlobURL(URL.createObjectURL(blob));
    } catch (err) {
      showToast(err.message);
    }
  }

  async function speakText(text) {
    if (!text) return;
    haptic("light");
    try {
      const headers = {};
      if (tg && tg.initData) headers["X-Telegram-Init-Data"] = tg.initData;
      const res = await fetch(`/api/v1/tts?text=${encodeURIComponent(text)}`, { headers });
      if (res.ok) {
        const blob = await res.blob();
        await playAudioBlobURL(URL.createObjectURL(blob));
        return;
      }
    } catch (_) {}

    if ("speechSynthesis" in window) {
      window.speechSynthesis.cancel();
      const u = new SpeechSynthesisUtterance(text);
      u.lang = "ru-RU";
      u.rate = state.audioRate === 0.75 ? 0.72 : 0.92;
      window.speechSynthesis.speak(u);
    } else {
      showToast("Ovozli ijro bu brauzerda qo‘llab-quvvatlanmaydi");
    }
  }

  function updateHeader() {
    if (!state.me) return;
    const u = state.me.user;
    document.getElementById("userSubtitle").textContent = `${u.first_name} · #${state.me.rank || 1}-o‘rin`;
    document.getElementById("pillLevel").textContent = u.level;
    document.getElementById("pillStreak").textContent = `🔥 ${u.streak_days}`;
    document.getElementById("pillXP").textContent = `⭐ ${u.xp}`;
  }

  async function loadMe() {
    state.me = await api("/api/v1/me");
    if (!state.lessonLevel) state.lessonLevel = state.me.user.level || "A1";
    updateHeader();
  }

  function switchTab(tab) {
    state.tab = tab;
    document.querySelectorAll(".tab-panel").forEach((p) => p.classList.remove("active"));
    document.getElementById(`tab-${tab}`).classList.add("active");
    document.querySelectorAll(".nav-btn").forEach((b) => {
      b.classList.toggle("active", b.dataset.tab === tab);
    });
    setBackAction(null);
    renderCurrentTab().catch((err) => showToast(err.message));
  }

  async function renderCurrentTab() {
    if (state.tab === "home") await renderHome();
    else if (state.tab === "lessons") await renderLessons();
    else if (state.tab === "srs") await renderSRS();
    else if (state.tab === "quiz") renderQuiz();
    else if (state.tab === "ai") await renderAI();
  }

  // ---- HOME TAB ----
  async function renderHome() {
    setBackAction(null);
    const el = document.getElementById("tab-home");
    if (!state.me) await loadMe();
    const { user, today, completed_lessons, total_lessons, srs_stats, ai_enabled, ai_remaining } = state.me;
    const completedLessons = Array.isArray(completed_lessons) ? completed_lessons : [];
    const todayStats = today || {};
    const srsStats = srs_stats || { due_now: 0, mastered: 0 };
    const goal = user.daily_goal_xp || 50;
    const pct = Math.min(100, Math.round(((todayStats.xp_earned || 0) / goal) * 100));

    const freezes = user.streak_freezes || 0;
    const maxFreezes = state.me.max_streak_freezes || 2;
    const freezeCost = state.me.streak_freeze_cost || 100;
    let streakNote = "";
    if (state.me.freezes_at_risk > 0) {
      streakNote = `🧊 Muzlatish streakni saqlab turibdi: bugun mashq qilsangiz, ${state.me.freezes_at_risk} ta muzlatish sarflanadi va streak davom etadi.`;
    } else if (user.streak_days === 0) {
      streakNote = "🌱 Bugun bitta mashq qiling — yangi streak boshlanadi.";
    }

    el.innerHTML = `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center">
          <div>
            <h2 class="card-title">Bugungi maqsad</h2>
            <div class="muted">${todayStats.xp_earned || 0} / ${goal} XP (${pct}%)</div>
          </div>
          <span class="badge">${esc(user.level)} daraja</span>
        </div>
        <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
        <div class="grid-3" style="margin-top:12px;text-align:center">
          <div><div style="font-weight:800;font-size:18px">${completedLessons.length}/${total_lessons}</div><div class="muted">Darslar</div></div>
          <div><div style="font-weight:800;font-size:18px">${srsStats.due_now}</div><div class="muted">Navbatda so‘z</div></div>
          <div><div style="font-weight:800;font-size:18px">${srsStats.mastered}</div><div class="muted">Yodlangan</div></div>
        </div>
      </div>

      <div class="card">
        <h3 class="card-title">Tezkor mashg‘ulot</h3>
        <div class="grid-2" style="margin-top:10px">
          <button class="btn btn-primary" id="qaLessons">📚 Darslarni ochish</button>
          <button class="btn btn-ok" id="qaSRS">🃏 So‘z yodlash</button>
          <button class="btn" id="qaDaily">🎯 Kunlik test</button>
          <button class="btn" id="qaPlacement">🧭 Daraja testi</button>
        </div>
      </div>

      <div class="card">
        <h3 class="card-title">O‘qish darajasini tanlash</h3>
        <div class="muted" style="margin-bottom:8px">Joriy darajangizni istalgan payt almashtirishingiz mumkin:</div>
        <div class="seg-tabs" style="margin-bottom:0">
          ${["A1", "A2", "B1", "B2"].map((lvl) => `<button class="seg-btn ${user.level === lvl ? "active" : ""}" data-set-lvl="${lvl}">${lvl}</button>`).join("")}
        </div>
      </div>

      <div class="card">
        <h3 class="card-title">⚙️ Kunlik sozlamalar</h3>
        <div class="muted">Kunlik XP maqsadi:</div>
        <div class="chip-row">
          ${[30, 50, 100, 150].map((g) => `<button class="chip ${goal === g ? "active" : ""}" data-set-goal="${g}">${g} XP</button>`).join("")}
        </div>
        <div class="muted" style="margin-top:12px">Kunlik eslatma vaqti (Toshkent vaqti):</div>
        <div class="chip-row">
          ${[[-1, "O‘chiq"], [9, "09:00"], [13, "13:00"], [18, "18:00"], [20, "20:00"], [21, "21:00"], [22, "22:00"]].map(([h, label]) => `<button class="chip ${user.reminder_hour === h ? "active" : ""}" data-set-rem="${h}">${label}</button>`).join("")}
        </div>
      </div>

      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center">
          <h3 class="card-title" style="margin:0">🔥 Streak: ${user.streak_days} kun</h3>
          <span class="badge">🧊 ${freezes} / ${maxFreezes}</span>
        </div>
        <div class="muted" style="margin-top:6px">Rekord: ${user.longest_streak} kun. 🧊 Muzlatish mashq qilinmagan kunda streakni saqlab qoladi (har kunga bittadan).</div>
        ${streakNote ? `<div style="margin-top:8px">${esc(streakNote)}</div>` : ""}
        ${freezes < maxFreezes ? `<button class="btn btn-sm" id="buyFreeze" style="margin-top:10px">🧊 Muzlatish olish (${freezeCost} XP)</button>` : ""}
      </div>

      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px">
          <h3 class="card-title" style="margin:0">🏆 Reyting</h3>
          <span class="muted">AI limit: ${ai_enabled ? ai_remaining : "o‘chiq"}</span>
        </div>
        <div class="seg-tabs">
          <button class="seg-btn ${state.lbPeriod === "week" ? "active" : ""}" data-lb="week">📅 Bu hafta</button>
          <button class="seg-btn ${state.lbPeriod === "all" ? "active" : ""}" data-lb="all">🏆 Umumiy</button>
        </div>
        <div id="lbBox"><div class="muted">Yuklanmoqda...</div></div>
      </div>

      <div id="dashboardBox"><div class="card"><div class="muted">Statistika va topshiriqlar yuklanmoqda...</div></div></div>
    `;

    renderLeaderboard(el.querySelector("#lbBox"));
    renderDashboardSections(el.querySelector("#dashboardBox"));
    el.querySelectorAll("[data-lb]").forEach((b) => {
      b.onclick = () => {
        state.lbPeriod = b.dataset.lb;
        el.querySelectorAll("[data-lb]").forEach((x) => x.classList.toggle("active", x === b));
        renderLeaderboard(el.querySelector("#lbBox"));
      };
    });
    const buyBtn = el.querySelector("#buyFreeze");
    if (buyBtn) {
      buyBtn.onclick = async () => {
        buyBtn.disabled = true;
        try {
          await api("/api/v1/streak/freeze", { method: "POST", json: { have: freezes } });
          haptic("medium");
          showToast("🧊 Muzlatish olindi!");
          await loadMe();
          renderHome();
        } catch (err) {
          showToast(err.message);
          buyBtn.disabled = false;
        }
      };
    }

    el.querySelector("#qaLessons").onclick = () => switchTab("lessons");
    el.querySelector("#qaSRS").onclick = () => switchTab("srs");
    el.querySelector("#qaDaily").onclick = () => {
      switchTab("quiz");
      startQuiz("daily");
    };
    el.querySelector("#qaPlacement").onclick = () => {
      switchTab("quiz");
      startQuiz("placement");
    };
    el.querySelectorAll("[data-set-lvl]").forEach((b) => {
      b.onclick = async () => {
        const lvl = b.dataset.setLvl;
        await api("/api/v1/me/level", { method: "POST", json: { level: lvl } });
        state.lessonLevel = lvl;
        state.srsLevel = lvl;
        await loadMe();
        renderHome();
        showToast(`Daraja ${lvl} ga o‘zgartirildi`);
      };
    });
    el.querySelectorAll("[data-set-goal]").forEach((b) => {
      b.onclick = async () => {
        const g = Number(b.dataset.setGoal);
        const res = await api("/api/v1/me/settings", { method: "POST", json: { daily_goal_xp: g } });
        state.me.user = res.user;
        renderHome();
        showToast(`Kunlik maqsad: ${g} XP`);
      };
    });
    el.querySelectorAll("[data-set-rem]").forEach((b) => {
      b.onclick = async () => {
        const h = Number(b.dataset.setRem);
        const res = await api("/api/v1/me/settings", { method: "POST", json: { reminder_hour: h } });
        state.me.user = res.user;
        renderHome();
        showToast(h === -1 ? "Kunlik eslatma o‘chirildi" : `Eslatma: har kuni ${String(h).padStart(2, "0")}:00`);
      };
    });
  }

  async function renderDashboardSections(box) {
    if (!box) return;
    try {
      const d = await api("/api/v1/me/dashboard");
      if (!box.isConnected) return;
      state.dashboard = d;
      const rec = d.recommendation;
      const days = Array.isArray(d.activity_14d) ? d.activity_14d : [];
      const maxXP = Math.max(10, ...days.map((x) => x.xp_earned || 0));
      const quests = Array.isArray(d.weekly_quests) ? d.weekly_quests : [];
      const badges = Array.isArray(d.achievements) ? d.achievements : [];
      const doneLevels = Array.isArray(d.completed_levels) ? d.completed_levels : [];
      const userName = state.me?.user?.first_name || "O‘quvchi";
      const refLink = d.referral_link || "";
      const refCount = d.referral_count || 0;
      const refBonus = d.referral_bonus_xp || 50;

      box.innerHTML = `
        ${rec ? `
          <div class="card rec-card">
            <div class="muted" style="font-weight:700">🎯 Bugun sizga tavsiya</div>
            <h3 class="card-title" style="margin-top:4px">${esc(rec.emoji)} ${esc(rec.title_uz)}</h3>
            <div class="muted">${esc(rec.desc_uz)}</div>
            <button class="btn btn-primary btn-sm" id="btnRecAction" style="margin-top:10px">${esc(rec.action_uz)} ➡️</button>
          </div>
        ` : ""}

        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <h3 class="card-title" style="margin:0">📊 14 kunlik faollik</h3>
            <span class="muted">Jami: <b>${days.reduce((s, x) => s + (x.xp_earned || 0), 0)} XP</b></span>
          </div>
          <div class="xp-chart">
            ${days.map((x) => {
              const xp = x.xp_earned || 0;
              const h = xp > 0 ? Math.max(12, Math.round((xp / maxXP) * 70)) : 4;
              const dayNum = String(x.date || "").slice(8, 10);
              return `<div class="xp-bar-col" title="${esc(x.date)}: ${xp} XP"><div class="xp-bar-fill ${xp === 0 ? "zero" : ""}" style="height:${h}px"></div><span class="xp-bar-label">${esc(dayNum)}</span></div>`;
            }).join("")}
          </div>
        </div>

        <div class="card">
          <h3 class="card-title" style="margin-bottom:4px">🎯 Haftalik topshiriqlar</h3>
          ${quests.map((q) => {
            const pct = q.target > 0 ? Math.min(100, Math.round((q.progress / q.target) * 100)) : 0;
            return `
              <div class="quest-row">
                <div style="display:flex;justify-content:space-between;align-items:center;gap:8px">
                  <div style="font-size:13.5px;font-weight:700">${esc(q.emoji)} ${esc(q.title_uz)}</div>
                  ${q.claimed ? `<span class="badge badge-done">✅ Olindi</span>` : q.completed ? `<button class="btn btn-ok btn-sm" data-claim-quest="${esc(q.id)}">🎁 +${q.xp_reward} XP${q.grant_freeze ? " +🧊" : ""}</button>` : `<span class="muted">${q.progress}/${q.target}</span>`}
                </div>
                <div class="progress-track" style="height:6px;margin:6px 0 0"><div class="progress-fill" style="width:${pct}%"></div></div>
              </div>
            `;
          }).join("")}
        </div>

        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <h3 class="card-title" style="margin:0">🏅 Nishonlar</h3>
            <span class="muted">${badges.filter((b) => b.unlocked).length} / ${badges.length}</span>
          </div>
          <div class="badge-grid">
            ${badges.map((b) => `
              <div class="badge-tile ${b.unlocked ? "" : "locked"}">
                <span class="badge-emoji">${esc(b.emoji)}</span>
                <div>
                  <div style="font-size:12.5px;font-weight:700">${esc(b.title_uz)}</div>
                  <div class="muted" style="font-size:11px">${esc(b.desc_uz)}</div>
                </div>
              </div>
            `).join("")}
          </div>
        </div>

        <div class="card">
          <h3 class="card-title" style="margin-bottom:4px">🎓 Sertifikat</h3>
          ${doneLevels.length > 0 ? `
            <div class="muted">Tabriklaymiz! Quyidagi daraja sertifikatini PNG rasm sifatida yuklab oling:</div>
            <div class="chip-row" style="margin-top:8px">
              ${doneLevels.map((lvl) => `<button class="btn btn-primary btn-sm" data-cert-lvl="${esc(lvl)}">⬇️ ${esc(lvl)} sertifikati (PNG)</button>`).join("")}
            </div>
          ` : `<div class="muted">Istalgan daraja (A1, A2, B1 yoki B2) darslarini to‘liq tugatganingizda, ismingiz yozilgan PNG sertifikat ochiladi.</div>`}
        </div>

        <div class="card">
          <h3 class="card-title" style="margin-bottom:4px">👥 Do‘stlarni taklif qilish</h3>
          <div class="muted">Taklif qilingan do‘stingiz birinchi mashqni bajarganda, ikkalangizga <b>+${refBonus} XP</b> beriladi. Hozirgacha: <b>${refCount}</b> nafar do‘st.</div>
          ${refLink ? `
            <div class="ref-box">
              <input class="ref-input" id="refLinkInput" readonly value="${esc(refLink)}" />
              <button class="btn btn-primary btn-sm" id="btnCopyRef">Nusxa</button>
            </div>
          ` : `<div class="muted" style="margin-top:6px">Bot havolasi ulanishi bilan bu yerda shaxsiy havola paydo bo‘ladi.</div>`}
        </div>
      `;

      const recBtn = box.querySelector("#btnRecAction");
      if (recBtn && rec) {
        recBtn.onclick = async () => {
          if (rec.target === "srs") { state.srsSection = "cards"; switchTab("srs"); }
          else if (rec.target === "mistakes") { switchTab("quiz"); startQuiz("mistakes"); }
          else if (rec.target === "lesson" && rec.lesson_id) {
            state.lessonSection = "lessons";
            state.activeLesson = await api(`/api/v1/lessons/${encodeURIComponent(rec.lesson_id)}`);
            switchTab("lessons");
          } else if (rec.target === "cases") { state.quizSection = "cases"; switchTab("quiz"); await loadCases().catch(() => {}); renderQuiz(); }
          else if (rec.target === "verbs") { state.quizSection = "verbs"; switchTab("quiz"); await loadVerbs().catch(() => {}); renderQuiz(); }
          else if (rec.target === "stories") { state.lessonSection = "stories"; switchTab("lessons"); }
          else { switchTab("quiz"); startQuiz("daily"); }
        };
      }
      box.querySelectorAll("[data-claim-quest]").forEach((btn) => {
        btn.onclick = async () => {
          btn.disabled = true;
          try {
            const res = await api(`/api/v1/quests/${encodeURIComponent(btn.dataset.claimQuest)}/claim`, { method: "POST" });
            haptic("medium");
            showToast(`🎁 +${res.xp_awarded} XP olindi${res.grant_freeze ? " (+1 muzlatish)" : ""}!`);
            await loadMe();
            renderDashboardSections(box);
          } catch (err) {
            showToast(err.message);
            btn.disabled = false;
          }
        };
      });
      box.querySelectorAll("[data-cert-lvl]").forEach((btn) => {
        btn.onclick = () => downloadCertificatePNG(userName, btn.dataset.certLvl);
      });
      const copyBtn = box.querySelector("#btnCopyRef");
      if (copyBtn && refLink) {
        copyBtn.onclick = async () => {
          try {
            await navigator.clipboard.writeText(refLink);
            showToast("Havola nusxalandi!");
          } catch (_) {
            const inp = box.querySelector("#refLinkInput");
            if (inp) { inp.select(); document.execCommand("copy"); showToast("Havola nusxalandi!"); }
          }
        };
      }
    } catch (_) {
      if (box.isConnected) box.innerHTML = "";
    }
  }

  function downloadCertificatePNG(learnerName, level) {
    const canvas = document.createElement("canvas");
    canvas.width = 1200;
    canvas.height = 800;
    const ctx = canvas.getContext("2d");
    const grad = ctx.createLinearGradient(0, 0, 1200, 800);
    grad.addColorStop(0, "#0f172a");
    grad.addColorStop(1, "#1e3a8a");
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, 1200, 800);

    ctx.strokeStyle = "#f59e0b";
    ctx.lineWidth = 8;
    ctx.strokeRect(42, 42, 1116, 716);
    ctx.strokeStyle = "rgba(245,158,11,0.4)";
    ctx.lineWidth = 2;
    ctx.strokeRect(62, 62, 1076, 676);

    ctx.textAlign = "center";
    ctx.fillStyle = "#f59e0b";
    ctx.font = "bold 32px sans-serif";
    ctx.fillText("RUS TILI AKADEMIYASI", 600, 165);

    ctx.fillStyle = "#f8fafc";
    ctx.font = "bold 62px sans-serif";
    ctx.fillText("SERTIFIKAT", 600, 250);

    ctx.fillStyle = "#cbd5e1";
    ctx.font = "28px sans-serif";
    ctx.fillText("Ushbu sertifikat tasdiqlaydiki,", 600, 330);

    ctx.fillStyle = "#38bdf8";
    ctx.font = "bold 54px sans-serif";
    ctx.fillText(String(learnerName || "O‘quvchi").slice(0, 36), 600, 415);

    ctx.fillStyle = "#f8fafc";
    ctx.font = "30px sans-serif";
    ctx.fillText(`rus tilining ${level} daraja darslarini`, 600, 490);
    ctx.fillText("muvaffaqiyatli yakunladi!", 600, 535);

    ctx.fillStyle = "#94a3b8";
    ctx.font = "24px sans-serif";
    ctx.fillText(new Date().toISOString().slice(0, 10) + " · @rusedu_uz_bot", 600, 665);

    const url = canvas.toDataURL("image/png");
    const a = document.createElement("a");
    a.href = url;
    a.download = `rusedu-sertifikat-${level}.png`;
    a.click();
    showToast(`🎓 ${level} sertifikati tayyor!`);
  }

  async function renderLeaderboard(box) {
    const period = state.lbPeriod;
    try {
      const lb = await api(`/api/v1/leaderboard?period=${period}`);
      if (period !== state.lbPeriod || !box.isConnected) return;
      const top = (lb.entries || []).slice(0, 5);
      const rows = top.map((e) => `
        <div style="display:flex;justify-content:space-between;padding:6px 0;border-bottom:1px solid var(--border)">
          <span><b>#${e.rank}</b> ${esc(e.first_name)} <span class="badge">${esc(e.level)}</span></span>
          <span>⭐ ${e.xp} · 🔥 ${e.streak_days}</span>
        </div>
      `).join("");
      let foot;
      if (period === "week") {
        const head = `<div class="muted" style="margin-bottom:4px">Har dushanba hamma 0 XP dan boshlaydi.</div>`;
        foot = lb.your_rank > 0
          ? `Siz: <b>#${lb.your_rank}</b> · bu hafta <b>${lb.your_xp} XP</b>`
          : "Bu hafta hali XP to‘plamadingiz — bitta mashq qiling!";
        box.innerHTML = head + (rows || '<div class="muted">Bu hafta hali hech kim XP to‘plamadi.</div>') +
          `<div style="margin-top:8px">${foot}</div>`;
      } else {
        foot = `Siz: <b>#${lb.your_rank}</b> · jami <b>${lb.your_xp} XP</b>`;
        box.innerHTML = (rows || '<div class="muted">Ma’lumot yo‘q</div>') + `<div style="margin-top:8px">${foot}</div>`;
      }
    } catch (_) {
      if (box.isConnected) box.innerHTML = '<div class="muted">Reytingni yuklab bo‘lmadi</div>';
    }
  }

  // ---- LESSONS TAB ----
  async function renderLessons() {
    const el = document.getElementById("tab-lessons");
    const switcher = `
      <div class="seg-tabs">
        <button class="seg-btn ${state.lessonSection === "lessons" ? "active" : ""}" data-lsec="lessons">📚 Darslar</button>
        <button class="seg-btn ${state.lessonSection === "stories" ? "active" : ""}" data-lsec="stories">📖 Hikoyalar</button>
      </div>
    `;
    const bindSwitcher = () => {
      el.querySelectorAll("[data-lsec]").forEach((b) => {
        b.onclick = () => {
          state.lessonSection = b.dataset.lsec;
          state.activeLesson = null;
          state.activeStory = null;
          state.storyResult = null;
          setBackAction(null);
          renderLessons();
        };
      });
    };
    if (state.lessonSection === "stories") {
      await renderStoriesSection(el, switcher, bindSwitcher);
      return;
    }
    if (state.activeLesson) {
      const { lesson, completed } = state.activeLesson;
      const goBack = () => {
        state.activeLesson = null;
        setBackAction(null);
        renderLessons();
      };
      setBackAction(goBack);
      const levelList = state.lessons.filter((x) => x.level === lesson.level);
      const curIdx = levelList.findIndex((x) => x.id === lesson.id);
      const nextLesson = curIdx >= 0 && curIdx + 1 < levelList.length ? levelList[curIdx + 1] : null;
      const practice = Array.isArray(lesson.practice_phrases) ? lesson.practice_phrases : [];
      el.innerHTML = `
        <button class="btn btn-sm" id="btnBackLessons" style="margin-bottom:10px">⬅️ Darslar ro‘yxati</button>
        <div class="card">
          <span class="badge">${esc(lesson.level)} · Dars #${lesson.order}</span>
          <h2 class="card-title" style="margin-top:8px">${esc(lesson.title_uz)}</h2>
          <div class="muted" style="margin-bottom:8px">${esc(lesson.title_ru)}</div>
          <p style="margin:0;font-size:14px">${esc(lesson.summary_uz)}</p>
        </div>
        ${(lesson.grammar_sections || []).map((sec) => `
          <div class="card">
            <h3 class="card-title">${esc(sec.heading)}</h3>
            <p style="margin:0 0 8px;font-size:14px">${esc(sec.explanation_uz)}</p>
            ${(sec.examples || []).map((ex) => `
              <div class="example-box">
                <div>
                  <div style="font-weight:700">${esc(ex.stress)} <span class="muted">[${esc(ex.phonetic)}]</span></div>
                  <div class="muted">${esc(ex.uz)}</div>
                </div>
                <button class="btn btn-sm" data-say="${esc(ex.ru)}">🔊</button>
              </div>
            `).join("")}
          </div>
        `).join("")}
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">
            <h3 class="card-title" style="margin:0">💬 Dialog</h3>
            <button class="btn btn-sm btn-primary" id="btnPlayDialogue">🎬 Butun dialogni tinglash</button>
          </div>
          ${(lesson.dialogue || []).map((d) => `
            <div class="example-box">
              <div>
                <div><b>${esc(d.speaker)}:</b> ${esc(d.ru)}</div>
                <div class="muted">${esc(d.uz)}</div>
              </div>
              <button class="btn btn-sm" data-say="${esc(d.ru)}">🔊</button>
            </div>
          `).join("")}
        </div>
        ${practice.length > 0 ? `
          <div class="card">
            <h3 class="card-title">🗣 Mashq iboralari</h3>
            ${practice.map((p) => `
              <div class="example-box">
                <div>
                  <div style="font-weight:700">${esc(p.stress || p.ru)}</div>
                  <div class="muted">${esc(p.uz)}</div>
                </div>
                <button class="btn btn-sm" data-say="${esc(p.ru)}">🔊</button>
              </div>
            `).join("")}
          </div>
        ` : ""}
        <button class="btn ${completed ? "btn-ok" : "btn-primary"} btn-block" id="btnCompleteLesson">
          ${completed ? "✅ Dars yakunlangan" : `✅ Darsni yakunlash (+${lesson.xp_reward} XP)`}
        </button>
        ${nextLesson ? `<button class="btn btn-block" id="btnNextLesson" style="margin-top:8px">Keyingi dars: ${nextLesson.order}. ${esc(nextLesson.title_uz)} ➡️</button>` : ""}
      `;
      el.querySelector("#btnBackLessons").onclick = goBack;
      const dlgBtn = el.querySelector("#btnPlayDialogue");
      if (dlgBtn) dlgBtn.onclick = () => playDialogueAudio(lesson.id);
      el.querySelectorAll("[data-say]").forEach((b) => {
        b.onclick = () => speakText(b.dataset.say);
      });
      el.querySelectorAll("[data-save-cw]").forEach((b) => {
        b.onclick = async () => {
          const text = b.dataset.saveCw || "";
          const ru = (text.split("\n").find((ln) => /[А-Яа-яЁё]/.test(ln)) || text).replace(/[*_`]/g, "").trim().slice(0, 120);
          const uz = text.replace(/[*_`]/g, "").trim().slice(0, 200);
          if (!ru || !uz) return;
          try {
            await api("/api/v1/vocab/custom", { method: "POST", json: { ru, uz } });
            showToast("✅ Shaxsiy lug‘atga (SRS) qo‘shildi!");
          } catch (err) { showToast(err.message); }
        };
      });
      el.querySelector("#btnCompleteLesson").onclick = async () => {
        const res = await api(`/api/v1/lessons/${lesson.id}/complete`, { method: "POST" });
        state.activeLesson.completed = true;
        state.allLessonsMeta = null;
        await loadMe();
        renderLessons();
        showToast(res.newly_completed ? `Tabriklaymiz! +${res.xp_awarded} XP 🎉` : "Dars avval yakunlangan");
      };
      const nextBtn = el.querySelector("#btnNextLesson");
      if (nextBtn && nextLesson) {
        nextBtn.onclick = async () => {
          state.activeLesson = await api(`/api/v1/lessons/${nextLesson.id}`);
          window.scrollTo({ top: 0, behavior: "smooth" });
          renderLessons();
        };
      }
      return;
    }

    setBackAction(null);
    const allData = await api("/api/v1/lessons");
    const allLessons = allData.lessons || [];
    state.allLessonsMeta = allLessons;
    state.lessons = allLessons.filter((l) => l.level === state.lessonLevel);
    const countBadge = (lvl) => {
      const list = allLessons.filter((x) => x.level === lvl);
      const done = list.filter((x) => x.completed).length;
      return `${lvl} (${done}/${list.length})`;
    };
    el.innerHTML = switcher + `
      <div class="seg-tabs">
        ${["A1", "A2", "B1", "B2"].map((lvl) => `<button class="seg-btn ${state.lessonLevel === lvl ? "active" : ""}" data-lvl="${lvl}">${countBadge(lvl)}</button>`).join("")}
      </div>
      ${state.lessons.map((l) => `
        <div class="card lesson-item" data-open-lesson="${esc(l.id)}">
          <div>
            <span class="badge ${l.completed ? "badge-done" : ""}">${l.completed ? "✅ Tugatilgan" : `${esc(l.level)} · +${l.xp_reward} XP`}</span>
            <h3 class="card-title" style="margin-top:6px">${l.order}. ${esc(l.title_uz)}</h3>
            <div class="muted">${esc(l.title_ru)}</div>
          </div>
          <span style="font-size:20px">➡️</span>
        </div>
      `).join("")}
    `;
    bindSwitcher();
    el.querySelectorAll("[data-lvl]").forEach((b) => {
      b.onclick = () => {
        state.lessonLevel = b.dataset.lvl;
        renderLessons();
      };
    });
    el.querySelectorAll("[data-open-lesson]").forEach((card) => {
      card.onclick = async () => {
        state.activeLesson = await api(`/api/v1/lessons/${card.dataset.openLesson}`);
        renderLessons();
      };
    });
  }

  // ---- GRADED STORIES SECTION ----
  async function playStoryAudio(storyId) {
    haptic("light");
    showToast("Hikoya audiosi tayyorlanmoqda...");
    try {
      const headers = {};
      if (tg && tg.initData) headers["X-Telegram-Init-Data"] = tg.initData;
      const res = await fetch(`/api/v1/stories/${encodeURIComponent(storyId)}/audio`, { headers });
      if (!res.ok) throw new Error("Hikoya audiosi yaratib bo‘lmadi");
      const blob = await res.blob();
      await playAudioBlobURL(URL.createObjectURL(blob));
    } catch (err) { showToast(err.message); }
  }

  async function renderStoriesSection(el, switcher, bindSwitcher) {
    if (state.activeStory) {
      const st = state.activeStory.story;
      const goBack = () => {
        state.activeStory = null;
        state.storyResult = null;
        state.activeGlossaryWord = null;
        setBackAction(null);
        renderLessons();
      };
      setBackAction(goBack);
      const gl = state.activeGlossaryWord;
      const qs = st.questions || [];
      el.innerHTML = switcher + `
        <button class="btn btn-sm" id="btnStoryBack" style="margin-bottom:10px">⬅️ Hikoyalar ro‘yxati</button>
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">
            <span class="badge">${esc(st.level)} · +${st.xp_reward} XP</span>
            <div style="display:flex;gap:6px">
              <button class="btn btn-sm btn-primary" id="btnStoryAudio">🔊 Tinglash</button>
              <button class="btn btn-sm" id="btnStoryToggleUz">${state.storyShowUz ? "🙈 Tarjimani yashirish" : "🇺🇿 Tarjima"}</button>
            </div>
          </div>
          <h2 class="card-title" style="margin-top:8px">${esc(st.emoji)} ${esc(st.title_uz)}</h2>
          <div class="muted" style="margin-bottom:10px">${esc(st.title_ru)}</div>
          ${(st.paragraphs || []).map((p) => `
            <div class="example-box" style="align-items:flex-start">
              <div style="flex:1">
                <div style="font-size:15px;line-height:1.5">${esc(p.stress || p.ru)}</div>
                ${state.storyShowUz ? `<div class="muted" style="margin-top:4px">🇺🇿 ${esc(p.uz)}</div>` : ""}
              </div>
              <button class="btn btn-sm" data-say="${esc(p.ru)}">🔊</button>
            </div>
          `).join("")}
        </div>
        <div class="card">
          <h3 class="card-title">📚 Muhim so‘zlar (bosing!)</h3>
          <div class="chip-row">
            ${(st.glossary || []).map((g, i) => `<button class="chip ${gl && gl.ru === g.ru ? "active" : ""}" data-gl="${i}">${esc(g.ru)}</button>`).join("")}
          </div>
          ${gl ? `
            <div class="example-box" style="margin-top:10px">
              <div style="flex:1">
                <div style="font-weight:700">${esc(gl.stress || gl.ru)}</div>
                <div class="muted">${esc(gl.uz)}</div>
              </div>
              <div style="display:flex;gap:6px">
                <button class="btn btn-sm" data-say="${esc(gl.ru)}">🔊</button>
                <button class="btn btn-sm btn-primary" id="btnSaveGlWord">➕ SRS</button>
              </div>
            </div>
          ` : ""}
        </div>
        <div class="card">
          <h3 class="card-title">📝 Tushunish savollari</h3>
          ${qs.map((q, qi) => `
            <div style="margin-bottom:12px">
              <div style="font-weight:700;margin-bottom:6px">${qi + 1}. ${esc(q.prompt_uz)}</div>
              ${(q.options || []).map((opt, oi) => `<button class="btn option-btn ${state.storyAnswers[q.id] === oi ? "selected" : ""}" data-sq="${esc(q.id)}" data-so="${oi}">${esc(opt)}</button>`).join("")}
            </div>
          `).join("")}
          <button class="btn btn-primary btn-block" id="btnSubmitStory">✅ Javoblarni tekshirish</button>
          ${state.storyResult ? `
            <div style="margin-top:12px;padding:12px;border-radius:12px;background:rgba(16,185,129,0.14)">
              <div style="font-weight:800">🏁 Natija: ${state.storyResult.score} / ${state.storyResult.total} · +${state.storyResult.xp_awarded} XP ⭐</div>
              ${(state.storyResult.results || []).map((res, i) => `<div class="muted" style="margin-top:4px">${i + 1}. ${res.correct ? "✅" : "❌"} ${esc(res.explanation_uz)}</div>`).join("")}
            </div>
          ` : ""}
        </div>
      `;
      bindSwitcher();
      el.querySelector("#btnStoryBack").onclick = goBack;
      el.querySelector("#btnStoryAudio").onclick = () => playStoryAudio(st.id);
      el.querySelector("#btnStoryToggleUz").onclick = () => { state.storyShowUz = !state.storyShowUz; renderLessons(); };
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      el.querySelectorAll("[data-gl]").forEach((b) => {
        b.onclick = () => { state.activeGlossaryWord = st.glossary[Number(b.dataset.gl)]; renderLessons(); };
      });
      const saveGl = el.querySelector("#btnSaveGlWord");
      if (saveGl && gl) {
        saveGl.onclick = async () => {
          try {
            await api("/api/v1/vocab/custom", { method: "POST", json: { ru: gl.ru, uz: gl.uz } });
            showToast("✅ Shaxsiy SRS lug‘atga qo‘shildi!");
          } catch (err) { showToast(err.message); }
        };
      }
      el.querySelectorAll("[data-sq]").forEach((b) => {
        b.onclick = () => { state.storyAnswers[b.dataset.sq] = Number(b.dataset.so); renderLessons(); };
      });
      el.querySelector("#btnSubmitStory").onclick = async () => {
        const answers = qs.map((q) => ({ question_id: q.id, selected_index: state.storyAnswers[q.id] ?? -1 }));
        try {
          state.storyResult = await api(`/api/v1/stories/${encodeURIComponent(st.id)}/submit`, { method: "POST", json: { answers } });
          await loadMe();
          showToast(state.storyResult.xp_awarded > 0 ? `+${state.storyResult.xp_awarded} XP 🎉` : "Natija saqlandi");
          renderLessons();
        } catch (err) { showToast(err.message); }
      };
      return;
    }

    setBackAction(null);
    const data = await api(`/api/v1/stories?level=${encodeURIComponent(state.storyLevel)}`);
    state.stories = data.stories || [];
    el.innerHTML = switcher + `
      <div class="seg-tabs">
        ${["A1", "A2", "B1", "B2"].map((lvl) => `<button class="seg-btn ${state.storyLevel === lvl ? "active" : ""}" data-slvl="${lvl}">${lvl}</button>`).join("")}
      </div>
      ${state.stories.map((st) => `
        <div class="card lesson-item" data-open-story="${esc(st.id)}">
          <div>
            <span class="badge ${st.completed ? "badge-done" : ""}">${st.completed ? "✅ O‘qilgan" : `${esc(st.level)} · +${st.xp_reward} XP`}</span>
            <h3 class="card-title" style="margin-top:6px">${esc(st.emoji)} ${esc(st.title_uz)}</h3>
            <div class="muted">${esc(st.title_ru)} — ${esc(st.summary_uz)}</div>
          </div>
          <span style="font-size:20px">➡️</span>
        </div>
      `).join("")}
    `;
    bindSwitcher();
    el.querySelectorAll("[data-slvl]").forEach((b) => {
      b.onclick = () => { state.storyLevel = b.dataset.slvl; renderLessons(); };
    });
    el.querySelectorAll("[data-open-story]").forEach((card) => {
      card.onclick = async () => {
        state.activeStory = await api(`/api/v1/stories/${encodeURIComponent(card.dataset.openStory)}`);
        state.storyShowUz = false;
        state.storyAnswers = {};
        state.storyResult = null;
        state.activeGlossaryWord = null;
        renderLessons();
      };
    });
  }

  // ---- SRS TAB ----
  async function loadSRS() {
    const data = await api(`/api/v1/srs/due?level=${encodeURIComponent(state.srsLevel)}`);
    state.srsCards = data.cards || [];
    state.srsStats = data.stats;
    state.srsRevealed = false;
  }

  async function renderSRS() {
    const el = document.getElementById("tab-srs");
    const switcher = `
      <div class="seg-tabs">
        <button class="seg-btn ${state.srsSection === "cards" ? "active" : ""}" data-ssec="cards">🃏 Kartochka</button>
        <button class="seg-btn ${state.srsSection === "browse" ? "active" : ""}" data-ssec="browse">🔎 Qidiruv</button>
        <button class="seg-btn ${state.srsSection === "custom" ? "active" : ""}" data-ssec="custom">⭐ Mening</button>
      </div>
    `;
    const bindSwitcher = () => {
      el.querySelectorAll("[data-ssec]").forEach((b) => {
        b.onclick = () => { state.srsSection = b.dataset.ssec; renderSRS(); };
      });
    };

    if (state.srsSection === "browse") {
      await renderVocabBrowse(el, switcher, bindSwitcher);
      return;
    }
    if (state.srsSection === "custom") {
      await renderCustomWords(el, switcher, bindSwitcher);
      return;
    }

    if (!state.srsStats) {
      await loadSRS();
    }
    const stats = state.srsStats || { due_now: 0, total_enrolled: 0, mastered: 0, reviewed_today: 0 };
    const card = state.srsCards[0];

    let bodyHtml = "";
    if (!card) {
      bodyHtml = `
        <div class="card" style="text-align:center;padding:28px 16px">
          <div style="font-size:42px">🎉</div>
          <h2 class="card-title">Navbatdagi so‘zlar tugadi!</h2>
          <p class="muted">Bugun ${stats.reviewed_today} ta so‘z takrorlandi · Jami yodlangan: ${stats.mastered}</p>
          <button class="btn btn-primary" id="btnEnrollMore">➕ Yana 10 ta yangi so‘z qo‘shish</button>
        </div>
      `;
    } else {
      const w = card.word;
      bodyHtml = `
        <div class="card flashcard" id="flashcardBox">
          <span class="badge">${esc(w.level)} · ${esc(w.topic)} · ${esc(w.pos)}</span>
          <div class="flashcard-word">${esc(w.stress)}</div>
          <div class="muted">[${esc(w.phonetic)}]</div>
          <div style="margin-top:12px">
            <button class="btn btn-sm" id="btnSpeakWord">🔊 Tinglash</button>
          </div>
          ${state.srsRevealed ? `
            <hr style="width:100%;border:none;border-top:1px solid var(--border);margin:16px 0" />
            <div class="flashcard-uz">${esc(w.uz)}</div>
            <div style="font-size:14px">${esc(w.example_ru)}</div>
            <div class="muted">${esc(w.example_uz)}</div>
          ` : `<div class="muted" style="margin-top:18px">Tarjimasini ko‘rish uchun kartochkaga bosing 👆</div>`}
        </div>
        ${state.srsRevealed ? `
          <div class="grid-2">
            <button class="btn btn-danger" data-rate="1">❌ Qayta (${esc(card.intervals["1"])})</button>
            <button class="btn btn-warn" data-rate="2">😅 Qiyin (${esc(card.intervals["2"])})</button>
            <button class="btn btn-ok" data-rate="3">✅ Yaxshi (${esc(card.intervals["3"])})</button>
            <button class="btn btn-primary" data-rate="4">⚡ Oson (${esc(card.intervals["4"])})</button>
          </div>
        ` : `<button class="btn btn-primary btn-block" id="btnRevealWord">👁 Tarjimasini ko‘rish</button>`}
      `;
    }

    el.innerHTML = switcher + `
      <div class="seg-tabs">
        ${["A1", "A2", "B1", "B2"].map((lvl) => `<button class="seg-btn ${state.srsLevel === lvl ? "active" : ""}" data-srs-lvl="${lvl}">${lvl}</button>`).join("")}
      </div>
      <div class="muted" style="margin-bottom:8px;display:flex;justify-content:space-between">
        <span>Navbatda: <b>${state.srsCards.length}</b></span>
        <span>Bugun: <b>${stats.reviewed_today}</b> · Jami: <b>${stats.total_enrolled}</b></span>
      </div>
      ${bodyHtml}
    `;
    bindSwitcher();

    el.querySelectorAll("[data-srs-lvl]").forEach((b) => {
      b.onclick = async () => {
        state.srsLevel = b.dataset.srsLvl;
        await loadSRS();
        renderSRS();
      };
    });
    const enrollBtn = el.querySelector("#btnEnrollMore");
    if (enrollBtn) {
      enrollBtn.onclick = async () => {
        const res = await api("/api/v1/srs/enroll", { method: "POST", json: { level: state.srsLevel } });
        showToast(res.added > 0 ? `+${res.added} ta so‘z qo‘shildi` : "Barcha so‘zlar qo‘shilgan");
        await loadSRS();
        renderSRS();
      };
    }
    const speakBtn = el.querySelector("#btnSpeakWord");
    if (speakBtn && card) {
      speakBtn.onclick = (e) => {
        e.stopPropagation();
        speakText(card.word.ru);
      };
    }
    const revealBtn = el.querySelector("#btnRevealWord");
    const box = el.querySelector("#flashcardBox");
    if (revealBtn) {
      revealBtn.onclick = () => {
        state.srsRevealed = true;
        renderSRS();
      };
    }
    if (box && !state.srsRevealed) {
      box.onclick = () => {
        state.srsRevealed = true;
        renderSRS();
      };
    }
    el.querySelectorAll("[data-rate]").forEach((b) => {
      b.onclick = async () => {
        const rating = Number(b.dataset.rate);
        const res = await api("/api/v1/srs/review", {
          method: "POST",
          json: { word_id: card.word.id, rating }
        });
        haptic("medium");
        showToast(res.xp_awarded ? `+${res.xp_awarded} XP ⭐` : (res.xp_note || "Takrorlandi"));
        await Promise.all([loadSRS(), loadMe()]);
        renderSRS();
      };
    });
  }

  // ---- QUIZ TAB ----
  async function startQuiz(type) {
    state.quizType = type;
    const path = type === "placement"
      ? "/api/v1/quiz/placement"
      : type === "mistakes"
        ? "/api/v1/quiz/mistakes"
        : `/api/v1/quiz/daily?level=${encodeURIComponent(state.me?.user?.level || "A1")}`;
    const data = await api(path);
    state.quizQuestions = data.questions || [];
    if (state.quizQuestions.length === 0) {
      showToast("Savollar topilmadi");
      return;
    }
    state.quizIndex = 0;
    state.quizAnswers = [];
    state.quizResult = null;
    state.quizMode = "running";
    renderQuiz();
  }

  // ---- QUIZ & CASES TAB ----
  async function loadCases() {
    state.casesData = await api("/api/v1/cases");
  }

  async function startCaseSession(mode) {
    try {
      const data = await api("/api/v1/cases/start", { method: "POST", json: { mode } });
      state.caseTitle = data.title_uz || "Kelishik mashqi";
      state.caseDrills = data.drills || [];
      state.caseIndex = 0;
      state.caseAnswers = [];
      state.caseResult = null;
      state.caseView = "running";
      renderQuiz();
    } catch (err) {
      showToast(err.message);
    }
  }

  function stopExamTimer() {
    if (state.examTimerId) {
      clearInterval(state.examTimerId);
      state.examTimerId = null;
    }
  }

  function formatMMSS(sec) {
    const s = Math.max(0, Math.floor(sec));
    const m = Math.floor(s / 60);
    const r = s % 60;
    return `${String(m).padStart(2, "0")}:${String(r).padStart(2, "0")}`;
  }

  async function startExam(level) {
    stopExamTimer();
    try {
      const res = await api(`/api/v1/exam/start?level=${encodeURIComponent(level)}`);
      state.exam = {
        level: res.level,
        duration_sec: res.duration_sec || 600,
        remaining: res.duration_sec || 600,
        pass_pct: res.pass_pct || 75,
        questions: res.questions || [],
        index: 0,
        answers: [],
        result: null,
        startedAt: Date.now()
      };
      state.examTimerId = setInterval(() => {
        if (!state.exam || state.exam.result) { stopExamTimer(); return; }
        state.exam.remaining = Math.max(0, state.exam.duration_sec - Math.floor((Date.now() - state.exam.startedAt) / 1000));
        const pill = document.getElementById("examTimer");
        if (pill) {
          pill.textContent = `⏱ ${formatMMSS(state.exam.remaining)}`;
          pill.classList.toggle("urgent", state.exam.remaining <= 60);
        }
        if (state.exam.remaining <= 0) {
          stopExamTimer();
          submitExam();
        }
      }, 1000);
      renderQuiz();
    } catch (err) { showToast(err.message); }
  }

  async function submitExam() {
    if (!state.exam || state.exam.result || state.exam.submitting) return;
    stopExamTimer();
    state.exam.submitting = true;
    const ex = state.exam;
    const elapsed = Math.floor((Date.now() - ex.startedAt) / 1000);
    // Include unanswered questions as -1 so backend grades full exam size accurately.
    const answeredMap = new Map(ex.answers.map((a) => [`${a.kind}:${a.id}`, a]));
    const fullAnswers = ex.questions.map((q) => answeredMap.get(`${q.kind}:${q.id}`) || { id: q.id, kind: q.kind, selected_index: -1 });
    try {
      const res = await api("/api/v1/exam/submit", {
        method: "POST",
        json: { level: ex.level, duration_sec: elapsed, answers: fullAnswers }
      });
      ex.result = res;
      ex.submitting = false;
      await loadMe();
      renderQuiz();
    } catch (err) {
      ex.submitting = false;
      showToast(err.message);
    }
  }

  function renderExamView(el, switcher, bindSwitcher) {
    const ex = state.exam;
    const closeExam = () => { stopExamTimer(); state.exam = null; setBackAction(null); renderQuiz(); };
    setBackAction(closeExam);
    if (ex.result) {
      const r = ex.result;
      const userName = state.me?.user?.first_name || "O‘quvchi";
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:40px">${r.passed ? "🎓" : "📘"}</div>
          <h2 class="card-title">${r.passed ? `Tabriklaymiz! ${esc(r.level)} imtihonidan o‘tdingiz!` : `${esc(r.level)} imtihoni yakunlandi`}</h2>
          <p style="font-size:18px;font-weight:700;margin:6px 0">${r.score} / ${r.total} (${r.pct}%) · +${r.xp_awarded} XP ⭐</p>
          <div class="muted">${r.passed ? "Sertifikatingiz ochildi!" : "O‘tish bali: 75%. Yana bir bor urinib ko‘ring!"}</div>
          <div class="grid-2" style="margin-top:12px">
            ${r.passed ? `<button class="btn btn-ok" id="btnExamCert">⬇️ Sertifikat (PNG)</button>` : `<button class="btn btn-primary" id="btnExamRetry">🔄 Qayta urinish</button>`}
            <button class="btn" id="btnExamClose">⬅️ Testlar</button>
          </div>
        </div>
        ${(r.results || []).slice(0, 15).map((item, idx) => {
          const q = ex.questions.find((x) => x.id === item.id && x.kind === item.kind) || {};
          return `
            <div class="card">
              <div style="font-weight:700">${idx + 1}. ${item.correct ? "✅ To‘g‘ri" : "❌ Noto‘g‘ri"}</div>
              <div style="margin:4px 0">${esc(q.prompt_ru || q.prompt_uz || "")}</div>
              ${!item.correct && q.options ? `<div class="muted">To‘g‘ri javob: <b>${esc(q.options[item.correct_index])}</b></div>` : ""}
              <div class="muted" style="margin-top:4px">💡 ${esc(item.explanation_uz)}</div>
            </div>
          `;
        }).join("")}
      `;
      bindSwitcher();
      const certBtn = el.querySelector("#btnExamCert");
      if (certBtn) certBtn.onclick = () => downloadCertificatePNG(userName, r.level);
      const retryBtn = el.querySelector("#btnExamRetry");
      if (retryBtn) retryBtn.onclick = () => startExam(r.level);
      el.querySelector("#btnExamClose").onclick = closeExam;
      return;
    }

    const q = ex.questions[ex.index];
    if (!q) { submitExam(); return; }
    const pct = Math.round(((ex.index + 1) / ex.questions.length) * 100);
    el.innerHTML = switcher + `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;gap:8px">
          <span class="badge">🎓 ${esc(ex.level)} imtihon · ${ex.index + 1}/${ex.questions.length}</span>
          <span id="examTimer" class="timer-pill ${ex.remaining <= 60 ? "urgent" : ""}">⏱ ${formatMMSS(ex.remaining)}</span>
        </div>
        <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
        <p style="margin:10px 0 4px">${esc(q.prompt_uz)}</p>
        ${q.prompt_ru ? `<h3 style="margin:4px 0 12px;font-size:18px">${esc(q.prompt_ru)}</h3>` : ""}
        ${(q.options || []).map((opt, idx) => `
          <button class="btn option-btn" data-exam-opt="${idx}">${esc(opt)}</button>
        `).join("")}
        <button class="btn btn-block" id="btnCancelExam" style="margin-top:6px">Bekor qilish</button>
      </div>
    `;
    bindSwitcher();
    el.querySelector("#btnCancelExam").onclick = closeExam;
    el.querySelectorAll("[data-exam-opt]").forEach((b) => {
      b.onclick = () => {
        ex.answers.push({ id: q.id, kind: q.kind, selected_index: Number(b.dataset.examOpt) });
        if (ex.index + 1 < ex.questions.length) {
          ex.index++;
          renderQuiz();
        } else {
          submitExam();
        }
      };
    });
  }

  function renderDuelView(el, switcher, bindSwitcher) {
    const d = state.duel;
    setBackAction(() => { state.duel = null; renderQuiz(); });
    if (d.submitted || d.result) {
      const entries = (d.result && d.result.entries) || d.entries || [];
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:36px">⚡</div>
          <h2 class="card-title">1v1 Bellashuv natijalari</h2>
          <div class="muted">Kod: <b>${esc(d.code)}</b> · ${esc(d.level)}</div>
          ${d.result ? `<p style="font-size:18px;font-weight:700;margin:8px 0">${d.result.score} / ${d.result.total} · +${d.result.xp_awarded} XP ⭐</p>` : ""}
          ${d.share_url ? `<div class="ref-box"><input class="ref-input" readonly value="${esc(d.share_url)}" /><button class="btn btn-primary btn-sm" id="btnCopyDuel">Nusxa</button></div>` : ""}
          <div style="margin-top:12px;text-align:left">
            ${entries.length === 0 ? `<div class="muted">Hozircha natijalar yo‘q.</div>` : entries.map((e, i) => `
              <div style="display:flex;justify-content:space-between;padding:6px 0;border-bottom:1px solid var(--border)">
                <span><b>${i === 0 ? "🥇" : i === 1 ? "🥈" : i === 2 ? "🥉" : (i + 1) + "."}</b> ${esc(e.first_name)}</span>
                <span><b>${e.score} / ${e.total}</b></span>
              </div>
            `).join("")}
          </div>
          <div class="grid-2" style="margin-top:12px">
            <button class="btn" id="btnRefreshDuel">🔄 Yangilash</button>
            <button class="btn btn-primary" id="btnCloseDuel">⬅️ Testlar</button>
          </div>
        </div>
      `;
      bindSwitcher();
      const cp = el.querySelector("#btnCopyDuel");
      if (cp) cp.onclick = async () => { try { await navigator.clipboard.writeText(d.share_url); showToast("Havola nusxalandi!"); } catch (_) {} };
      el.querySelector("#btnRefreshDuel").onclick = async () => {
        try {
          const fresh = await api(`/api/v1/duel/${encodeURIComponent(d.code)}`);
          state.duel = Object.assign({}, d, fresh);
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
      el.querySelector("#btnCloseDuel").onclick = () => { state.duel = null; setBackAction(null); renderQuiz(); };
      return;
    }

    const qs = d.questions || [];
    const q = qs[d.index];
    if (!q) { state.duel = null; renderQuiz(); return; }
    el.innerHTML = switcher + `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span class="badge">⚡ Bellashuv · ${esc(d.code)}</span>
          <span class="muted">${d.index + 1} / ${qs.length}</span>
        </div>
        <p style="margin:10px 0 4px">${esc(q.prompt_uz)}</p>
        ${q.prompt_ru ? `<h3 style="margin:4px 0 12px;font-size:18px">${esc(q.prompt_ru)}</h3>` : ""}
        ${(q.options || []).map((opt, idx) => `
          <button class="btn option-btn" data-duel-opt="${idx}">${esc(opt)}</button>
        `).join("")}
        <button class="btn btn-block" id="btnCancelDuel" style="margin-top:6px">Bekor qilish</button>
      </div>
    `;
    bindSwitcher();
    el.querySelector("#btnCancelDuel").onclick = () => { state.duel = null; setBackAction(null); renderQuiz(); };
    el.querySelectorAll("[data-duel-opt]").forEach((b) => {
      b.onclick = async () => {
        d.answers.push({ question_id: q.id, selected_index: Number(b.dataset.duelOpt) });
        if (d.index + 1 < qs.length) {
          d.index++;
          renderQuiz();
          return;
        }
        try {
          const res = await api(`/api/v1/duel/${encodeURIComponent(d.code)}/submit`, { method: "POST", json: { answers: d.answers } });
          d.result = res;
          d.submitted = true;
          d.entries = res.entries || [];
          await loadMe();
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
    });
  }

  function renderQuiz() {
    const el = document.getElementById("tab-quiz");
    const switcher = `
      <div class="seg-tabs">
        <button class="seg-btn ${state.quizSection === "quiz" ? "active" : ""}" data-qsec="quiz">🎯 Test</button>
        <button class="seg-btn ${state.quizSection === "cases" ? "active" : ""}" data-qsec="cases">🧩 Kelishik</button>
        <button class="seg-btn ${state.quizSection === "verbs" ? "active" : ""}" data-qsec="verbs">📖 Fe’llar</button>
        <button class="seg-btn ${state.quizSection === "listen" ? "active" : ""}" data-qsec="listen">🎧 Tinglash</button>
        <button class="seg-btn ${state.quizSection === "dictation" ? "active" : ""}" data-qsec="dictation">✍️ Imlo</button>
        <button class="seg-btn ${state.quizSection === "builder" ? "active" : ""}" data-qsec="builder">🔤 Gap</button>
      </div>
    `;
    const bindSwitcher = () => {
      el.querySelectorAll("[data-qsec]").forEach((b) => {
        b.onclick = async () => {
          state.quizSection = b.dataset.qsec;
          state.caseView = "menu";
          state.activeCase = null;
          state.verbView = "menu";
          state.activeVerb = null;
          state.listenView = "menu";
          state.builderView = "menu";
          setBackAction(null);
          if (state.quizSection === "cases") {
            await loadCases().catch((err) => showToast(err.message));
          } else if (state.quizSection === "verbs") {
            await loadVerbs().catch((err) => showToast(err.message));
          }
          renderQuiz();
        };
      });
    };

    if (state.quizSection === "cases") {
      renderCasesSection(el, switcher, bindSwitcher);
      return;
    }
    if (state.quizSection === "verbs") {
      renderVerbsSection(el, switcher, bindSwitcher);
      return;
    }
    if (state.quizSection === "listen") {
      renderListeningSection(el, switcher, bindSwitcher);
      return;
    }
    if (state.quizSection === "builder") {
      renderBuilderSection(el, switcher, bindSwitcher);
      return;
    }
    if (state.quizSection === "dictation") {
      renderDictationSection(el, switcher, bindSwitcher);
      return;
    }

    setBackAction(null);
    if (state.quizMode === "menu") {
      if (state.exam) {
        renderExamView(el, switcher, bindSwitcher);
        return;
      }
      if (state.duel) {
        renderDuelView(el, switcher, bindSwitcher);
        return;
      }
      const mCount = state.me?.quiz_mistake_count || 0;
      const exLvl = state.examLevel || state.me?.user?.level || "A1";
      el.innerHTML = switcher + `
        <div class="card">
          <h2 class="card-title">🎯 Kunlik bilim testi</h2>
          <p class="muted">Joriy darajangiz (${esc(state.me?.user?.level || "A1")}) bo‘yicha 5 ta tezkor savol va har biriga o‘zbekcha izoh.</p>
          <button class="btn btn-primary btn-block" id="btnStartDaily">Kunlik testni boshlash</button>
          ${mCount > 0 ? `<button class="btn btn-warn btn-block" id="btnStartMistakes" style="margin-top:8px">🔁 Xatolarimni yechish (${mCount})</button>` : ""}
        </div>
        <div class="card">
          <h2 class="card-title">🎓 Daraja imtihoni (ТРКИ · 10 daqiqa)</h2>
          <p class="muted">15 ta aralash savol (test + kelishik + fe’l). Kamida 75% to‘plab, sertifikatni oching!</p>
          <div class="seg-tabs" style="margin-bottom:10px">
            ${["A1", "A2", "B1", "B2"].map((lvl) => `<button class="seg-btn ${exLvl === lvl ? "active" : ""}" data-ex-lvl="${lvl}">${lvl}</button>`).join("")}
          </div>
          <button class="btn btn-primary btn-block" id="btnStartExam">🎓 ${esc(exLvl)} imtihonini boshlash</button>
        </div>
        <div class="card">
          <h2 class="card-title">⚡ Do‘st bilan bellashuv (1v1)</h2>
          <p class="muted">5 savolli bellashuv yarating va kodni do‘stingizga yuboring yoki mavjud kodni kiriting.</p>
          <button class="btn btn-ok btn-block" id="btnCreateDuel">⚡ Yangi bellashuv yaratish</button>
          <div class="ref-box">
            <input class="ref-input" id="duelCodeInput" placeholder="8 belgili kod..." maxlength="16" />
            <button class="btn btn-sm" id="btnJoinDuel">Qo‘shilish</button>
          </div>
        </div>
        <div class="card">
          <h2 class="card-title">🧭 Darajani aniqlash testi</h2>
          <p class="muted">12 ta bosqichli savol orqali rus tili darajangizni (A1, A2, B1 yoki B2) aniq belgilang.</p>
          <button class="btn btn-block" id="btnStartPlacement">Daraja testini boshlash</button>
        </div>
      `;
      bindSwitcher();
      el.querySelector("#btnStartDaily").onclick = () => startQuiz("daily");
      const mBtn = el.querySelector("#btnStartMistakes");
      if (mBtn) mBtn.onclick = () => startQuiz("mistakes");
      el.querySelector("#btnStartPlacement").onclick = () => startQuiz("placement");
      el.querySelectorAll("[data-ex-lvl]").forEach((b) => {
        b.onclick = () => { state.examLevel = b.dataset.exLvl; renderQuiz(); };
      });
      el.querySelector("#btnStartExam").onclick = () => startExam(exLvl);
      el.querySelector("#btnCreateDuel").onclick = async () => {
        try {
          const res = await api("/api/v1/duel/create", { method: "POST" });
          state.duel = Object.assign({ index: 0, answers: [], result: null }, res);
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
      el.querySelector("#btnJoinDuel").onclick = async () => {
        const code = (el.querySelector("#duelCodeInput").value || "").trim().toLowerCase();
        if (!code) { showToast("Bellashuv kodini kiriting"); return; }
        try {
          const res = await api(`/api/v1/duel/${encodeURIComponent(code)}`);
          state.duel = Object.assign({ index: 0, answers: [], result: null }, res);
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
      return;
    }

    if (state.quizMode === "result" && state.quizResult) {
      const r = state.quizResult;
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:40px">🏁</div>
          <h2 class="card-title">${r.quiz_type === "placement" ? "Daraja testi yakunlandi!" : "Test yakunlandi!"}</h2>
          <p style="font-size:18px;font-weight:700;margin:6px 0">${r.score} / ${r.total} to‘g‘ri · +${r.xp_awarded} XP ⭐</p>
          ${r.xp_note ? `<p class="muted" style="margin:0 0 6px">${esc(r.xp_note)}</p>` : ""}
          ${r.quiz_type === "placement" ? `<div class="badge" style="font-size:14px;padding:6px 14px">Sizning darajangiz: ${esc(r.new_level)}</div>` : ""}
          <button class="btn btn-primary btn-block" id="btnQuizAgain" style="margin-top:14px">Testlar menyusiga qaytish</button>
        </div>
        ${(r.results || []).map((item, idx) => {
          const q = state.quizQuestions.find((x) => x.id === item.question_id) || {};
          return `
            <div class="card">
              <div style="font-weight:700">${idx + 1}. ${item.correct ? "✅ To‘g‘ri" : "❌ Noto‘g‘ri"}</div>
              <div style="margin:4px 0">${esc(q.prompt_ru || q.prompt_uz || "")}</div>
              ${!item.correct && q.options ? `<div class="muted">To‘g‘ri javob: <b>${esc(q.options[item.correct_index])}</b></div>` : ""}
              <div class="muted" style="margin-top:4px">💡 ${esc(item.explanation_uz)}</div>
            </div>
          `;
        }).join("")}
      `;
      bindSwitcher();
      el.querySelector("#btnQuizAgain").onclick = () => {
        state.quizMode = "menu";
        renderQuiz();
      };
      return;
    }

    const q = state.quizQuestions[state.quizIndex];
    if (!q) {
      state.quizMode = "menu";
      renderQuiz();
      return;
    }
    const pct = Math.round(((state.quizIndex + 1) / state.quizQuestions.length) * 100);
    const curAnswer = state.quizAnswers[state.quizIndex];

    el.innerHTML = switcher + `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center">
          <span class="badge">${state.quizType === "placement" ? "Daraja testi" : "Kunlik test"} · ${esc(q.level)}</span>
          <span class="muted">${state.quizIndex + 1} / ${state.quizQuestions.length}</span>
        </div>
        <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
        <p style="margin:10px 0 4px">${esc(q.prompt_uz)}</p>
        <h3 style="margin:4px 0 14px;font-size:18px">${esc(q.prompt_ru)}</h3>
        ${(q.options || []).map((opt, idx) => `
          <button class="btn option-btn ${curAnswer === idx ? "selected" : ""}" data-opt="${idx}">${esc(opt)}</button>
        `).join("")}
        <div class="grid-2" style="margin-top:8px">
          <button class="btn" id="btnQuizCancel">Bekor qilish</button>
          <button class="btn btn-primary" id="btnQuizNext" ${curAnswer === undefined ? "disabled" : ""}>
            ${state.quizIndex + 1 === state.quizQuestions.length ? "Yakunlash 🏁" : "Keyingi ➡️"}
          </button>
        </div>
      </div>
    `;
    bindSwitcher();
    el.querySelectorAll("[data-opt]").forEach((b) => {
      b.onclick = () => {
        state.quizAnswers[state.quizIndex] = Number(b.dataset.opt);
        renderQuiz();
      };
    });
    el.querySelector("#btnQuizCancel").onclick = () => {
      state.quizMode = "menu";
      renderQuiz();
    };
    el.querySelector("#btnQuizNext").onclick = async () => {
      if (state.quizIndex + 1 < state.quizQuestions.length) {
        state.quizIndex++;
        renderQuiz();
        return;
      }
      const answers = state.quizQuestions.map((qq, idx) => ({
        question_id: qq.id,
        selected_index: state.quizAnswers[idx] ?? 0
      }));
      const endpoint = state.quizType === "placement"
        ? "/api/v1/quiz/placement/submit"
        : state.quizType === "mistakes"
          ? "/api/v1/quiz/mistakes/submit"
          : "/api/v1/quiz/daily/submit";
      state.quizResult = await api(endpoint, { method: "POST", json: { answers } });
      state.quizMode = "result";
      await loadMe();
      renderQuiz();
    };
  }

  function renderCasesSection(el, switcher, bindSwitcher) {
    const goMenu = () => {
      state.caseView = "menu";
      state.activeCase = null;
      setBackAction(null);
      renderQuiz();
    };

    if (state.caseView === "rule" && state.activeCase) {
      const gc = state.activeCase;
      setBackAction(goMenu);
      el.innerHTML = switcher + `
        <button class="btn btn-sm" id="btnCaseBack" style="margin-bottom:10px">⬅️ Kelishiklar ro‘yxati</button>
        <div class="card">
          <h2 class="card-title">${esc(gc.emoji)} ${esc(gc.name_uz)}</h2>
          <div class="muted">${esc(gc.name_ru)} · Savollar: <b>${esc(gc.questions_ru)}</b></div>
          <p style="margin:8px 0 0;font-size:14px">${esc(gc.summary_uz)}</p>
        </div>
        <div class="card">
          <h3 class="card-title">Qachon ishlatiladi</h3>
          <ul class="rule-list">${(gc.uses_uz || []).map((u) => `<li>${esc(u)}</li>`).join("")}</ul>
        </div>
        <div class="card">
          <h3 class="card-title">Qo‘shimchalar</h3>
          <ul class="rule-list">${(gc.endings_uz || []).map((e) => `<li>${esc(e)}</li>`).join("")}</ul>
        </div>
        <div class="card">
          <h3 class="card-title">Misollar</h3>
          ${(gc.examples || []).map((ex) => `
            <div class="example-box">
              <div>
                <div style="font-weight:700">${esc(ex.stress || ex.ru)}</div>
                <div class="muted">${esc(ex.uz)}</div>
              </div>
              <button class="btn btn-sm" data-say="${esc(ex.ru)}">🔊</button>
            </div>
          `).join("")}
        </div>
        <button class="btn btn-primary btn-block" id="btnStartThisCase">▶️ Mashqni boshlash (${state.casesData?.session_size || 6} ta savol)</button>
      `;
      bindSwitcher();
      el.querySelector("#btnCaseBack").onclick = goMenu;
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      el.querySelector("#btnStartThisCase").onclick = () => startCaseSession(gc.id);
      return;
    }

    if (state.caseView === "running") {
      const d = state.caseDrills[state.caseIndex];
      if (!d) { goMenu(); return; }
      setBackAction(goMenu);
      const pct = Math.round(((state.caseIndex + 1) / state.caseDrills.length) * 100);
      const cur = state.caseAnswers[state.caseIndex];
      const gapHtml = esc(d.sentence_ru).replace("___", `<span class="gap-blank">${cur !== undefined ? esc(d.options[cur]) : "____"}</span>`);
      el.innerHTML = switcher + `
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <span class="badge">${esc(state.caseTitle)} · ${esc(d.level)}</span>
            <span class="muted">${state.caseIndex + 1} / ${state.caseDrills.length}</span>
          </div>
          <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
          <div class="sentence-gap">${gapHtml}</div>
          <div class="muted">🔤 So‘z: <b>${esc(d.base)}</b> · 🇺🇿 ${esc(d.uz)}</div>
          <div style="margin-top:12px">
            ${(d.options || []).map((opt, idx) => `
              <button class="btn option-btn ${cur === idx ? "selected" : ""}" data-copt="${idx}">${esc(opt)}</button>
            `).join("")}
          </div>
          <div class="grid-2" style="margin-top:8px">
            <button class="btn" id="btnCaseCancel">Bekor qilish</button>
            <button class="btn btn-primary" id="btnCaseNext" ${cur === undefined ? "disabled" : ""}>
              ${state.caseIndex + 1 === state.caseDrills.length ? "Yakunlash 🏁" : "Keyingi ➡️"}
            </button>
          </div>
        </div>
      `;
      bindSwitcher();
      el.querySelectorAll("[data-copt]").forEach((b) => {
        b.onclick = () => {
          state.caseAnswers[state.caseIndex] = Number(b.dataset.copt);
          renderQuiz();
        };
      });
      el.querySelector("#btnCaseCancel").onclick = goMenu;
      el.querySelector("#btnCaseNext").onclick = async () => {
        if (state.caseIndex + 1 < state.caseDrills.length) {
          state.caseIndex++;
          renderQuiz();
          return;
        }
        const answers = state.caseDrills.map((dd, idx) => ({
          drill_id: dd.id,
          selected_index: state.caseAnswers[idx] ?? 0
        }));
        try {
          state.caseResult = await api("/api/v1/cases/submit", { method: "POST", json: { answers } });
          state.caseView = "result";
          await Promise.all([loadMe(), loadCases()]);
          renderQuiz();
        } catch (err) {
          showToast(err.message);
        }
      };
      return;
    }

    if (state.caseView === "result" && state.caseResult) {
      setBackAction(goMenu);
      const r = state.caseResult;
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:38px">🏁</div>
          <h2 class="card-title">${esc(state.caseTitle)} yakunlandi!</h2>
          <p style="font-size:18px;font-weight:700;margin:6px 0">${r.score} / ${r.total} to‘g‘ri · +${r.xp_awarded} XP ⭐</p>
          ${r.xp_note ? `<p class="muted" style="margin:0 0 6px">${esc(r.xp_note)}</p>` : ""}
          <button class="btn btn-primary btn-block" id="btnCasesHome" style="margin-top:10px">Kelishiklarga qaytish</button>
        </div>
        ${(r.results || []).map((item, idx) => `
          <div class="card">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:8px">
              <div>
                <div style="font-weight:700">${idx + 1}. ${item.correct ? "✅ To‘g‘ri" : "❌ Noto‘g‘ri"}</div>
                <div style="font-weight:700;margin:4px 0">${esc(item.filled_ru)}</div>
                <div class="muted">${esc(item.uz)}</div>
              </div>
              <button class="btn btn-sm" data-say="${esc(item.filled_ru)}">🔊</button>
            </div>
            <div class="muted" style="margin-top:6px">💡 ${esc(item.explanation_uz)}</div>
          </div>
        `).join("")}
      `;
      bindSwitcher();
      el.querySelector("#btnCasesHome").onclick = goMenu;
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      return;
    }

    setBackAction(null);
    const data = state.casesData;
    if (!data) {
      el.innerHTML = switcher + `<div class="card"><div class="muted">Yuklanmoqda...</div></div>`;
      bindSwitcher();
      loadCases().then(() => renderQuiz()).catch((err) => showToast(err.message));
      return;
    }
    const list = data.cases || [];
    el.innerHTML = switcher + `
      <div class="card">
        <h2 class="card-title">🧩 Kelishik trenajyori</h2>
        <p class="muted">6 ta rus tili kelishigi bo‘yicha qisqa qoida va interaktiv mashqlar. Bugungi XP mashqlari: <b>${data.sessions_today}/${data.max_rewarded_sessions}</b></p>
        <div class="grid-2" style="margin-top:10px">
          <button class="btn btn-primary" id="btnCaseMix">🔀 Aralash mashq</button>
          <button class="btn ${data.review_count > 0 ? "btn-warn" : ""}" id="btnCaseReview" ${data.review_count > 0 ? "" : "disabled"}>🔁 Xatolarim (${data.review_count || 0})</button>
        </div>
      </div>
      ${list.map((gc) => `
        <div class="card lesson-item" data-open-case="${esc(gc.id)}">
          <div style="flex:1">
            <span class="badge">${gc.total > 0 ? `${gc.accuracy_pct}% (${gc.correct}/${gc.total})` : "Yangi"}</span>
            <h3 class="card-title" style="margin-top:6px">${esc(gc.emoji)} ${esc(gc.name_uz)}</h3>
            <div class="muted">${esc(gc.name_ru)} · ${esc(gc.questions_ru)}</div>
            ${gc.total > 0 ? `<div class="progress-track" style="height:6px;margin-top:6px"><div class="progress-fill" style="width:${gc.accuracy_pct}%"></div></div>` : ""}
          </div>
          <span style="font-size:20px">➡️</span>
        </div>
      `).join("")}
    `;
    bindSwitcher();
    el.querySelector("#btnCaseMix").onclick = () => startCaseSession("mix");
    const revBtn = el.querySelector("#btnCaseReview");
    if (revBtn && data.review_count > 0) revBtn.onclick = () => startCaseSession("review");
    el.querySelectorAll("[data-open-case]").forEach((card) => {
      card.onclick = () => {
        const gc = list.find((x) => x.id === card.dataset.openCase);
        if (!gc) return;
        state.activeCase = gc;
        state.caseView = "rule";
        renderQuiz();
      };
    });
  }

  // ---- AI & PRONUNCIATION TAB ----
  async function renderAI() {
    const el = document.getElementById("tab-ai");
    const aiEnabled = state.me?.ai_enabled;

    let bodyHtml = "";
    if (state.aiMode === "roleplay") {
      bodyHtml = await buildRolePlayHtml(aiEnabled);
    } else if (state.aiMode === "pronounce") {
      setBackAction(null);
      if (state.drills.length === 0) {
        const res = await api(`/api/v1/pronunciation/drills?level=${encodeURIComponent(state.me?.user?.level || "A1")}`);
        state.drills = res.drills || [];
      }
      const d = state.drills[state.drillIndex % Math.max(1, state.drills.length)] || { ru: "Здравствуйте!", stress: "Здра́вствуйте!", uz: "Assalomu alaykum!", focus_tip_uz: "" };
      bodyHtml = `
        <div class="card">
          <span class="badge">🎙 Talaffuz mashqi · ${esc(d.level || "A1")}</span>
          <div style="font-size:20px;font-weight:800;margin:10px 0 4px">${esc(d.stress)}</div>
          <div class="muted">${esc(d.uz)}</div>
          <div style="margin-top:8px;font-size:13px">💡 ${esc(d.focus_tip_uz)}</div>
          <div class="grid-2" style="margin-top:12px">
            <button class="btn" id="btnDrillAudio">🔊 Namunani tinglash</button>
            <button class="btn" id="btnNextDrill">⏭ Keyingi ibora</button>
          </div>
          <button class="btn ${state.recording ? "btn-danger" : "btn-primary"} btn-block" id="btnRecordVoice" style="margin-top:10px" ${!aiEnabled ? "disabled" : ""}>
            ${state.recording ? "⏹ Yozishni to‘xtatish va tekshirish" : "🎙 Mikrofon bilan aytib ko‘rish"}
          </button>
          ${!aiEnabled ? `<div class="muted" style="margin-top:8px">Ovoz tahlili uchun serverda GEMINI_API_KEY kerak.</div>` : ""}
        </div>
        ${state.pronEval ? `<div class="card"><h3 class="card-title">AI tahlili</h3><div style="white-space:pre-wrap;font-size:14px">${esc(state.pronEval)}</div></div>` : ""}
      `;
    } else {
      setBackAction(null);
      const hist = await api(`/api/v1/ai/history?mode=${encodeURIComponent(state.aiMode)}`);
      state.aiHistory = hist.messages || [];
      bodyHtml = `
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;gap:6px;flex-wrap:wrap">
            <span class="muted">Bugungi AI limit: <b>${aiEnabled ? state.me.ai_remaining : "o‘chiq"}</b></span>
            <div style="display:flex;gap:6px">
              <button class="btn btn-sm ${state.me?.user?.voice_reply ? "btn-ok" : ""}" id="btnToggleVoiceReply">🎧 ${state.me?.user?.voice_reply ? "Avto: Yoqiq" : "Avto: O‘chiq"}</button>
              <button class="btn btn-sm" id="btnClearAI">🧹 Tozalash</button>
            </div>
          </div>
          <div class="chat-box" id="chatBox">
            ${state.aiHistory.length === 0 ? `<div class="muted">Ruscha salom yozing yoki savol bering — Anna javob beradi!</div>` : state.aiHistory.map((m) => `
              <div class="bubble ${m.role === "user" ? "bubble-user" : "bubble-model"}">
                ${esc(m.content)}
                ${m.role === "model" ? `<div style="margin-top:6px;display:flex;gap:6px;flex-wrap:wrap"><button class="btn btn-sm" data-say="${esc(m.content)}">🔊 Tinglash</button>${state.aiMode === "translate" ? `<button class="btn btn-sm" data-save-cw="${esc(m.content)}">➕ Lug‘atga</button>` : ""}</div>` : ""}
              </div>
            `).join("")}
          </div>
          <form class="chat-input-row" id="aiChatForm">
            <input class="text-input" id="aiInput" placeholder="${state.aiMode === "fix" ? "Tekshirish uchun ruscha gap yozing..." : state.aiMode === "translate" ? "Tarjima uchun matn yozing..." : "Ruscha yozing (masalan: Привет!)..."}" ${!aiEnabled ? "disabled" : ""} />
            ${state.aiMode === "chat" ? `<button class="btn mic-btn ${state.recording ? "btn-danger" : ""}" type="button" id="btnChatMic" title="Ovozli xabar" ${!aiEnabled ? "disabled" : ""}>${state.recording ? "⏹" : "🎙"}</button>` : ""}
            <button class="btn btn-primary" type="submit" ${!aiEnabled ? "disabled" : ""}>Yuborish</button>
          </form>
        </div>
      `;
    }

    el.innerHTML = `
      <div class="seg-tabs">
        <button class="seg-btn ${state.aiMode === "chat" ? "active" : ""}" data-ai-mode="chat">💬 Suhbat</button>
        <button class="seg-btn ${state.aiMode === "roleplay" ? "active" : ""}" data-ai-mode="roleplay">🎭 Rol</button>
        <button class="seg-btn ${state.aiMode === "fix" ? "active" : ""}" data-ai-mode="fix">✍️ Xato</button>
        <button class="seg-btn ${state.aiMode === "translate" ? "active" : ""}" data-ai-mode="translate">🌐 Tarjima</button>
        <button class="seg-btn ${state.aiMode === "pronounce" ? "active" : ""}" data-ai-mode="pronounce">🎙 Talaffuz</button>
      </div>
      ${bodyHtml}
    `;

    el.querySelectorAll("[data-ai-mode]").forEach((b) => {
      b.onclick = () => {
        state.aiMode = b.dataset.aiMode;
        if (state.aiMode !== "roleplay") setBackAction(null);
        renderAI();
      };
    });

    if (state.aiMode === "roleplay") {
      bindRolePlayEvents(el);
    } else if (state.aiMode === "pronounce") {
      const d = state.drills[state.drillIndex % Math.max(1, state.drills.length)];
      el.querySelector("#btnDrillAudio").onclick = () => d && speakText(d.ru);
      el.querySelector("#btnNextDrill").onclick = () => {
        state.drillIndex++;
        state.pronEval = "";
        renderAI();
      };
      el.querySelector("#btnRecordVoice").onclick = () => toggleRecording(d ? d.ru : "");
    } else {
      const box = el.querySelector("#chatBox");
      if (box) box.scrollTop = box.scrollHeight;
      el.querySelectorAll("[data-say]").forEach((b) => {
        b.onclick = () => speakText(b.dataset.say);
      });
      el.querySelectorAll("[data-save-cw]").forEach((b) => {
        b.onclick = async () => {
          const text = b.dataset.saveCw || "";
          const ru = (text.split("\n").find((ln) => /[А-Яа-яЁё]/.test(ln)) || text).replace(/[*_`]/g, "").trim().slice(0, 120);
          const uz = text.replace(/[*_`]/g, "").trim().slice(0, 200);
          if (!ru || !uz) return;
          try {
            await api("/api/v1/vocab/custom", { method: "POST", json: { ru, uz } });
            showToast("✅ Shaxsiy lug‘atga (SRS) qo‘shildi!");
          } catch (err) { showToast(err.message); }
        };
      });
      el.querySelector("#btnClearAI").onclick = async () => {
        await api(`/api/v1/ai/history?mode=${encodeURIComponent(state.aiMode)}`, { method: "DELETE" });
        renderAI();
      };
      const tvBtn = el.querySelector("#btnToggleVoiceReply");
      if (tvBtn) {
        tvBtn.onclick = async () => {
          const next = !state.me?.user?.voice_reply;
          const res = await api("/api/v1/me/settings", { method: "POST", json: { voice_reply: next } });
          state.me.user = res.user;
          showToast(next ? "🎧 Avto-ovoz yoqildi" : "Avto-ovoz o‘chirildi");
          renderAI();
        };
      }
      const chatMic = el.querySelector("#btnChatMic");
      if (chatMic) {
        chatMic.onclick = () => toggleAudioUpload("/api/v1/ai/chat/audio", "chat");
      }
      el.querySelector("#aiChatForm").onsubmit = async (e) => {
        e.preventDefault();
        const input = el.querySelector("#aiInput");
        const msg = input.value.trim();
        if (!msg) return;
        input.value = "";
        input.disabled = true;
        try {
          const res = await api("/api/v1/ai/chat", {
            method: "POST",
            json: { mode: state.aiMode, message: msg }
          });
          state.me.user = res.user;
          state.me.ai_remaining = res.ai_remaining;
          updateHeader();
          await renderAI();
        } catch (err) {
          showToast(err.message);
          input.disabled = false;
        }
      };
    }
  }

  // ---- ROLE-PLAY IN AI TAB ----
  async function buildRolePlayHtml(aiEnabled) {
    if (state.rpReview) {
      const rev = state.rpReview;
      setBackAction(() => {
        state.rpReview = null;
        state.rpActive = null;
        renderAI();
      });
      return `
        <div class="card">
          <h2 class="card-title">🏁 Tahlil: ${esc(rev.title)}</h2>
          <div class="muted" style="margin-bottom:8px">Javoblaringiz: <b>${rev.turns}</b> · +${rev.xp_awarded} XP ⭐</div>
          <div class="review-box">${esc(rev.review || "Hali birorta javob yozmagan edingiz.")}</div>
          <div class="grid-2" style="margin-top:12px">
            <button class="btn btn-primary" id="btnRpAgain">🔁 Qaytadan</button>
            <button class="btn" id="btnRpList">🎭 Boshqa vaziyat</button>
          </div>
        </div>
      `;
    }

    if (state.rpActive) {
      const sc = state.rpActive;
      setBackAction(() => {
        state.rpActive = null;
        state.rpMessages = [];
        renderAI();
      });
      return `
        <div class="card">
          <div class="rp-meta">
            <button class="btn btn-sm" id="btnRpBack">⬅️ Vaziyatlar</button>
            <span class="badge">${esc(sc.level)} · Javob: ${state.rpTurnsUsed}/${state.rpMaxTurns}</span>
          </div>
          <h3 class="card-title" style="margin-top:8px">${esc(sc.emoji)} ${esc(sc.title_uz)}</h3>
          <div class="muted">${esc(sc.setting_uz)}</div>
          <details class="rp-details">
            <summary>🎯 Vazifa va yordamchi iboralar</summary>
            <ul class="rule-list">${(sc.goals_uz || []).map((g) => `<li>${esc(g)}</li>`).join("")}</ul>
            ${(sc.phrases || []).map((p) => `
              <div class="example-box">
                <div>
                  <div style="font-weight:700">${esc(p.stress || p.ru)}</div>
                  <div class="muted">${esc(p.uz)}</div>
                </div>
                <button class="btn btn-sm" data-say="${esc(p.ru)}">🔊</button>
              </div>
            `).join("")}
            ${sc.note_uz ? `<div class="muted" style="margin-top:6px">⚠️ ${esc(sc.note_uz)}</div>` : ""}
          </details>
        </div>
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">
            <span class="muted">AI limit: <b>${aiEnabled ? state.me.ai_remaining : "o‘chiq"}</b></span>
            <button class="btn btn-sm btn-ok" id="btnRpFinish" ${!aiEnabled ? "disabled" : ""}>🏁 Yakunlash va tahlil</button>
          </div>
          <div class="chat-box" id="rpChatBox">
            ${state.rpMessages.map((m) => `
              <div class="bubble ${m.role === "user" ? "bubble-user" : "bubble-model"}">
                ${esc(m.content)}
                ${m.role === "model" ? `<div style="margin-top:6px;display:flex;gap:6px;flex-wrap:wrap"><button class="btn btn-sm" data-say="${esc(m.content)}">🔊 Tinglash</button>${state.aiMode === "translate" ? `<button class="btn btn-sm" data-save-cw="${esc(m.content)}">➕ Lug‘atga</button>` : ""}</div>` : ""}
              </div>
            `).join("")}
          </div>
          <form class="chat-input-row" id="rpChatForm">
            <input class="text-input" id="rpInput" placeholder="${state.rpTurnsUsed >= state.rpMaxTurns ? "Suhbat yakuniga yetdi — Yakunlash ni bosing" : "Ruscha javob yozing..."}" ${!aiEnabled || state.rpTurnsUsed >= state.rpMaxTurns ? "disabled" : ""} />
            <button class="btn mic-btn ${state.recording ? "btn-danger" : ""}" type="button" id="btnRpMic" title="Ovozli javob" ${!aiEnabled || state.rpTurnsUsed >= state.rpMaxTurns ? "disabled" : ""}>${state.recording ? "⏹" : "🎙"}</button>
            <button class="btn btn-primary" type="submit" ${!aiEnabled || state.rpTurnsUsed >= state.rpMaxTurns ? "disabled" : ""}>Yuborish</button>
          </form>
        </div>
      `;
    }

    setBackAction(null);
    const data = await api("/api/v1/roleplay");
    state.rpScenarios = data.scenarios || [];
    state.rpMaxTurns = data.max_turns || 8;
    if (!aiEnabled) {
      return `<div class="card"><h3 class="card-title">🎭 Rol o‘yinlari</h3><p class="muted">Serverda GEMINI_API_KEY sozlanmagan.</p></div>`;
    }
    return `
      <div class="card">
        <h3 class="card-title">🎭 Hayotiy rol o‘yinlari</h3>
        <p class="muted" style="margin:0">Vaziyatni tanlang va AI suhbatdosh bilan ruscha muloqot qiling. Oxirida 10 ballik tahlil beriladi.</p>
      </div>
      ${state.rpScenarios.map((sc) => `
        <div class="card lesson-item" data-open-rp="${esc(sc.id)}">
          <div>
            <span class="badge ${sc.active ? "badge-done" : ""}">${esc(sc.level)}${sc.active ? ` · Davom (${sc.turns_used}/${state.rpMaxTurns})` : ""}</span>
            <h3 class="card-title" style="margin-top:6px">${esc(sc.emoji)} ${esc(sc.title_uz)}</h3>
            <div class="muted">${esc(sc.role_uz)} · ${esc(sc.setting_uz)}</div>
          </div>
          <span style="font-size:20px">➡️</span>
        </div>
      `).join("")}
    `;
  }

  function bindRolePlayEvents(el) {
    el.querySelectorAll("[data-say]").forEach((b) => {
      b.onclick = () => speakText(b.dataset.say);
    });
    const listBtn = el.querySelector("#btnRpList");
    if (listBtn) {
      listBtn.onclick = () => {
        state.rpReview = null;
        state.rpActive = null;
        setBackAction(null);
        renderAI();
      };
    }
    const againBtn = el.querySelector("#btnRpAgain");
    if (againBtn && state.rpReview) {
      againBtn.onclick = async () => {
        const id = state.rpReview.id;
        state.rpReview = null;
        const res = await api(`/api/v1/roleplay/${encodeURIComponent(id)}/start`, { method: "POST" });
        state.rpActive = res.scenario;
        state.rpMessages = res.messages || [];
        state.rpTurnsUsed = res.turns_used || 0;
        renderAI();
      };
    }
    const backBtn = el.querySelector("#btnRpBack");
    if (backBtn) {
      backBtn.onclick = () => {
        state.rpActive = null;
        state.rpMessages = [];
        setBackAction(null);
        renderAI();
      };
    }
    const box = el.querySelector("#rpChatBox");
    if (box) box.scrollTop = box.scrollHeight;

    el.querySelectorAll("[data-open-rp]").forEach((card) => {
      card.onclick = async () => {
        const id = card.dataset.openRp;
        const sc = state.rpScenarios.find((x) => x.id === id);
        try {
          const res = sc && sc.active
            ? await api(`/api/v1/roleplay/${encodeURIComponent(id)}/history`)
            : await api(`/api/v1/roleplay/${encodeURIComponent(id)}/start`, { method: "POST" });
          state.rpActive = res.scenario;
          state.rpMessages = res.messages || [];
          state.rpTurnsUsed = res.turns_used || 0;
          state.rpMaxTurns = res.max_turns || 8;
          renderAI();
        } catch (err) {
          showToast(err.message);
        }
      };
    });

    const finBtn = el.querySelector("#btnRpFinish");
    if (finBtn && state.rpActive) {
      finBtn.onclick = async () => {
        finBtn.disabled = true;
        finBtn.textContent = "Tahlil qilinmoqda...";
        try {
          const sc = state.rpActive;
          const res = await api(`/api/v1/roleplay/${encodeURIComponent(sc.id)}/finish`, { method: "POST" });
          state.me.user = res.user;
          if (res.ai_remaining !== undefined) state.me.ai_remaining = res.ai_remaining;
          updateHeader();
          state.rpReview = {
            id: sc.id,
            title: `${sc.emoji} ${sc.title_uz}`,
            review: res.review,
            turns: res.turns || 0,
            xp_awarded: res.xp_awarded || 0
          };
          state.rpActive = null;
          state.rpMessages = [];
          renderAI();
        } catch (err) {
          showToast(err.message);
          finBtn.disabled = false;
          finBtn.textContent = "🏁 Yakunlash va tahlil";
        }
      };
    }

    const rpMic = el.querySelector("#btnRpMic");
    if (rpMic && state.rpActive) {
      rpMic.onclick = () => toggleAudioUpload(`/api/v1/roleplay/${encodeURIComponent(state.rpActive.id)}/audio`, "roleplay");
    }

    const form = el.querySelector("#rpChatForm");
    if (form && state.rpActive) {
      form.onsubmit = async (e) => {
        e.preventDefault();
        const input = el.querySelector("#rpInput");
        const msg = input.value.trim();
        if (!msg) return;
        input.value = "";
        input.disabled = true;
        try {
          const sc = state.rpActive;
          const res = await api(`/api/v1/roleplay/${encodeURIComponent(sc.id)}/message`, {
            method: "POST",
            json: { message: msg }
          });
          state.rpMessages.push({ role: "user", content: msg });
          state.rpMessages.push({ role: "model", content: res.reply });
          state.rpTurnsUsed = res.turns_used;
          state.me.user = res.user;
          state.me.ai_remaining = res.ai_remaining;
          updateHeader();
          showToast(`+${res.xp_awarded} XP ⭐`);
          renderAI();
        } catch (err) {
          showToast(err.message);
          input.disabled = false;
        }
      };
    }
  }

  // ---- VOCAB BROWSER & CUSTOM WORDS ----
  async function renderVocabBrowse(el, switcher, bindSwitcher) {
    setBackAction(null);
    const params = new URLSearchParams();
    if (state.vocabLevel && state.vocabLevel !== "ALL") params.set("level", state.vocabLevel);
    if (state.vocabTopic && state.vocabTopic !== "ALL") params.set("topic", state.vocabTopic);
    if (state.vocabQuery.trim()) params.set("q", state.vocabQuery.trim());
    const data = await api(`/api/v1/vocab?${params.toString()}`);
    state.vocabList = data.words || [];
    state.vocabTopics = data.topics || [];
    const shown = state.vocabList.slice(0, 60);
    el.innerHTML = switcher + `
      <div class="card">
        <form class="chat-input-row" id="vocabSearchForm">
          <input class="text-input" id="vocabSearchInput" placeholder="Ruscha yoki o‘zbekcha qidirish..." value="${esc(state.vocabQuery)}" />
          <button class="btn btn-primary" type="submit">Qidirish</button>
        </form>
        <div class="chip-row">
          ${["ALL", "A1", "A2", "B1", "B2"].map((lvl) => `<button class="chip ${state.vocabLevel === lvl ? "active" : ""}" data-vlvl="${lvl}">${lvl === "ALL" ? "Hammasi" : lvl}</button>`).join("")}
        </div>
        ${state.vocabTopics.length > 0 ? `
          <div class="chip-row">
            <button class="chip ${state.vocabTopic === "ALL" ? "active" : ""}" data-vtopic="ALL">Barcha mavzular</button>
            ${state.vocabTopics.slice(0, 12).map((t) => `<button class="chip ${state.vocabTopic === t ? "active" : ""}" data-vtopic="${esc(t)}">${esc(t)}</button>`).join("")}
          </div>
        ` : ""}
        <div class="muted" style="margin-top:8px">Topildi: <b>${state.vocabList.length}</b> ta so‘z</div>
      </div>
      <div class="card">
        <h3 class="card-title" style="margin-bottom:4px">🔎 Chuqur so‘z tahlili (AI)</h3>
        <div class="muted" style="margin-bottom:8px">Kelishik turlanishi, fe’l tuslanishi, urg‘u va misollar (keshlangan so‘zlar limitsiz).</div>
        <form class="chat-input-row" id="wordAnalyzeForm">
          <input class="text-input" id="wordAnalyzeInput" placeholder="Masalan: книга, идти, красивый..." value="${esc(state.wordAnalysis ? state.wordAnalysis.word : "")}" />
          <button class="btn btn-primary" type="submit">Tahlil</button>
        </form>
        ${state.wordAnalysis ? `<div class="analysis-box"><b>${esc(state.wordAnalysis.word)}</b>${state.wordAnalysis.cached ? ` <span class="badge badge-done">kesh</span>` : ""}\n${esc(state.wordAnalysis.analysis)}</div>` : ""}
      </div>
      ${shown.map((w) => `
        <div class="card example-box" style="margin-top:0;margin-bottom:8px">
          <div style="flex:1">
            <div style="font-weight:700">${esc(w.stress)} <span class="badge">${esc(w.level)}</span></div>
            <div class="muted">${esc(w.uz)} · ${esc(w.topic)}</div>
          </div>
          <div style="display:flex;gap:6px">
            <button class="btn btn-sm" data-say="${esc(w.ru)}">🔊</button>
            <button class="btn btn-sm" data-analyze-w="${esc(w.ru)}" title="Tahlil">🔎</button>
            ${w.enrolled ? `<span class="badge badge-done">${w.mastered ? "✅" : "SRS"}</span>` : `<button class="btn btn-sm btn-primary" data-enroll-w="${esc(w.id)}">➕</button>`}
          </div>
        </div>
      `).join("")}
    `;
    bindSwitcher();
    const runAnalyze = async (word) => {
      const clean = String(word || "").trim();
      if (!clean) return;
      showToast("So‘z tahlil qilinmoqda...");
      try {
        const res = await api("/api/v1/vocab/analyze", { method: "POST", json: { word: clean } });
        state.wordAnalysis = res;
        renderSRS();
      } catch (err) { showToast(err.message); }
    };
    el.querySelector("#wordAnalyzeForm").onsubmit = (e) => {
      e.preventDefault();
      runAnalyze(el.querySelector("#wordAnalyzeInput").value);
    };
    el.querySelectorAll("[data-analyze-w]").forEach((b) => {
      b.onclick = () => runAnalyze(b.dataset.analyzeW);
    });
    el.querySelector("#vocabSearchForm").onsubmit = (e) => {
      e.preventDefault();
      state.vocabQuery = el.querySelector("#vocabSearchInput").value;
      renderSRS();
    };
    el.querySelectorAll("[data-vlvl]").forEach((b) => {
      b.onclick = () => { state.vocabLevel = b.dataset.vlvl; state.vocabTopic = "ALL"; renderSRS(); };
    });
    el.querySelectorAll("[data-vtopic]").forEach((b) => {
      b.onclick = () => { state.vocabTopic = b.dataset.vtopic; renderSRS(); };
    });
    el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
    el.querySelectorAll("[data-enroll-w]").forEach((b) => {
      b.onclick = async () => {
        await api("/api/v1/srs/enroll-word", { method: "POST", json: { word_id: b.dataset.enrollW } });
        showToast("✅ SRS kartochkalariga qo‘shildi!");
        renderSRS();
      };
    });
  }

  async function renderCustomWords(el, switcher, bindSwitcher) {
    setBackAction(null);
    const data = await api("/api/v1/vocab/custom");
    state.customWords = data.words || [];
    el.innerHTML = switcher + `
      <div class="card">
        <h3 class="card-title">⭐ Shaxsiy so‘z qo‘shish</h3>
        <div class="muted" style="margin-bottom:8px">Qo‘shilgan so‘z avtomatik SRS kartochkalarga tushadi (${state.customWords.length} / ${data.max || 200}).</div>
        <form id="customWordForm" style="display:flex;flex-direction:column;gap:8px">
          <input class="text-input" id="cwRu" placeholder="Ruscha so‘z yoki ibora (majburiy)" required />
          <input class="text-input" id="cwUz" placeholder="O‘zbekcha tarjimasi (majburiy)" required />
          <input class="text-input" id="cwExRu" placeholder="Misol gap — ruscha (ixtiyoriy)" />
          <button class="btn btn-primary" type="submit">➕ Lug‘atga qo‘shish</button>
        </form>
      </div>
      ${state.customWords.length === 0 ? `<div class="card"><div class="muted">Hali shaxsiy so‘zlar yo‘q.</div></div>` : state.customWords.map((w) => `
        <div class="card example-box" style="margin-top:0;margin-bottom:8px">
          <div style="flex:1">
            <div style="font-weight:700">${esc(w.ru)}</div>
            <div class="muted">${esc(w.uz)}</div>
          </div>
          <div style="display:flex;gap:6px">
            <button class="btn btn-sm" data-say="${esc(w.ru)}">🔊</button>
            <button class="btn btn-sm btn-danger" data-del-cw="${esc(w.word_id)}">🗑</button>
          </div>
        </div>
      `).join("")}
    `;
    bindSwitcher();
    el.querySelector("#customWordForm").onsubmit = async (e) => {
      e.preventDefault();
      const ru = el.querySelector("#cwRu").value.trim();
      const uz = el.querySelector("#cwUz").value.trim();
      const example_ru = el.querySelector("#cwExRu").value.trim();
      if (!ru || !uz) return;
      try {
        await api("/api/v1/vocab/custom", { method: "POST", json: { ru, uz, example_ru } });
        showToast("✅ Qo‘shildi!");
        state.srsStats = null;
        renderSRS();
      } catch (err) { showToast(err.message); }
    };
    el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
    el.querySelectorAll("[data-del-cw]").forEach((b) => {
      b.onclick = async () => {
        await api(`/api/v1/vocab/custom/${encodeURIComponent(b.dataset.delCw)}`, { method: "DELETE" });
        showToast("O‘chirildi");
        state.srsStats = null;
        renderSRS();
      };
    });
  }

  // ---- VERB TRAINER SECTION ----
  async function loadVerbs() {
    state.verbsData = await api("/api/v1/verbs");
  }

  async function startVerbSession(mode) {
    try {
      const data = await api("/api/v1/verbs/start", { method: "POST", json: { mode } });
      state.verbTitle = data.title_uz || "Fe’l mashqi";
      state.verbDrills = data.drills || [];
      state.verbIndex = 0;
      state.verbAnswers = [];
      state.verbResult = null;
      state.verbView = "running";
      renderQuiz();
    } catch (err) { showToast(err.message); }
  }

  function renderVerbsSection(el, switcher, bindSwitcher) {
    const goMenu = () => { state.verbView = "menu"; state.activeVerb = null; setBackAction(null); renderQuiz(); };
    if (state.verbView === "rule" && state.activeVerb) {
      const vt = state.activeVerb;
      setBackAction(goMenu);
      el.innerHTML = switcher + `
        <button class="btn btn-sm" id="btnVerbBack" style="margin-bottom:10px">⬅️ Fe’llar ro‘yxati</button>
        <div class="card">
          <h2 class="card-title">${esc(vt.emoji)} ${esc(vt.name_uz)}</h2>
          <div class="muted">${esc(vt.name_ru)}</div>
          <p style="margin:8px 0 0;font-size:14px">${esc(vt.summary_uz)}</p>
        </div>
        <div class="card">
          <h3 class="card-title">Qachon ishlatiladi</h3>
          <ul class="rule-list">${(vt.uses_uz || []).map((u) => `<li>${esc(u)}</li>`).join("")}</ul>
        </div>
        <div class="card">
          <h3 class="card-title">Asosiy shakllar</h3>
          <ul class="rule-list">${(vt.patterns_uz || []).map((p) => `<li>${esc(p)}</li>`).join("")}</ul>
        </div>
        <div class="card">
          <h3 class="card-title">Misollar</h3>
          ${(vt.examples || []).map((ex) => `
            <div class="example-box">
              <div><div style="font-weight:700">${esc(ex.stress || ex.ru)}</div><div class="muted">${esc(ex.uz)}</div></div>
              <button class="btn btn-sm" data-say="${esc(ex.ru)}">🔊</button>
            </div>
          `).join("")}
        </div>
        <button class="btn btn-primary btn-block" id="btnStartThisVerb">▶️ Mashqni boshlash (${state.verbsData?.session_size || 6} ta savol)</button>
      `;
      bindSwitcher();
      el.querySelector("#btnVerbBack").onclick = goMenu;
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      el.querySelector("#btnStartThisVerb").onclick = () => startVerbSession(vt.id);
      return;
    }

    if (state.verbView === "running") {
      const d = state.verbDrills[state.verbIndex];
      if (!d) { goMenu(); return; }
      setBackAction(goMenu);
      const pct = Math.round(((state.verbIndex + 1) / state.verbDrills.length) * 100);
      const cur = state.verbAnswers[state.verbIndex];
      const gapHtml = esc(d.sentence_ru).replace("___", `<span class="gap-blank">${cur !== undefined ? esc(d.options[cur]) : "____"}</span>`);
      el.innerHTML = switcher + `
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <span class="badge">${esc(state.verbTitle)} · ${esc(d.level)}</span>
            <span class="muted">${state.verbIndex + 1} / ${state.verbDrills.length}</span>
          </div>
          <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
          <div class="sentence-gap">${gapHtml}</div>
          <div class="muted">🔤 Fe’l: <b>${esc(d.base)}</b> · 🇺🇿 ${esc(d.uz)}</div>
          <div style="margin-top:12px">
            ${(d.options || []).map((opt, idx) => `<button class="btn option-btn ${cur === idx ? "selected" : ""}" data-vopt="${idx}">${esc(opt)}</button>`).join("")}
          </div>
          <div class="grid-2" style="margin-top:8px">
            <button class="btn" id="btnVerbCancel">Bekor qilish</button>
            <button class="btn btn-primary" id="btnVerbNext" ${cur === undefined ? "disabled" : ""}>${state.verbIndex + 1 === state.verbDrills.length ? "Yakunlash 🏁" : "Keyingi ➡️"}</button>
          </div>
        </div>
      `;
      bindSwitcher();
      el.querySelectorAll("[data-vopt]").forEach((b) => { b.onclick = () => { state.verbAnswers[state.verbIndex] = Number(b.dataset.vopt); renderQuiz(); }; });
      el.querySelector("#btnVerbCancel").onclick = goMenu;
      el.querySelector("#btnVerbNext").onclick = async () => {
        if (state.verbIndex + 1 < state.verbDrills.length) { state.verbIndex++; renderQuiz(); return; }
        const answers = state.verbDrills.map((dd, idx) => ({ drill_id: dd.id, selected_index: state.verbAnswers[idx] ?? 0 }));
        try {
          state.verbResult = await api("/api/v1/verbs/submit", { method: "POST", json: { answers } });
          state.verbView = "result";
          await Promise.all([loadMe(), loadVerbs()]);
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
      return;
    }

    if (state.verbView === "result" && state.verbResult) {
      setBackAction(goMenu);
      const r = state.verbResult;
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:38px">📖</div>
          <h2 class="card-title">${esc(state.verbTitle)} yakunlandi!</h2>
          <p style="font-size:18px;font-weight:700;margin:6px 0">${r.score} / ${r.total} to‘g‘ri · +${r.xp_awarded} XP ⭐</p>
          ${r.xp_note ? `<p class="muted">${esc(r.xp_note)}</p>` : ""}
          <button class="btn btn-primary btn-block" id="btnVerbsHome">Fe’llarga qaytish</button>
        </div>
        ${(r.results || []).map((item, idx) => `
          <div class="card">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:8px">
              <div><div style="font-weight:700">${idx + 1}. ${item.correct ? "✅ To‘g‘ri" : "❌ Noto‘g‘ri"}</div><div style="font-weight:700;margin:4px 0">${esc(item.filled_ru)}</div><div class="muted">${esc(item.uz)}</div></div>
              <button class="btn btn-sm" data-say="${esc(item.filled_ru)}">🔊</button>
            </div>
            <div class="muted" style="margin-top:6px">💡 ${esc(item.explanation_uz)}</div>
          </div>
        `).join("")}
      `;
      bindSwitcher();
      el.querySelector("#btnVerbsHome").onclick = goMenu;
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      return;
    }

    setBackAction(null);
    const data = state.verbsData;
    if (!data) {
      el.innerHTML = switcher + `<div class="card"><div class="muted">Yuklanmoqda...</div></div>`;
      bindSwitcher();
      loadVerbs().then(() => renderQuiz()).catch((err) => showToast(err.message));
      return;
    }
    const list = data.topics || [];
    el.innerHTML = switcher + `
      <div class="card">
        <h2 class="card-title">📖 Fe’l trenajyori</h2>
        <p class="muted">Tuslanish, noto‘g‘ri fe’llar, НСВ/СВ va harakat fe’llari. Bugungi XP mashqlari: <b>${data.sessions_today}/${data.max_rewarded_sessions}</b></p>
        <div class="grid-2" style="margin-top:10px">
          <button class="btn btn-primary" id="btnVerbMix">🔀 Aralash mashq</button>
          <button class="btn ${data.review_count > 0 ? "btn-warn" : ""}" id="btnVerbReview" ${data.review_count > 0 ? "" : "disabled"}>🔁 Xatolarim (${data.review_count || 0})</button>
        </div>
      </div>
      ${list.map((vt) => `
        <div class="card lesson-item" data-open-verb="${esc(vt.id)}">
          <div style="flex:1">
            <span class="badge">${vt.total > 0 ? `${vt.accuracy_pct}% (${vt.correct}/${vt.total})` : "Yangi"}</span>
            <h3 class="card-title" style="margin-top:6px">${esc(vt.emoji)} ${esc(vt.name_uz)}</h3>
            <div class="muted">${esc(vt.name_ru)}</div>
            ${vt.total > 0 ? `<div class="progress-track" style="height:6px;margin-top:6px"><div class="progress-fill" style="width:${vt.accuracy_pct}%"></div></div>` : ""}
          </div>
          <span style="font-size:20px">➡️</span>
        </div>
      `).join("")}
    `;
    bindSwitcher();
    el.querySelector("#btnVerbMix").onclick = () => startVerbSession("mix");
    const revBtn = el.querySelector("#btnVerbReview");
    if (revBtn && data.review_count > 0) revBtn.onclick = () => startVerbSession("review");
    el.querySelectorAll("[data-open-verb]").forEach((card) => {
      card.onclick = () => {
        const vt = list.find((x) => x.id === card.dataset.openVerb);
        if (!vt) return;
        state.activeVerb = vt;
        state.verbView = "rule";
        renderQuiz();
      };
    });
  }

  // ---- LISTENING & SENTENCE BUILDER ----
  async function startListening() {
    const data = await api("/api/v1/practice/listening");
    state.listenItems = data.items || [];
    state.listenSessionsToday = data.sessions_today || 0;
    state.listenMaxSessions = data.max_rewarded_sessions || 5;
    state.listenIndex = 0;
    state.listenAnswers = [];
    state.listenResult = null;
    state.listenView = "running";
    renderQuiz();
  }

  function renderListeningSection(el, switcher, bindSwitcher) {
    const goMenu = () => { state.listenView = "menu"; setBackAction(null); renderQuiz(); };
    if (state.listenView === "running") {
      const it = state.listenItems[state.listenIndex];
      if (!it) { goMenu(); return; }
      setBackAction(goMenu);
      const pct = Math.round(((state.listenIndex + 1) / state.listenItems.length) * 100);
      const cur = state.listenAnswers[state.listenIndex];
      el.innerHTML = switcher + `
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <span class="badge">🎧 Tinglash · ${esc(it.level)}</span>
            <span class="muted">${state.listenIndex + 1} / ${state.listenItems.length}</span>
          </div>
          <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
          <div style="text-align:center;margin:16px 0">
            <button class="btn btn-primary" id="btnPlayListen">🔊 Audioni tinglash</button>
            <div class="muted" style="margin-top:6px">Ruscha matn javob bergandan keyin ko‘rinadi</div>
          </div>
          ${(it.options || []).map((opt, idx) => `
            <button class="btn option-btn ${cur === idx ? "selected" : ""}" data-lopt="${idx}">${esc(opt)}</button>
          `).join("")}
          <div class="grid-2" style="margin-top:8px">
            <button class="btn" id="btnListenCancel">Bekor qilish</button>
            <button class="btn btn-primary" id="btnListenNext" ${cur === undefined ? "disabled" : ""}>
              ${state.listenIndex + 1 === state.listenItems.length ? "Yakunlash 🏁" : "Keyingi ➡️"}
            </button>
          </div>
        </div>
      `;
      bindSwitcher();
      el.querySelector("#btnPlayListen").onclick = () => speakText(it.ru);
      el.querySelectorAll("[data-lopt]").forEach((b) => {
        b.onclick = () => { state.listenAnswers[state.listenIndex] = Number(b.dataset.lopt); renderQuiz(); };
      });
      el.querySelector("#btnListenCancel").onclick = goMenu;
      el.querySelector("#btnListenNext").onclick = async () => {
        if (state.listenIndex + 1 < state.listenItems.length) { state.listenIndex++; renderQuiz(); return; }
        const answers = state.listenItems.map((x, idx) => ({ id: x.id, selected_index: state.listenAnswers[idx] ?? 0 }));
        try {
          state.listenResult = await api("/api/v1/practice/listening/submit", { method: "POST", json: { answers } });
          state.listenView = "result";
          await loadMe();
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
      return;
    }

    if (state.listenView === "result" && state.listenResult) {
      setBackAction(goMenu);
      const r = state.listenResult;
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:38px">🎧</div>
          <h2 class="card-title">Tinglash mashqi yakunlandi!</h2>
          <p style="font-size:18px;font-weight:700;margin:6px 0">${r.score} / ${r.total} to‘g‘ri · +${r.xp_awarded} XP ⭐</p>
          ${r.xp_note ? `<p class="muted">${esc(r.xp_note)}</p>` : ""}
          <button class="btn btn-primary btn-block" id="btnListenAgain">Yana mashq</button>
        </div>
        ${(r.results || []).map((item, idx) => `
          <div class="card">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:8px">
              <div>
                <div style="font-weight:700">${idx + 1}. ${item.correct ? "✅ To‘g‘ri" : "❌ Noto‘g‘ri"}</div>
                <div style="font-weight:700;margin-top:4px">${esc(item.stress || item.ru)}</div>
                <div class="muted">${esc(item.uz)}</div>
              </div>
              <button class="btn btn-sm" data-say="${esc(item.ru)}">🔊</button>
            </div>
          </div>
        `).join("")}
      `;
      bindSwitcher();
      el.querySelector("#btnListenAgain").onclick = () => startListening().catch((err) => showToast(err.message));
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      return;
    }

    setBackAction(null);
    el.innerHTML = switcher + `
      <div class="card">
        <h2 class="card-title">🎧 Tinglab tushunish</h2>
        <p class="muted">Ruscha gap yoki so‘zni eshiting va 4 ta o‘zbekcha variantdan to‘g‘risini toping. Har bir to‘g‘ri javob +5 XP.</p>
        <button class="btn btn-primary btn-block" id="btnStartListen">Tinglash mashqini boshlash</button>
      </div>
    `;
    bindSwitcher();
    el.querySelector("#btnStartListen").onclick = () => startListening().catch((err) => showToast(err.message));
  }

  async function startBuilder() {
    const data = await api("/api/v1/practice/builder");
    state.builderItems = data.items || [];
    state.builderSessionsToday = data.sessions_today || 0;
    state.builderMaxSessions = data.max_rewarded_sessions || 5;
    state.builderIndex = 0;
    state.builderPicked = state.builderItems.map(() => []);
    state.builderResult = null;
    state.builderView = "running";
    renderQuiz();
  }

  function renderBuilderSection(el, switcher, bindSwitcher) {
    const goMenu = () => { state.builderView = "menu"; setBackAction(null); renderQuiz(); };
    if (state.builderView === "running") {
      const it = state.builderItems[state.builderIndex];
      if (!it) { goMenu(); return; }
      setBackAction(goMenu);
      const picked = state.builderPicked[state.builderIndex] || [];
      const pct = Math.round(((state.builderIndex + 1) / state.builderItems.length) * 100);
      el.innerHTML = switcher + `
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <span class="badge">🔤 Gap tuzish · ${esc(it.level)}</span>
            <span class="muted">${state.builderIndex + 1} / ${state.builderItems.length}</span>
          </div>
          <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
          <div style="font-weight:700;margin-top:8px">🇺🇿 ${esc(it.uz)}</div>
          <div class="builder-slot" id="builderSlot">
            ${picked.length === 0 ? `<span class="muted">Quyidagi so‘zlarni tartib bilan bosing...</span>` : picked.map((tIdx, pos) => `<button class="token-chip placed" data-rm="${pos}">${esc(it.tokens[tIdx])}</button>`).join("")}
          </div>
          <div class="token-pool">
            ${(it.tokens || []).map((tok, idx) => `<button class="token-chip ${picked.includes(idx) ? "used" : ""}" data-add="${idx}" ${picked.includes(idx) ? "disabled" : ""}>${esc(tok)}</button>`).join("")}
          </div>
          <div class="grid-2" style="margin-top:8px">
            <button class="btn" id="btnBuilderCancel">Bekor qilish</button>
            <button class="btn btn-primary" id="btnBuilderNext" ${picked.length === 0 ? "disabled" : ""}>
              ${state.builderIndex + 1 === state.builderItems.length ? "Tekshirish 🏁" : "Keyingi ➡️"}
            </button>
          </div>
        </div>
      `;
      bindSwitcher();
      el.querySelectorAll("[data-add]").forEach((b) => {
        b.onclick = () => {
          picked.push(Number(b.dataset.add));
          state.builderPicked[state.builderIndex] = picked;
          renderQuiz();
        };
      });
      el.querySelectorAll("[data-rm]").forEach((b) => {
        b.onclick = () => {
          picked.splice(Number(b.dataset.rm), 1);
          state.builderPicked[state.builderIndex] = picked;
          renderQuiz();
        };
      });
      el.querySelector("#btnBuilderCancel").onclick = goMenu;
      el.querySelector("#btnBuilderNext").onclick = async () => {
        if (state.builderIndex + 1 < state.builderItems.length) { state.builderIndex++; renderQuiz(); return; }
        const answers = state.builderItems.map((x, idx) => ({
          id: x.id,
          sentence: (state.builderPicked[idx] || []).map((tIdx) => x.tokens[tIdx]).join(" ")
        }));
        try {
          state.builderResult = await api("/api/v1/practice/builder/submit", { method: "POST", json: { answers } });
          state.builderView = "result";
          await loadMe();
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
      return;
    }

    if (state.builderView === "result" && state.builderResult) {
      setBackAction(goMenu);
      const r = state.builderResult;
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:38px">🔤</div>
          <h2 class="card-title">Gap tuzish yakunlandi!</h2>
          <p style="font-size:18px;font-weight:700;margin:6px 0">${r.score} / ${r.total} to‘g‘ri · +${r.xp_awarded} XP ⭐</p>
          ${r.xp_note ? `<p class="muted">${esc(r.xp_note)}</p>` : ""}
          <button class="btn btn-primary btn-block" id="btnBuilderAgain">Yana mashq</button>
        </div>
        ${(r.results || []).map((item, idx) => `
          <div class="card">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:8px">
              <div>
                <div style="font-weight:700">${idx + 1}. ${item.correct ? "✅ To‘g‘ri" : "❌ Noto‘g‘ri"}</div>
                <div style="font-weight:700;margin-top:4px">${esc(item.stress || item.ru)}</div>
                ${!item.correct && item.given ? `<div class="muted">Siz yozgan: <s>${esc(item.given)}</s></div>` : ""}
                <div class="muted">${esc(item.uz)}</div>
              </div>
              <button class="btn btn-sm" data-say="${esc(item.ru)}">🔊</button>
            </div>
          </div>
        `).join("")}
      `;
      bindSwitcher();
      el.querySelector("#btnBuilderAgain").onclick = () => startBuilder().catch((err) => showToast(err.message));
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      return;
    }

    setBackAction(null);
    el.innerHTML = switcher + `
      <div class="card">
        <h2 class="card-title">🔤 Gap tuzish mashqi</h2>
        <p class="muted">O‘zbekcha tarjimaga qarab aralashtirilgan ruscha so‘zlardan to‘g‘ri gap yig‘ing. Har bir to‘g‘ri gap +5 XP.</p>
        <button class="btn btn-primary btn-block" id="btnStartBuilder">Gap tuzishni boshlash</button>
      </div>
    `;
    bindSwitcher();
    el.querySelector("#btnStartBuilder").onclick = () => startBuilder().catch((err) => showToast(err.message));
  }

  async function startDictation() {
    const data = await api("/api/v1/practice/dictation");
    state.dictItems = data.items || [];
    state.dictIndex = 0;
    state.dictAnswers = state.dictItems.map(() => "");
    state.dictHint = false;
    state.dictResult = null;
    state.dictView = "running";
    renderQuiz();
  }

  function renderDictationSection(el, switcher, bindSwitcher) {
    const goMenu = () => { state.dictView = "menu"; setBackAction(null); renderQuiz(); };
    if (state.dictView === "running") {
      const it = state.dictItems[state.dictIndex];
      if (!it) { goMenu(); return; }
      setBackAction(goMenu);
      const pct = Math.round(((state.dictIndex + 1) / state.dictItems.length) * 100);
      const cur = state.dictAnswers[state.dictIndex] || "";
      el.innerHTML = switcher + `
        <div class="card">
          <div style="display:flex;justify-content:space-between;align-items:center">
            <span class="badge">✍️ Imlo · ${esc(it.level)}</span>
            <span class="muted">${state.dictIndex + 1} / ${state.dictItems.length}</span>
          </div>
          <div class="progress-track"><div class="progress-fill" style="width:${pct}%"></div></div>
          <div style="display:flex;gap:8px;justify-content:center;margin:14px 0">
            <button class="btn btn-primary" id="btnDictPlay">🔊 Audioni tinglash</button>
            <button class="btn btn-sm" id="btnDictHint">${state.dictHint ? "🙈 Yashirish" : "👁 Ishora"}</button>
          </div>
          ${state.dictHint ? `<div class="muted" style="text-align:center;margin-bottom:10px">🇺🇿 ${esc(it.uz)}</div>` : ""}
          <input class="text-input" style="width:100%;margin-bottom:10px" id="dictInput" placeholder="Eshitgan ruscha gapni yozing..." value="${esc(cur)}" />
          <div class="grid-2">
            <button class="btn" id="btnDictCancel">Bekor qilish</button>
            <button class="btn btn-primary" id="btnDictNext">${state.dictIndex + 1 === state.dictItems.length ? "Tekshirish 🏁" : "Keyingi ➡️"}</button>
          </div>
        </div>
      `;
      bindSwitcher();
      el.querySelector("#btnDictPlay").onclick = () => speakText(it.ru);
      el.querySelector("#btnDictHint").onclick = () => {
        state.dictAnswers[state.dictIndex] = el.querySelector("#dictInput").value;
        state.dictHint = !state.dictHint;
        renderQuiz();
      };
      el.querySelector("#btnDictCancel").onclick = goMenu;
      el.querySelector("#btnDictNext").onclick = async () => {
        state.dictAnswers[state.dictIndex] = el.querySelector("#dictInput").value.trim();
        if (state.dictIndex + 1 < state.dictItems.length) {
          state.dictIndex++;
          state.dictHint = false;
          renderQuiz();
          return;
        }
        const answers = state.dictItems.map((x, idx) => ({ id: x.id, text: state.dictAnswers[idx] || "" }));
        try {
          state.dictResult = await api("/api/v1/practice/dictation/submit", { method: "POST", json: { answers } });
          state.dictView = "result";
          await loadMe();
          renderQuiz();
        } catch (err) { showToast(err.message); }
      };
      return;
    }

    if (state.dictView === "result" && state.dictResult) {
      setBackAction(goMenu);
      const r = state.dictResult;
      el.innerHTML = switcher + `
        <div class="card" style="text-align:center">
          <div style="font-size:38px">✍️</div>
          <h2 class="card-title">Imlo mashqi yakunlandi!</h2>
          <p style="font-size:18px;font-weight:700;margin:6px 0">${r.score} / ${r.total} to‘g‘ri · +${r.xp_awarded} XP ⭐</p>
          ${r.xp_note ? `<p class="muted">${esc(r.xp_note)}</p>` : ""}
          <button class="btn btn-primary btn-block" id="btnDictAgain">Yana mashq</button>
        </div>
        ${(r.results || []).map((item, idx) => `
          <div class="card">
            <div style="display:flex;justify-content:space-between;align-items:center;gap:8px">
              <div>
                <div style="font-weight:700">${idx + 1}. ${item.correct ? (item.near ? "✅ To‘g‘ri (ё/е)" : "✅ To‘g‘ri") : "❌ Noto‘g‘ri"}</div>
                <div style="font-weight:700;margin-top:4px">${esc(item.stress || item.ru)}</div>
                ${!item.correct && item.given ? `<div class="muted">Siz yozgan: <s>${esc(item.given)}</s></div>` : ""}
                <div class="muted">${esc(item.uz)}</div>
              </div>
              <button class="btn btn-sm" data-say="${esc(item.ru)}">🔊</button>
            </div>
          </div>
        `).join("")}
      `;
      bindSwitcher();
      el.querySelector("#btnDictAgain").onclick = () => startDictation().catch((err) => showToast(err.message));
      el.querySelectorAll("[data-say]").forEach((b) => { b.onclick = () => speakText(b.dataset.say); });
      return;
    }

    setBackAction(null);
    el.innerHTML = switcher + `
      <div class="card">
        <h2 class="card-title">✍️ Imlo (Dictation) mashqi</h2>
        <p class="muted">Ruscha audioni eshiting va gapni klaviaturada yozing. Yuqoridagi <b>1.0x / 0.75x</b> tugmasi bilan sekinlashtirishingiz mumkin.</p>
        <button class="btn btn-primary btn-block" id="btnStartDict">Imlo mashqini boshlash</button>
      </div>
    `;
    bindSwitcher();
    el.querySelector("#btnStartDict").onclick = () => startDictation().catch((err) => showToast(err.message));
  }

  async function toggleAudioUpload(endpoint, kind) {
    if (!state.recording) {
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        const AudioCtx = window.AudioContext || window.webkitAudioContext;
        const ctx = new AudioCtx();
        const src = ctx.createMediaStreamSource(stream);
        const proc = ctx.createScriptProcessor(4096, 1, 1);
        const chunks = [];
        proc.onaudioprocess = (e) => { chunks.push(new Float32Array(e.inputBuffer.getChannelData(0))); };
        src.connect(proc);
        proc.connect(ctx.destination);
        state.recorderState = { stream, ctx, src, proc, chunks, sampleRate: ctx.sampleRate };
        state.recording = true;
        renderAI();
      } catch (_) {
        showToast("Mikrofonga ruxsat berilmadi");
      }
      return;
    }
    const rec = state.recorderState;
    state.recording = false;
    state.recorderState = null;
    if (!rec) return;
    rec.proc.disconnect();
    rec.src.disconnect();
    rec.stream.getTracks().forEach((t) => t.stop());
    const wavBlob = encodeWAVFromChunks(rec.chunks, rec.sampleRate, 16000);
    await rec.ctx.close().catch(() => {});
    showToast("Ovoz tahlil qilinmoqda...");
    try {
      const fd = new FormData();
      fd.append("audio", wavBlob, "voice.wav");
      fd.append("mime_type", "audio/wav");
      const res = await api(endpoint, { method: "POST", body: fd });
      state.me.user = res.user;
      if (res.ai_remaining !== undefined) state.me.ai_remaining = res.ai_remaining;
      if (kind === "roleplay") {
        state.rpMessages.push({ role: "user", content: res.transcript || "[Ovozli xabar]" });
        state.rpMessages.push({ role: "model", content: res.reply });
        state.rpTurnsUsed = res.turns_used;
      }
      updateHeader();
      showToast(`+${res.xp_awarded || 5} XP ⭐`);
      await renderAI();
      if (state.me?.user?.voice_reply && res.reply) {
        speakText(res.reply);
      }
    } catch (err) {
      showToast(err.message);
      renderAI();
    }
  }

  // Lightweight 16kHz mono WAV recorder via Web Audio API (works across iOS/Android/Desktop Telegram WebViews).
  async function toggleRecording(targetPhrase) {
    if (!state.recording) {
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        const AudioCtx = window.AudioContext || window.webkitAudioContext;
        const ctx = new AudioCtx();
        const src = ctx.createMediaStreamSource(stream);
        const proc = ctx.createScriptProcessor(4096, 1, 1);
        const chunks = [];
        proc.onaudioprocess = (e) => {
          chunks.push(new Float32Array(e.inputBuffer.getChannelData(0)));
        };
        src.connect(proc);
        proc.connect(ctx.destination);
        state.recorderState = { stream, ctx, src, proc, chunks, sampleRate: ctx.sampleRate };
        state.recording = true;
        renderAI();
      } catch (err) {
        showToast("Mikrofonga ruxsat berilmadi");
      }
      return;
    }

    const rec = state.recorderState;
    state.recording = false;
    state.recorderState = null;
    if (rec) {
      rec.proc.disconnect();
      rec.src.disconnect();
      rec.stream.getTracks().forEach((t) => t.stop());
      const wavBlob = encodeWAVFromChunks(rec.chunks, rec.sampleRate, 16000);
      await rec.ctx.close().catch(() => {});

      state.pronEval = "Tahlil qilinmoqda...";
      renderAI();
      try {
        const fd = new FormData();
        fd.append("audio", wavBlob, "speech.wav");
        fd.append("target_phrase", targetPhrase);
        fd.append("mime_type", "audio/wav");
        const res = await api("/api/v1/pronunciation/evaluate", { method: "POST", body: fd });
        state.pronEval = res.evaluation;
        state.me.user = res.user;
        state.me.ai_remaining = res.ai_remaining;
        updateHeader();
        showToast("+15 XP ⭐");
      } catch (err) {
        state.pronEval = "Xatolik: " + err.message;
      }
      renderAI();
    }
  }

  function encodeWAVFromChunks(chunks, srcRate, dstRate) {
    let totalLen = 0;
    for (const c of chunks) totalLen += c.length;
    const merged = new Float32Array(totalLen);
    let off = 0;
    for (const c of chunks) {
      merged.set(c, off);
      off += c.length;
    }

    const ratio = srcRate / dstRate;
    const outLen = Math.max(1, Math.floor(merged.length / ratio));
    const pcm = new Int16Array(outLen);
    for (let i = 0; i < outLen; i++) {
      const s = Math.max(-1, Math.min(1, merged[Math.floor(i * ratio)] || 0));
      pcm[i] = s < 0 ? s * 0x8000 : s * 0x7fff;
    }

    const buf = new ArrayBuffer(44 + pcm.length * 2);
    const view = new DataView(buf);
    const writeStr = (o, s) => { for (let i = 0; i < s.length; i++) view.setUint8(o + i, s.charCodeAt(i)); };
    writeStr(0, "RIFF");
    view.setUint32(4, 36 + pcm.length * 2, true);
    writeStr(8, "WAVE");
    writeStr(12, "fmt ");
    view.setUint32(16, 16, true);
    view.setUint16(20, 1, true);
    view.setUint16(22, 1, true);
    view.setUint32(24, dstRate, true);
    view.setUint32(28, dstRate * 2, true);
    view.setUint16(32, 2, true);
    view.setUint16(34, 16, true);
    writeStr(36, "data");
    view.setUint32(40, pcm.length * 2, true);
    for (let i = 0; i < pcm.length; i++) {
      view.setInt16(44 + i * 2, pcm[i], true);
    }
    return new Blob([buf], { type: "audio/wav" });
  }

  document.querySelectorAll(".nav-btn").forEach((btn) => {
    btn.onclick = () => switchTab(btn.dataset.tab);
  });
  updateSpeedPill();
  const speedBtn = document.getElementById("pillSpeed");
  if (speedBtn) {
    speedBtn.onclick = () => {
      state.audioRate = state.audioRate === 1.0 ? 0.75 : 1.0;
      try { localStorage.setItem("rusedu_rate", String(state.audioRate)); } catch (_) {}
      updateSpeedPill();
      showToast(state.audioRate === 0.75 ? "🐢 Sekin ovoz (0.75x)" : "▶ Oddiy ovoz (1.0x)");
    };
  }

  if ("serviceWorker" in navigator) {
    window.addEventListener("load", () => {
      navigator.serviceWorker.register("/sw.js").catch(() => {});
    });
  }

  loadMe()
    .then(() => renderHome())
    .catch((err) => {
      document.getElementById("tab-home").innerHTML = `
        <div class="card">
          <h3 class="card-title">Ulanishda xatolik</h3>
          <p class="muted">${esc(err.message)}</p>
        </div>`;
    });
})();
