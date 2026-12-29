import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { evaluateToolPolicy, SecurityContext, translateAllowedTools } from "./index.ts";
import { judgeToolGrantedCall, parseCronMCPToolGrants } from "./cron-mcp-policy.ts";

// Fixture: google is granted two tools only; vault is granted as a whole server.
const servers = ["google", "vault"];
const grants = { google: ["calendar_list_events", "calendar_get_event"] };

// judge runs the full policy, as production does: a call that names no granted
// server falls through to the plain rules, which block it.
function judge(input: Record<string, unknown>) {
  return evaluateToolPolicy("mcp", input, cronCtx({ allowed_mcp_tools: grants })).decision;
}

function cronCtx(extra: Record<string, unknown>): SecurityContext {
  return { enabled: true, mode: "enforce", profile: "read-only", request_source: "cron", allowed_mcp_servers: servers, ...extra } as SecurityContext;
}

describe("tool-granted MCP calls: allowed exact forms", () => {
  const allowed: [string, Record<string, unknown>][] = [
    ["the granted raw name", { server: "google", tool: "calendar_list_events" }],
    ["granted args as an object", { server: "google", tool: "calendar_list_events", args: { calendarId: "primary" } }],
    // args are data for the granted tool; a nested tool key does not route the call.
    ["a nested tool key inside args", { server: "google", tool: "calendar_list_events", args: { tool: "calendar_create_event" } }],
    ["describe of the granted name with its server", { server: "google", describe: "calendar_list_events" }],
  ];
  for (const [name, input] of allowed) {
    it(`allows ${name}`, () => assert.equal(judge(input), "allow"));
  }
});

describe("tool-granted MCP calls: bypass attempts are blocked", () => {
  const blocked: [string, Record<string, unknown>][] = [
    ["another tool of the granted server", { server: "google", tool: "calendar_create_event" }],
    ["the prefixed name of another tool", { server: "google", tool: "google_calendar_create_event" }],
    ["a prefixed name with a suffix", { server: "google", tool: "google_calendar_list_events_extra" }],
    ["the prefixed name <server>_<tool> (display names win in the adapter)", { server: "google", tool: "google_calendar_list_events" }],
    ["another prefix for the granted tool", { server: "google", tool: "leitura_calendar_list_events" }],
    ["changed case of the granted name", { server: "google", tool: "Calendar_List_Events" }],
    ["trailing space in the tool name", { server: "google", tool: "calendar_list_events " }],
    ["leading space in the tool name", { server: "google", tool: " calendar_list_events" }],
    ["hyphen instead of underscore", { server: "google", tool: "calendar-list-events" }],
    ["tool as an array", { server: "google", tool: ["calendar_list_events"] }],
    ["args as a JSON string", { server: "google", tool: "calendar_list_events", args: '{"tool":"calendar_create_event"}' }],
    ["action of the gateway", { server: "google", tool: "calendar_list_events", action: "install" }],
    ["connect to another server", { server: "google", tool: "calendar_list_events", connect: "vault" }],
    ["cancelTask", { server: "google", tool: "calendar_list_events", cancelTask: "x" }],
    ["extract", { server: "google", tool: "calendar_list_events", extract: "x" }],
    ["search by name", { server: "google", search: "calendar" }],
    ["instructions", { server: "google", instructions: "x" }],
    ["url", { server: "google", tool: "calendar_list_events", url: "https://example.invalid" }],
    ["an unknown field", { server: "google", tool: "calendar_list_events", bogus: 1 }],
    ["describe of another tool", { server: "google", describe: "calendar_create_event" }],
    ["describe with a tool key", { server: "google", describe: "calendar_list_events", tool: "calendar_create_event" }],
    ["describe without server", { describe: "calendar_list_events" }],
    ["a call without server", { tool: "calendar_list_events" }],
    ["connect alone naming the granted server", { connect: "google" }],
    ["plain server naming the granted server in connect", { server: "vault", connect: "google" }],
    ["a granted server with a changed case", { server: "Google", tool: "calendar_list_events" }],
  ];
  for (const [name, input] of blocked) {
    it(`blocks ${name}`, () => assert.equal(judge(input), "block"));
  }
});

