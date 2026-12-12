const DEFAULT_ALLOWED_USERNAME = "marviggs";

export function isAuthorizedTelegramUser(from, allowedUsername = DEFAULT_ALLOWED_USERNAME) {
  if (!from || typeof from.username !== "string") {
    return false;
  }
  const actual = from.username.trim().replace(/^@+/, "").toLowerCase();
  const expected = String(allowedUsername || DEFAULT_ALLOWED_USERNAME)
    .trim()
    .replace(/^@+/, "")
    .toLowerCase();
  return actual !== "" && actual === expected;
}

function escHtml(text) {
  return String(text ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

function trunc(text, max = 140) {
  const s = String(text ?? "").trim();
  if (s.length <= max) return s;
  return s.slice(0, max - 1) + "…";
}

function formatRelativeUtc(isoUtc) {
  if (!isoUtc) return "—";
  const ts = Date.parse(isoUtc);
  if (!Number.isFinite(ts)) return String(isoUtc);
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return `${diffSec}с назад`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}м назад`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}ч назад`;
  const diffDay = Math.floor(diffHr / 24);
  return `${diffDay}д назад`;
}

function mainMenuKeyboard() {
  return {
    inline_keyboard: [
      [
        { text: "📊 Статистика", callback_data: "cmd:stats" },
        { text: "🟢 Активные юзеры", callback_data: "cmd:users" },
      ],
      [
        { text: "🐞 Логи багов", callback_data: "cmd:errors" },
        { text: "📩 Жалобы и идеи", callback_data: "cmd:feedback" },
      ],
      [
        { text: "📈 Версии и ОС", callback_data: "cmd:platforms" },
        { text: "🔔 Алерты", callback_data: "cmd:alerts" },
      ],
    ],
  };
}

function userFeedbackKeyboard() {
  return {
    inline_keyboard: [
      [{ text: "🐞 Сообщить о баге / жалобе", callback_data: "fb:bug" }],
      [{ text: "💡 Предложить идею / рекомендацию", callback_data: "fb:idea" }],
      [{ text: "💬 Другое обращение", callback_data: "fb:other" }],
    ],
  };
}

async function ensureBotTables(env) {
  await env.DB.prepare(
    `CREATE TABLE IF NOT EXISTS tg_admin_chats (
      chat_id TEXT PRIMARY KEY,
      username TEXT NOT NULL,
      alerts_enabled INTEGER NOT NULL DEFAULT 1,
      updated_at_utc TEXT NOT NULL
    )`
  ).run();

  await env.DB.prepare(
    `CREATE TABLE IF NOT EXISTS tg_user_feedback (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      tg_user_id TEXT NOT NULL,
      tg_username TEXT,
      tg_name TEXT,
      category TEXT NOT NULL DEFAULT 'other',
      message TEXT NOT NULL,
      status TEXT NOT NULL DEFAULT 'open',
      admin_reply TEXT,
      created_at_utc TEXT NOT NULL
    )`
  ).run();

  await env.DB.prepare(
    `CREATE TABLE IF NOT EXISTS tg_user_states (
      tg_user_id TEXT PRIMARY KEY,
      pending_action TEXT NOT NULL,
      updated_at_utc TEXT NOT NULL
    )`
  ).run();
}

async function upsertAdminChat(env, chatId, username, toggleAlerts = false) {
  await ensureBotTables(env);
  const now = new Date().toISOString();
  const existing = await env.DB.prepare(
    `SELECT alerts_enabled FROM tg_admin_chats WHERE chat_id = ?`
  )
    .bind(String(chatId))
    .first();

  let alertsEnabled = existing ? Number(existing.alerts_enabled) === 1 : true;
  if (toggleAlerts) {
    alertsEnabled = !alertsEnabled;
  }

  await env.DB.prepare(
    `INSERT INTO tg_admin_chats (chat_id, username, alerts_enabled, updated_at_utc)
     VALUES (?, ?, ?, ?)
     ON CONFLICT(chat_id) DO UPDATE SET
       username = excluded.username,
       alerts_enabled = excluded.alerts_enabled,
       updated_at_utc = excluded.updated_at_utc`
  )
    .bind(String(chatId), String(username || "marviggs"), alertsEnabled ? 1 : 0, now)
    .run();

  return alertsEnabled;
}

async function setUserPendingAction(env, tgUserId, action) {
  await ensureBotTables(env);
  if (!action) {
    await env.DB.prepare(`DELETE FROM tg_user_states WHERE tg_user_id = ?`)
      .bind(String(tgUserId))
      .run();
    return;
  }
  await env.DB.prepare(
    `INSERT INTO tg_user_states (tg_user_id, pending_action, updated_at_utc)
     VALUES (?, ?, ?)
     ON CONFLICT(tg_user_id) DO UPDATE SET
       pending_action = excluded.pending_action,
       updated_at_utc = excluded.updated_at_utc`
  )
    .bind(String(tgUserId), String(action), new Date().toISOString())
    .run();
}

async function getUserPendingAction(env, tgUserId) {
  await ensureBotTables(env);
  const row = await env.DB.prepare(
    `SELECT pending_action FROM tg_user_states WHERE tg_user_id = ?`
  )
    .bind(String(tgUserId))
    .first();
  return row?.pending_action || "";
}

async function buildStatsMessage(env) {
  await ensureBotTables(env);
  const now = Date.now();
  const onlineCutoff = new Date(now - 3 * 60 * 1000).toISOString();
  const dayCutoff = new Date(now - 24 * 60 * 60 * 1000).toISOString();

  const [totalUsersRow, onlineUsersRow, dayUsersRow, playingRow, totalErrorsRow, dayErrorsRow, openFeedbackRow] =
    await Promise.all([
      env.DB.prepare(`SELECT COUNT(*) AS cnt FROM users`).first(),
      env.DB.prepare(`SELECT COUNT(*) AS cnt FROM user_presence WHERE last_ping_at_utc >= ?`)
        .bind(onlineCutoff)
        .first(),
      env.DB.prepare(`SELECT COUNT(*) AS cnt FROM user_presence WHERE last_ping_at_utc >= ?`)
        .bind(dayCutoff)
        .first(),
      env.DB.prepare(
        `SELECT COUNT(*) AS cnt FROM user_game_activity WHERE updated_at_utc >= ? AND activity_kind IS NOT NULL AND activity_kind != ''`
      )
        .bind(onlineCutoff)
        .first(),
      env.DB.prepare(`SELECT COUNT(*) AS cnt FROM error_reports`).first(),
      env.DB.prepare(`SELECT COUNT(*) AS cnt FROM error_reports WHERE created_at_utc >= ?`)
        .bind(dayCutoff)
        .first(),
      env.DB.prepare(`SELECT COUNT(*) AS cnt FROM tg_user_feedback WHERE status = 'open'`).first(),
    ]);

  return [
    `<b>📊 Vesper Launcher — Сводка</b>`,
    ``,
    `👥 Всего аккаунтов: <b>${totalUsersRow?.cnt ?? 0}</b>`,
    `🟢 Онлайн сейчас (3 мин): <b>${onlineUsersRow?.cnt ?? 0}</b>`,
    `🎮 Сейчас в игре: <b>${playingRow?.cnt ?? 0}</b>`,
    `🕒 Активны за 24ч: <b>${dayUsersRow?.cnt ?? 0}</b>`,
    ``,
    `🐞 Всего баг-репортов: <b>${totalErrorsRow?.cnt ?? 0}</b>`,
    `⚠️ Ошибок за 24ч: <b>${dayErrorsRow?.cnt ?? 0}</b>`,
    `📩 Открытых жалоб/идей: <b>${openFeedbackRow?.cnt ?? 0}</b>`,
  ].join("\n");
}

async function buildActiveUsersMessage(env) {
  const onlineCutoff = Date.now() - 3 * 60 * 1000;
  const { results } = await env.DB.prepare(
    `SELECT u.username,
            p.last_ping_at_utc,
            g.activity_kind,
            g.activity_name,
            g.version_id,
            g.updated_at_utc AS game_updated_at
       FROM users u
       LEFT JOIN user_presence p ON p.user_id = u.id
       LEFT JOIN user_game_activity g ON g.user_id = u.id
      ORDER BY COALESCE(p.last_ping_at_utc, u.updated_at_utc) DESC
      LIMIT 20`
  ).all();

  if (!results || results.length === 0) {
    return `<b>🟢 Активные пользователи</b>\n\nПока нет зарегистрированных пользователей.`;
  }

  const lines = [`<b>🟢 Пользователи Vesper (топ 20 по активности)</b>`, ``];
  for (const row of results) {
    const pingTs = row.last_ping_at_utc ? Date.parse(row.last_ping_at_utc) : 0;
    const isOnline = pingTs >= onlineCutoff;
    const gameTs = row.game_updated_at ? Date.parse(row.game_updated_at) : 0;
    const isPlaying = gameTs >= onlineCutoff && row.activity_kind;

    let badge = "⚪";
    if (isPlaying) badge = "🎮";
    else if (isOnline) badge = "🟢";

    const when = row.last_ping_at_utc ? formatRelativeUtc(row.last_ping_at_utc) : "не входил";
    const gameInfo = isPlaying
      ? ` — <i>${escHtml(row.activity_name || row.version_id || row.activity_kind)}</i>`
      : "";
    lines.push(`${badge} <b>${escHtml(row.username)}</b> (${when})${gameInfo}`);
  }
  return lines.join("\n");
}

async function buildErrorsListMessage(env) {
  const { results } = await env.DB.prepare(
    `SELECT id, report_id, created_at_utc, app_version, os, arch, username, source, severity, message
       FROM error_reports
      ORDER BY id DESC
      LIMIT 8`
  ).all();

  if (!results || results.length === 0) {
    return {
      text: `<b>🐞 Логи багов</b>\n\nОшибок пока не зафиксировано.`,
      reply_markup: mainMenuKeyboard(),
    };
  }

  const lines = [`<b>🐞 Последние баг-репорты</b>`, ``];
  const detailButtons = [];

  for (const r of results) {
    const icon = r.severity === "error" || r.severity === "fatal" ? "🔴" : "🟡";
    const user = r.username ? `@${escHtml(r.username)}` : "guest";
    lines.push(
      `${icon} <b>#${r.id}</b> [${escHtml(r.app_version)} · ${escHtml(r.os)}] ${user} · ${formatRelativeUtc(r.created_at_utc)}\n` +
        `<code>${escHtml(r.source)}</code>: ${escHtml(trunc(r.message, 110))}`
    );
    detailButtons.push({ text: `🔍 #${r.id}`, callback_data: `err:${r.id}` });
  }

  const rows = [];
  for (let i = 0; i < detailButtons.length; i += 4) {
    rows.push(detailButtons.slice(i, i + 4));
  }
  rows.push([{ text: "⬅️ Меню", callback_data: "cmd:menu" }]);

  return {
    text: lines.join("\n\n"),
    reply_markup: { inline_keyboard: rows },
  };
}

async function buildErrorDetailMessage(env, id) {
  const row = await env.DB.prepare(
    `SELECT * FROM error_reports WHERE id = ?`
  )
    .bind(Number(id))
    .first();

  if (!row) {
    return `❌ Отчёт #${escHtml(id)} не найден.`;
  }

  let crumbs = [];
  let ctx = {};
  try {
    crumbs = row.breadcrumbs_json ? JSON.parse(row.breadcrumbs_json) : [];
  } catch {
    crumbs = [];
  }
  try {
    ctx = row.context_json ? JSON.parse(row.context_json) : {};
  } catch {
    ctx = {};
  }

  const crumbLines = crumbs
    .slice(-5)
    .map((c) => `• [${escHtml(c.section || "-")}] ${escHtml(c.action || "")} ${escHtml(c.detail || "")}`)
    .join("\n");

  const ctxText = Object.keys(ctx).length > 0 ? `\n\n<b>Context:</b>\n<pre>${escHtml(trunc(JSON.stringify(ctx, null, 2), 600))}</pre>` : "";
  const stackText = row.stack ? `\n\n<b>Stack:</b>\n<pre>${escHtml(trunc(row.stack, 700))}</pre>` : "";

  return [
    `<b>🔍 Баг-репорт #${row.id}</b> (<code>${escHtml(row.report_id)}</code>)`,
    `🕒 ${escHtml(row.created_at_utc)} (${formatRelativeUtc(row.created_at_utc)})`,
    `📦 Версия: <b>${escHtml(row.app_version)}</b> | ОС: <b>${escHtml(row.os)}/${escHtml(row.arch)}</b>`,
    `👤 Игрок: <b>${escHtml(row.username || "guest")}</b> | Раздел: <code>${escHtml(row.section || "-")}</code>`,
    `⚙️ Источник: <code>${escHtml(row.source)}</code> (${escHtml(row.severity)})`,
    row.action ? `🎬 Действие: ${escHtml(row.action)}` : "",
    ``,
    `<b>Сообщение:</b>\n<pre>${escHtml(trunc(row.message, 800))}</pre>`,
    crumbLines ? `\n<b>Последние шаги:</b>\n${crumbLines}` : "",
    ctxText,
    stackText,
  ]
    .filter(Boolean)
    .join("\n");
}

function feedbackCategoryLabel(cat) {
  if (cat === "bug") return "🐞 Баг / жалоба";
  if (cat === "idea") return "💡 Идея / рекомендация";
  return "💬 Обращение";
}

async function buildFeedbackListMessage(env) {
  await ensureBotTables(env);
  const { results } = await env.DB.prepare(
    `SELECT id, tg_user_id, tg_username, tg_name, category, message, status, created_at_utc
       FROM tg_user_feedback
      ORDER BY id DESC
      LIMIT 8`
  ).all();

  if (!results || results.length === 0) {
    return {
      text: `<b>📩 Жалобы и рекомендации</b>\n\nПока обращений от пользователей нет.`,
      reply_markup: mainMenuKeyboard(),
    };
  }

  const lines = [`<b>📩 Последние жалобы и идеи</b>`, ``];
  const replyButtons = [];
  for (const f of results) {
    const sender = f.tg_username ? `@${escHtml(f.tg_username)}` : escHtml(f.tg_name || f.tg_user_id);
    const statusIcon = f.status === "replied" ? "✅" : "🆕";
    lines.push(
      `${statusIcon} <b>#${f.id}</b> [${feedbackCategoryLabel(f.category)}] от ${sender} · ${formatRelativeUtc(f.created_at_utc)}\n` +
        `${escHtml(trunc(f.message, 150))}`
    );
    replyButtons.push({ text: `💬 #${f.id}`, callback_data: `reply:${f.id}` });
  }

  const rows = [];
  for (let i = 0; i < replyButtons.length; i += 4) {
    rows.push(replyButtons.slice(i, i + 4));
  }
  rows.push([{ text: "⬅️ Меню", callback_data: "cmd:menu" }]);

  return {
    text: lines.join("\n\n"),
    reply_markup: { inline_keyboard: rows },
  };
}

async function buildPlatformsMessage(env) {
  const [byVer, byOs] = await Promise.all([
    env.DB.prepare(
      `SELECT app_version, COUNT(*) AS cnt FROM error_reports GROUP BY app_version ORDER BY cnt DESC LIMIT 10`
    ).all(),
    env.DB.prepare(
      `SELECT os, arch, COUNT(*) AS cnt FROM error_reports GROUP BY os, arch ORDER BY cnt DESC LIMIT 10`
    ).all(),
  ]);

  const verLines = (byVer.results || []).map((r) => `• <b>${escHtml(r.app_version)}</b>: ${r.cnt}`).join("\n") || "нет данных";
  const osLines = (byOs.results || []).map((r) => `• <b>${escHtml(r.os)}/${escHtml(r.arch)}</b>: ${r.cnt}`).join("\n") || "нет данных";

  return `<b>📈 Версии и ОС (по телеметрии)</b>\n\n<b>Версии:</b>\n${verLines}\n\n<b>Платформы:</b>\n${osLines}`;
}

async function telegramApi(token, method, payload) {
  const resp = await fetch(`https://api.telegram.org/bot${token}/${method}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  return resp.json();
}

async function sendMessage(env, chatId, text, replyMarkup = mainMenuKeyboard()) {
  if (!env.TELEGRAM_BOT_TOKEN) return;
  await telegramApi(env.TELEGRAM_BOT_TOKEN, "sendMessage", {
    chat_id: chatId,
    text,
    parse_mode: "HTML",
    disable_web_page_preview: true,
    reply_markup: replyMarkup,
  });
}

async function handlePublicFeedbackFlow(update, env, from, chatId) {
  const tgUserId = String(from?.id || chatId);
  const tgUsername = from?.username || "";
  const tgName = [from?.first_name, from?.last_name].filter(Boolean).join(" ").trim() || "Игрок";

  if (update.callback_query) {
    const cq = update.callback_query;
    if (env.TELEGRAM_BOT_TOKEN) {
      await telegramApi(env.TELEGRAM_BOT_TOKEN, "answerCallbackQuery", { callback_query_id: cq.id });
    }
    const data = String(cq.data || "");
    if (data === "fb:bug" || data === "fb:idea" || data === "fb:other") {
      const cat = data.slice(3);
      await setUserPendingAction(env, tgUserId, `fb:${cat}`);
      const prompt =
        cat === "bug"
          ? "🐞 Опиши баг или жалобу одним сообщением (желательно укажи версию Minecraft и что именно произошло):"
          : cat === "idea"
            ? "💡 Напиши свою идею или рекомендацию по улучшению Vesper Launcher:"
            : "💬 Напиши своё обращение одним сообщением:";
      await sendMessage(env, chatId, prompt, { remove_keyboard: true });
    }
    return { ok: true, authorized: false, feedbackHandled: true };
  }

  const rawText = String(update?.message?.text || update?.message?.caption || "").trim();
  if (!rawText || rawText === "/start" || rawText === "/help" || rawText === "/menu") {
    await setUserPendingAction(env, tgUserId, "");
    await sendMessage(
      env,
      chatId,
      `<b>👋 Привет! Это поддержка Vesper Launcher.</b>\n\nЗдесь ты можешь сообщить о баге, оставить жалобу или предложить идею. Выбери тему:`,
      userFeedbackKeyboard()
    );
    return { ok: true, authorized: false, feedbackHandled: true };
  }

  // Block admin-only commands for non-admins
  const firstWord = rawText.split(/\s+/)[0].toLowerCase().split("@")[0];
  if (["/stats", "/users", "/errors", "/platforms", "/alerts", "/feedback"].includes(firstWord) || firstWord.startsWith("/err_")) {
    await sendMessage(
      env,
      chatId,
      "⛔ Эта команда доступна только администратору.\nТы можешь оставить жалобу или рекомендацию через кнопки ниже:",
      userFeedbackKeyboard()
    );
    return { ok: true, authorized: false, feedbackHandled: true };
  }

  await ensureBotTables(env);

  // Simple anti-spam check (15 sec cooldown)
  const lastMsg = await env.DB.prepare(
    `SELECT created_at_utc FROM tg_user_feedback WHERE tg_user_id = ? ORDER BY id DESC LIMIT 1`
  )
    .bind(tgUserId)
    .first();
  if (lastMsg?.created_at_utc && Date.now() - Date.parse(lastMsg.created_at_utc) < 15000) {
    await sendMessage(env, chatId, "⏳ Подожди немного перед отправкой следующего сообщения.", userFeedbackKeyboard());
    return { ok: true, authorized: false, feedbackHandled: true };
  }

  const pending = await getUserPendingAction(env, tgUserId);
  let category = "other";
  if (pending.startsWith("fb:")) {
    category = pending.slice(3);
  } else if (rawText.toLowerCase().includes("баг") || rawText.toLowerCase().includes("ошиб")) {
    category = "bug";
  }

  const now = new Date().toISOString();
  const ins = await env.DB.prepare(
    `INSERT INTO tg_user_feedback (tg_user_id, tg_username, tg_name, category, message, status, created_at_utc)
     VALUES (?, ?, ?, ?, ?, 'open', ?)`
  )
    .bind(tgUserId, tgUsername || null, tgName, category, rawText.slice(0, 2000), now)
    .run();

  await setUserPendingAction(env, tgUserId, "");
  const fbId = ins?.meta?.last_row_id || "";

  await sendMessage(
    env,
    chatId,
    `✅ Спасибо! Твоё сообщение <b>#${fbId}</b> (${feedbackCategoryLabel(category)}) отправлено разработчику.`,
    userFeedbackKeyboard()
  );

  // Forward immediately to @Marviggs
  if (env.TELEGRAM_BOT_TOKEN) {
    const { results: admins } = await env.DB.prepare(
      `SELECT chat_id FROM tg_admin_chats`
    ).all();
    const senderLabel = tgUsername ? `@${escHtml(tgUsername)}` : `${escHtml(tgName)} (id:${escHtml(tgUserId)})`;
    const adminText = [
      `📩 <b>Новое обращение #${fbId}</b>`,
      `🏷 ${feedbackCategoryLabel(category)}`,
      `👤 От: ${senderLabel}`,
      ``,
      `<pre>${escHtml(trunc(rawText, 1200))}</pre>`,
    ].join("\n");
    for (const a of admins || []) {
      await sendMessage(env, a.chat_id, adminText, {
        inline_keyboard: [[{ text: `💬 Ответить #${fbId}`, callback_data: `reply:${fbId}` }]],
      });
    }
  }

  return { ok: true, authorized: false, feedbackHandled: true };
}

async function handleAdminReply(env, adminChatId, fbId, replyText) {
  await ensureBotTables(env);
  const row = await env.DB.prepare(
    `SELECT id, tg_user_id, tg_username, message FROM tg_user_feedback WHERE id = ?`
  )
    .bind(Number(fbId))
    .first();
  if (!row) {
    await sendMessage(env, adminChatId, `❌ Обращение #${escHtml(fbId)} не найдено.`);
    return;
  }
  await env.DB.prepare(
    `UPDATE tg_user_feedback SET status = 'replied', admin_reply = ? WHERE id = ?`
  )
    .bind(replyText, Number(fbId))
    .run();

  if (env.TELEGRAM_BOT_TOKEN && row.tg_user_id) {
    await sendMessage(
      env,
      row.tg_user_id,
      `💬 <b>Ответ разработчика по обращению #${row.id}:</b>\n\n${escHtml(replyText)}`,
      userFeedbackKeyboard()
    );
  }
  await sendMessage(env, adminChatId, `✅ Ответ по обращению <b>#${row.id}</b> отправлен пользователю.`);
}

async function handleCommand(env, chatId, username, rawText) {
  const trimmed = String(rawText || "").trim();
  const cmd = trimmed.split(/\s+/)[0].toLowerCase().split("@")[0];
  await upsertAdminChat(env, chatId, username, false);

  const pending = await getUserPendingAction(env, String(chatId));
  if (pending.startsWith("reply:") && !trimmed.startsWith("/")) {
    const fbId = pending.slice(6);
    await setUserPendingAction(env, String(chatId), "");
    await handleAdminReply(env, chatId, fbId, trimmed);
    return;
  }

  switch (cmd) {
    case "/start":
    case "/menu":
      await setUserPendingAction(env, String(chatId), "");
      await sendMessage(
        env,
        chatId,
        `<b>🛡 Vesper Telemetry & Admin Bot</b>\nАдмин: <b>@${escHtml(username)}</b> (обычные пользователи могут оставлять жалобы и идеи).\nВыбери раздел:`,
        mainMenuKeyboard()
      );
      break;
    case "/stats":
      await sendMessage(env, chatId, await buildStatsMessage(env));
      break;
    case "/users":
      await sendMessage(env, chatId, await buildActiveUsersMessage(env));
      break;
    case "/errors": {
      const msg = await buildErrorsListMessage(env);
      await sendMessage(env, chatId, msg.text, msg.reply_markup);
      break;
    }
    case "/feedback": {
      const msg = await buildFeedbackListMessage(env);
      await sendMessage(env, chatId, msg.text, msg.reply_markup);
      break;
    }
    case "/platforms":
      await sendMessage(env, chatId, await buildPlatformsMessage(env));
      break;
    case "/alerts": {
      const enabled = await upsertAdminChat(env, chatId, username, true);
      await sendMessage(
        env,
        chatId,
        enabled ? "🔔 Алерты о новых багах <b>включены</b>." : "🔕 Алерты о новых багах <b>выключены</b>."
      );
      break;
    }
    default:
      if (cmd.startsWith("/err_")) {
        const id = cmd.replace("/err_", "");
        await sendMessage(env, chatId, await buildErrorDetailMessage(env, id));
      } else {
        await sendMessage(
          env,
          chatId,
          "Доступные команды: /stats, /users, /errors, /feedback, /platforms, /alerts",
          mainMenuKeyboard()
        );
      }
  }
}

async function handleCallback(env, cq) {
  const chatId = cq.message?.chat?.id;
  const username = cq.from?.username || "marviggs";
  const data = String(cq.data || "");

  if (env.TELEGRAM_BOT_TOKEN) {
    await telegramApi(env.TELEGRAM_BOT_TOKEN, "answerCallbackQuery", { callback_query_id: cq.id });
  }
  if (!chatId) return;

  if (data === "cmd:menu") {
    await handleCommand(env, chatId, username, "/menu");
  } else if (data === "cmd:stats") {
    await sendMessage(env, chatId, await buildStatsMessage(env));
  } else if (data === "cmd:users") {
    await sendMessage(env, chatId, await buildActiveUsersMessage(env));
  } else if (data === "cmd:errors") {
    const msg = await buildErrorsListMessage(env);
    await sendMessage(env, chatId, msg.text, msg.reply_markup);
  } else if (data === "cmd:feedback") {
    const msg = await buildFeedbackListMessage(env);
    await sendMessage(env, chatId, msg.text, msg.reply_markup);
  } else if (data === "cmd:platforms") {
    await sendMessage(env, chatId, await buildPlatformsMessage(env));
  } else if (data === "cmd:alerts") {
    const enabled = await upsertAdminChat(env, chatId, username, true);
    await sendMessage(
      env,
      chatId,
      enabled ? "🔔 Алерты о новых багах <b>включены</b>." : "🔕 Алерты о новых багах <b>выключены</b>."
    );
  } else if (data.startsWith("err:")) {
    const id = data.slice(4);
    await sendMessage(env, chatId, await buildErrorDetailMessage(env, id));
  } else if (data.startsWith("reply:")) {
    const fbId = data.slice(6);
    await setUserPendingAction(env, String(chatId), `reply:${fbId}`);
    await sendMessage(
      env,
      chatId,
      `✏️ Напиши ответ для обращения <b>#${escHtml(fbId)}</b> следующим сообщением (или /menu для отмены):`,
      mainMenuKeyboard()
    );
  }
}

export async function handleTelegramUpdate(update, env) {
  const allowed = env.ALLOWED_TG_USERNAME || DEFAULT_ALLOWED_USERNAME;
  const from = update?.message?.from || update?.callback_query?.from;
  const chatId = update?.message?.chat?.id || update?.callback_query?.message?.chat?.id;

  if (!isAuthorizedTelegramUser(from, allowed)) {
    if (chatId) {
      return handlePublicFeedbackFlow(update, env, from, chatId);
    }
    return { ok: true, authorized: false };
  }

  if (update.callback_query) {
    await handleCallback(env, update.callback_query);
    return { ok: true, authorized: true };
  }
  if (update.message?.text && chatId) {
    await handleCommand(env, chatId, from.username, update.message.text);
    return { ok: true, authorized: true };
  }
  return { ok: true, authorized: true };
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (request.method === "GET" && url.pathname === "/health") {
      return new Response(JSON.stringify({ ok: true, service: "vesper-tg-bot" }), {
        headers: { "Content-Type": "application/json" },
      });
    }

    if (request.method === "POST" && url.pathname === "/webhook") {
      if (env.WEBHOOK_SECRET) {
        const hdr = request.headers.get("X-Telegram-Bot-Api-Secret-Token") || "";
        if (hdr !== env.WEBHOOK_SECRET) {
          return new Response("Forbidden", { status: 403 });
        }
      }
      const update = await request.json();
      await handleTelegramUpdate(update, env);
      return new Response("OK", { status: 200 });
    }

    return new Response("Not Found", { status: 404 });
  },
};
