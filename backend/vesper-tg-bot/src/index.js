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
        { text: "📈 Версии и ОС", callback_data: "cmd:platforms" },
      ],
      [{ text: "🔔 Алерты багов (вкл/выкл)", callback_data: "cmd:alerts" }],
    ],
  };
}

async function ensureBotTable(env) {
  await env.DB.prepare(
    `CREATE TABLE IF NOT EXISTS tg_admin_chats (
      chat_id TEXT PRIMARY KEY,
      username TEXT NOT NULL,
      alerts_enabled INTEGER NOT NULL DEFAULT 1,
      updated_at_utc TEXT NOT NULL
    )`
  ).run();
}

async function upsertAdminChat(env, chatId, username, toggleAlerts = false) {
  await ensureBotTable(env);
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

async function buildStatsMessage(env) {
  const now = Date.now();
  const onlineCutoff = new Date(now - 3 * 60 * 1000).toISOString();
  const dayCutoff = new Date(now - 24 * 60 * 60 * 1000).toISOString();

  const [totalUsersRow, onlineUsersRow, dayUsersRow, playingRow, totalErrorsRow, dayErrorsRow] =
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

async function handleCommand(env, chatId, username, rawText) {
  const cmd = String(rawText || "").trim().split(/\s+/)[0].toLowerCase().split("@")[0];
  await upsertAdminChat(env, chatId, username, false);

  switch (cmd) {
    case "/start":
    case "/menu":
      await sendMessage(
        env,
        chatId,
        `<b>🛡 Vesper Telemetry & Admin Bot</b>\nДоступ открыт только для <b>@${escHtml(username)}</b>.\nВыбери раздел:`,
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
          "Доступные команды: /stats, /users, /errors, /platforms, /alerts",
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
  }
}

export async function handleTelegramUpdate(update, env) {
  const allowed = env.ALLOWED_TG_USERNAME || DEFAULT_ALLOWED_USERNAME;
  const from = update?.message?.from || update?.callback_query?.from;
  const chatId = update?.message?.chat?.id || update?.callback_query?.message?.chat?.id;

  if (!isAuthorizedTelegramUser(from, allowed)) {
    if (chatId && env.TELEGRAM_BOT_TOKEN) {
      await telegramApi(env.TELEGRAM_BOT_TOKEN, "sendMessage", {
        chat_id: chatId,
        text: "⛔ Доступ запрещён.",
      });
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
