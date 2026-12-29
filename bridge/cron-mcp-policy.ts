// Per-tool MCP grants for cron jobs. A server granted by tool is judged on the
// exact call shape; every other shape is refused. Whole-server grants fall
// through to the plain rules in index.ts, which this module does not change.
import type { PolicyDecision } from "./tool-policy-stage";

export type CronMCPToolGrants = ReadonlyMap<string, readonly string[]>;

export type ParsedToolGrants =
  | { ok: true; grants: CronMCPToolGrants | undefined }
  | { ok: false; reason: string };

const TOOL_NAME = /^[A-Za-z0-9_.-]+$/;
const CALL_FIELDS = new Set(["tool", "server", "args"]);
const DESCRIBE_FIELDS = new Set(["describe", "server"]);
const MALFORMED = "malformed MCP tool grant: refused for cron";

// parseCronMCPToolGrants validates the per-tool grant map. Absent means the job
// has no tool grants. Any other shape is refused, never read as a whole-server grant.
export function parseCronMCPToolGrants(raw: unknown, servers: readonly string[]): ParsedToolGrants {
  if (raw === undefined) return { ok: true, grants: undefined };
  if (!isPlainObject(raw) || Object.keys(raw).length === 0) return { ok: false, reason: MALFORMED };
  // A Map keeps names such as "__proto__" as their own keys.
  const entries = Object.entries(raw);
  const grants = new Map<string, string[]>();
  for (const [server, tools] of entries) {
    if (!servers.includes(server) || !isValidToolList(tools)) return { ok: false, reason: MALFORMED };
    grants.set(server, [...tools]);
  }
  // Every raw entry must survive parsing; a dropped server would fall back to plain rules.
  if (grants.size !== entries.length) return { ok: false, reason: MALFORMED };
  return { ok: true, grants };
}

// isValidToolList accepts a non-empty list of plain tool names: no wildcard,
// separator, whitespace or case folding.
function isValidToolList(value: unknown): value is string[] {
  return Array.isArray(value) && value.length > 0 && value.every((tool) => typeof tool === "string" && TOOL_NAME.test(tool));
}

// gateToolGrantedCall is the single entry point index.ts uses for cron MCP calls
// when the job carries tool grants. It returns undefined when the plain rules apply.
export function gateToolGrantedCall(
  input: Record<string, unknown>,
  rawTools: unknown,
  servers: readonly string[],
): PolicyDecision | undefined {
  const parsed = parseCronMCPToolGrants(rawTools, servers);
  if (!parsed.ok) return block(parsed.reason);
  if (parsed.grants === undefined) return undefined;
  return judgeToolGrantedCall(input, parsed.grants, servers);
}

// judgeToolGrantedCall decides a call that names a server granted by tool. It
// returns undefined when no tool-granted server is named, so the plain rules apply.
export function judgeToolGrantedCall(
  input: Record<string, unknown>,
  grants: CronMCPToolGrants,
  servers: readonly string[],
): PolicyDecision | undefined {
  const named = [input.server, input.connect, input.instructions].filter(
    (value): value is string => typeof value === "string",
  );
  if (!named.some((name) => grants.has(name))) return undefined;
  const server = typeof input.server === "string" ? input.server : "";
  if (!servers.includes(server) || !grants.has(server)) {
    return block("MCP calls naming a tool-granted server must name that server with server");
  }
  const tools = grants.get(server) ?? [];
  const keys = Object.keys(input);
  if (keys.includes("describe")) return judgeDescribe(input, keys, tools);
  return judgeCall(input, keys, server, tools);
}

// judgeCall allows one exact granted tool, by its raw name or <server>_<tool>.
// args is data for that tool, never a route to another one.
function judgeCall(input: Record<string, unknown>, keys: string[], server: string, tools: readonly string[]): PolicyDecision {
  const extra = keys.find((key) => !CALL_FIELDS.has(key));
  if (extra !== undefined) return block(`MCP field not allowed for a tool-granted server: ${extra}`);
  if (typeof input.tool !== "string") {
    return block("MCP call for a tool-granted server must name one tool with tool");
  }
  const tool = input.tool;
  // Only the raw granted name: the adapter resolves displayed names first, so a
  // prefixed name can reach another tool.
  if (!tools.includes(tool)) {
    return block("tool is not granted for this server; call the granted tool by its exact raw name");
  }
  if (input.args !== undefined && !isPlainObject(input.args)) {
    return block("MCP args for a tool-granted server must be a JSON object");
  }
  return { decision: "allow" };
}

// judgeDescribe allows describe only for an exact granted tool name. The
// server is already fixed by the caller, so describe cannot reach another one.
function judgeDescribe(input: Record<string, unknown>, keys: string[], tools: readonly string[]): PolicyDecision {
  if (!keys.every((key) => DESCRIBE_FIELDS.has(key))) {
    return block("describe for a tool-granted server takes only describe and server");
  }
  if (typeof input.describe !== "string" || !tools.includes(input.describe)) {
    return block("describe is allowed only for a granted tool name");
  }
  return { decision: "allow" };
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function block(reason: string): PolicyDecision {
  return { decision: "block", reason };
}
