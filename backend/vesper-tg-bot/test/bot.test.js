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

test("handleTelegramUpdate blocks unauthorized users without querying DB", async () => {
  let dbCalled = false;
  const env = {
    ALLOWED_TG_USERNAME: "marviggs",
    DB: {
      prepare() {
        dbCalled = true;
        throw new Error("DB should not be queried for unauthorized users");
      },
    },
  };
  const res = await handleTelegramUpdate(
    { message: { chat: { id: 123 }, from: { username: "intruder" }, text: "/stats" } },
    env
  );
  assert.equal(res.authorized, false);
  assert.equal(dbCalled, false);
});
