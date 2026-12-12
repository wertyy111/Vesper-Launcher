import test from "node:test";
import assert from "node:assert/strict";
import { isAuthorizedTelegramUser, handleTelegramUpdate } from "../src/index.js";

test("isAuthorizedTelegramUser allows only @Marviggs (case-insensitive)", () => {
  assert.equal(isAuthorizedTelegramUser({ username: "Marviggs" }), true);
  assert.equal(isAuthorizedTelegramUser({ username: "marviggs" }), true);
  assert.equal(isAuthorizedTelegramUser({ username: "@Marviggs" }), true);
  assert.equal(isAuthorizedTelegramUser({ username: "other_user" }), false);
  assert.equal(isAuthorizedTelegramUser({}), false);
  assert.equal(isAuthorizedTelegramUser(null), false);
});

test("handleTelegramUpdate blocks admin commands for regular users without querying admin tables", async () => {
  let queriedTables = [];
  const env = {
    ALLOWED_TG_USERNAME: "marviggs",
    DB: {
      prepare(sql) {
        queriedTables.push(sql);
        return {
          bind() { return this; },
          async first() { return null; },
          async all() { return { results: [] }; },
          async run() { return { meta: { last_row_id: 1 } }; },
        };
      },
    },
  };
  const res = await handleTelegramUpdate(
    { message: { chat: { id: 123 }, from: { id: 123, username: "player1" }, text: "/stats" } },
    env
  );
  assert.equal(res.authorized, false);
  assert.equal(res.feedbackHandled, true);
  assert.equal(queriedTables.some((s) => s.includes("users") || s.includes("error_reports")), false);
});

test("handleTelegramUpdate saves regular user feedback to tg_user_feedback", async () => {
  let inserted = null;
  const env = {
    ALLOWED_TG_USERNAME: "marviggs",
    DB: {
      prepare(sql) {
        return {
          bind(...args) {
            if (sql.includes("INSERT INTO tg_user_feedback")) {
              inserted = args;
            }
            return this;
          },
          async first() { return null; },
          async all() { return { results: [] }; },
          async run() { return { meta: { last_row_id: 42 } }; },
        };
      },
    },
  };
  const res = await handleTelegramUpdate(
    { message: { chat: { id: 555 }, from: { id: 555, username: "player2", first_name: "Alex" }, text: "Нашел баг при входе" } },
    env
  );
  assert.equal(res.authorized, false);
  assert.equal(res.feedbackHandled, true);
  assert.ok(inserted);
  assert.equal(inserted[0], "555");
  assert.equal(inserted[3], "bug");
  assert.equal(inserted[4], "Нашел баг при входе");
});
