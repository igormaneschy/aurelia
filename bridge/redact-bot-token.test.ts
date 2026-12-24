import { describe, it } from "node:test";
import assert from "node:assert";
import { redactSDKError } from "./index.ts";

// Telegram bot tokens are built at run time so secret scanners do not flag the source.
const TOKEN = "123456789:" + "G".repeat(35);

describe("redactSDKError removes Telegram bot tokens", () => {
  it("removes a token inside a Bot API URL", () => {
    const out = redactSDKError('Get "https://api.telegram.org/bot' + TOKEN + '/getMe": EOF');
    assert.ok(!out.includes(TOKEN));
    assert.ok(out.includes("[TELEGRAM_TOKEN_REDACTED]"));
  });

  it("removes a bare bot<id>:<secret> token", () => {
    const out = redactSDKError("request bot" + TOKEN + " rejected");
    assert.ok(!out.includes(TOKEN));
  });

  it("keeps timestamps, chat ids and host:port", () => {
    const text = "2026-12-23T00:04:41Z chat=-5516916555 listening on 127.0.0.1:8123";
    assert.equal(redactSDKError(text), text);
  });

  it("removes a percent-encoded colon token", () => {
    const out = redactSDKError("https://api.telegram.org/bot" + TOKEN.replace(":", "%3A") + "/getMe");
    assert.ok(!out.includes("GGGG"));
  });
});