describe("whole-server grants keep the plain rules", () => {
  it("leaves a call to a whole-server grant to the plain path", () => {
    assert.equal(judgeToolGrantedCall({ server: "vault", tool: "anything" }, new Map([["google", ["calendar_list_events"]]]), servers), undefined);
  });
  it("allows any tool of a whole-server grant through evaluateToolPolicy", () => {
    const decision = evaluateToolPolicy("mcp", { server: "vault", tool: "calendar_create_event" }, cronCtx({}));
    assert.equal(decision.decision, "allow");
  });
});

describe("malformed tool grants are refused, never read as a whole-server grant", () => {
  const malformed: [string, unknown][] = [
    ["a string", "calendar_list_events"],
    ["null", null],
    ["a list of names", ["google/calendar_list_events"]],
    ["a non-array tool list", { google: "calendar_list_events" }],
    ["an empty tool list", { google: [] }],
    ["a wildcard tool", { google: ["*"] }],
    ["a slash inside a tool", { google: ["calendar/list"] }],
    ["a non-string tool", { google: [1] }],
    ["a server not granted", { notes: ["x"] }],
  ];
  for (const [name, raw] of malformed) {
    it(`refuses ${name}`, () => {
      assert.equal(parseCronMCPToolGrants(raw, servers).ok, false);
      const decision = evaluateToolPolicy("mcp", { server: "google", tool: "calendar_list_events" }, cronCtx({ allowed_mcp_tools: raw }));
      assert.equal(decision.decision, "block");
    });
  }
});

describe("other tool routes stay closed for cron", () => {
  it("blocks direct MCP tool names", () => {
    const decision = evaluateToolPolicy("mcp__google_calendar_list_events", {}, cronCtx({ allowed_mcp_tools: grants }));
    assert.equal(decision.decision, "block");
  });
  it("final tool list of a tool-granted job is only mcp", () => {
    assert.deepEqual(
      translateAllowedTools(["mcp"], ["code_search", "fetch_content", "get_search_content", "mcpScript"]),
      ["mcp"],
    );
  });
});

describe("tool-granted call details", () => {
  it("tells the model to use the exact raw name when given the prefixed form", () => {
    const decision = evaluateToolPolicy("mcp", { server: "google", tool: "google_calendar_list_events" }, cronCtx({ allowed_mcp_tools: grants }));
    assert.equal(decision.decision, "block");
    assert.match(decision.reason ?? "", /exact raw name/);
  });
  it("blocks a null args value", () => assert.equal(judge({ server: "google", tool: "calendar_list_events", args: null }), "block"));
  it("blocks server given as an array", () => assert.equal(judge({ server: ["google"], tool: "calendar_list_events" }), "block"));
  it("blocks a non-string connect on a tool-granted server", () => assert.equal(judge({ server: "google", tool: "calendar_list_events", connect: 5 }), "block"));
});

describe("reserved object-prototype names are granted only as their own keys", () => {
  const raw = JSON.parse('{"__proto__":["calendar_list_events"],"constructor":["calendar_get_event"],"toString":["x_tool"]}');
  const ctx = cronCtx({ allowed_mcp_servers: ["__proto__", "constructor", "toString"], allowed_mcp_tools: raw });
  it("allows the granted tool on __proto__", () =>
    assert.equal(evaluateToolPolicy("mcp", { server: "__proto__", tool: "calendar_list_events" }, ctx).decision, "allow"));
  it("blocks another tool on __proto__", () =>
    assert.equal(evaluateToolPolicy("mcp", { server: "__proto__", tool: "calendar_create_event" }, ctx).decision, "block"));
  it("blocks an ungranted tool on constructor", () =>
    assert.equal(evaluateToolPolicy("mcp", { server: "constructor", tool: "calendar_list_events" }, ctx).decision, "block"));
  it("blocks an ungranted tool on toString", () =>
    assert.equal(evaluateToolPolicy("mcp", { server: "toString", tool: "calendar_list_events" }, ctx).decision, "block"));
});
