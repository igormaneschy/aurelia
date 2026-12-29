import { createRequire as __piCreateRequire } from 'module';const require = __piCreateRequire(import.meta.url);
var __freeze = Object.freeze;
var __defProp = Object.defineProperty;
var __template = (cooked, raw) => __freeze(__defProp(cooked, "raw", { value: __freeze(raw || cooked.slice()) }));

// pi-agent-paths.ts
import * as nodeFs from "node:fs";
import * as nodeOs from "node:os";
import { isAbsolute, relative, resolve, sep } from "node:path";
var READABLE_SUBTREES = ["skills", "context", "prompts"];
var READABLE_FILES = ["AGENTS.md"];
var PACKAGE_SKILLS = /^(@[^/]+\/)?[^/]+\/skills(\/|$)/;
var realpaths = /* @__PURE__ */ new Map();
function canonical(path) {
  const known = realpaths.get(path);
  if (known !== void 0) return known;
  try {
    const resolved = nodeFs.realpathSync(path);
    realpaths.set(path, resolved);
    return resolved;
  } catch {
    return path;
  }
}
function topOf(rel) {
  return rel.split(sep)[0];
}
function agentFolders() {
  const home = nodeOs.homedir();
  const pi = process.env.PI_CODING_AGENT_DIR || "".concat(home, "/.pi/agent");
  const aurelia = process.env.AURELIA_HOME?.trim() || "".concat(home, "/.aurelia");
  return [resolve(pi), resolve("".concat(aurelia, "/pi-agent"))].flatMap((folder) => [folder, canonical(folder)]);
}
function readableAreas(cwd) {
  const areas = [];
  for (const agent of agentFolders()) {
    areas.push({ root: agent, accepts: (rel) => READABLE_SUBTREES.includes(topOf(rel)) || READABLE_FILES.includes(rel) });
    areas.push({ root: "".concat(agent, "/npm/node_modules"), accepts: (rel) => PACKAGE_SKILLS.test(rel) });
  }
  const project = resolve("".concat(cwd, "/.pi"));
  areas.push({ root: project, accepts: (rel) => topOf(rel) === "skills" });
  areas.push({ root: canonical(project), accepts: (rel) => topOf(rel) === "skills" });
  return areas;
}
function isInside(rel) {
  return rel !== "" && rel !== ".." && !rel.startsWith("..".concat(sep)) && !isAbsolute(rel);
}
function piReadableRelative(path, cwd) {
  const abs = resolve(path);
  for (const area of readableAreas(cwd)) {
    const rel = relative(area.root, abs);
    if (isInside(rel) && area.accepts(rel)) return rel;
  }
  return void 0;
}
function inPiAgentFolder(path) {
  const abs = resolve(path);
  return agentFolders().some((root) => isInside(relative(root, abs)));
}

// tool-policy-stage.ts
function hardDecision(rule, reason) {
  return { decision: "block", rule, reason };
}
function softDecision(rule, reason, enforced) {
  return { decision: enforced ? "block" : "would_block", rule, reason };
}
function softEnforced(mode, flag) {
  return flag && (mode || "block") === "block";
}
var SOFT_RULES = /* @__PURE__ */ new Set(["outside_cwd", "composition", "bash_allowlist", "unlisted_tool"]);
function isSoftRule(rule) {
  return rule !== void 0 && SOFT_RULES.has(rule);
}
function enforcementOf(decision) {
  if (decision === "block") return "enforced";
  if (decision === "would_block") return "recorded";
  return void 0;
}

// cron-mcp-policy.ts
var TOOL_NAME = /^[A-Za-z0-9_.-]+$/;
var CALL_FIELDS = /* @__PURE__ */ new Set(["tool", "server", "args"]);
var DESCRIBE_FIELDS = /* @__PURE__ */ new Set(["describe", "server"]);
var MALFORMED = "malformed MCP tool grant: refused for cron";
function parseCronMCPToolGrants(raw, servers) {
  if (raw === void 0) return { ok: true, grants: void 0 };
  if (!isPlainObject(raw) || Object.keys(raw).length === 0) return { ok: false, reason: MALFORMED };
  const entries = Object.entries(raw);
  const grants = /* @__PURE__ */ new Map();
  for (const [server, tools] of entries) {
    if (!servers.includes(server) || !isValidToolList(tools)) return { ok: false, reason: MALFORMED };
    grants.set(server, [...tools]);
  }
  if (grants.size !== entries.length) return { ok: false, reason: MALFORMED };
  return { ok: true, grants };
}
function isValidToolList(value) {
  return Array.isArray(value) && value.length > 0 && value.every((tool) => typeof tool === "string" && TOOL_NAME.test(tool));
}
function gateToolGrantedCall(input, rawTools, servers) {
  const parsed = parseCronMCPToolGrants(rawTools, servers);
  if (!parsed.ok) return block(parsed.reason);
  if (parsed.grants === void 0) return void 0;
  return judgeToolGrantedCall(input, parsed.grants, servers);
}
function judgeToolGrantedCall(input, grants, servers) {
  const named = [input.server, input.connect, input.instructions].filter(
    (value) => typeof value === "string"
  );
  if (!named.some((name) => grants.has(name))) return void 0;
  const server = typeof input.server === "string" ? input.server : "";
  if (!servers.includes(server) || !grants.has(server)) {
    return block("MCP calls naming a tool-granted server must name that server with server");
  }
  const tools = grants.get(server) ?? [];
  const keys = Object.keys(input);
  if (keys.includes("describe")) return judgeDescribe(input, keys, tools);
  return judgeCall(input, keys, server, tools);
}
function judgeCall(input, keys, server, tools) {
  const extra = keys.find((key) => !CALL_FIELDS.has(key));
  if (extra !== void 0) return block("MCP field not allowed for a tool-granted server: ".concat(extra));
  if (typeof input.tool !== "string") {
    return block("MCP call for a tool-granted server must name one tool with tool");
  }
  const tool = input.tool;
  if (!tools.includes(tool)) {
    return block("tool is not granted for this server; call the granted tool by its exact raw name");
  }
  if (input.args !== void 0 && !isPlainObject(input.args)) {
    return block("MCP args for a tool-granted server must be a JSON object");
  }
  return { decision: "allow" };
}
function judgeDescribe(input, keys, tools) {
  if (!keys.every((key) => DESCRIBE_FIELDS.has(key))) {
    return block("describe for a tool-granted server takes only describe and server");
  }
  if (typeof input.describe !== "string" || !tools.includes(input.describe)) {
    return block("describe is allowed only for a granted tool name");
  }
  return { decision: "allow" };
}
function isPlainObject(value) {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
function block(reason) {
  return { decision: "block", reason };
}

// tool-policy-map.ts
var ENTRIES = {
  read: { cls: "path", canonical: "Read" },
  Read: { cls: "path", canonical: "Read" },
  write: { cls: "path", canonical: "Write" },
  Write: { cls: "path", canonical: "Write" },
  edit: { cls: "path", canonical: "Edit" },
  Edit: { cls: "path", canonical: "Edit" },
  grep: { cls: "path", canonical: "Grep" },
  Grep: { cls: "path", canonical: "Grep" },
  find: { cls: "path", canonical: "Glob" },
  Glob: { cls: "path", canonical: "Glob" },
  ls: { cls: "path", canonical: "LS" },
  LS: { cls: "path", canonical: "LS" },
  List: { cls: "path", canonical: "LS" },
  bash: { cls: "shell", canonical: "Bash" },
  Bash: { cls: "shell", canonical: "Bash" },
  fetch_content: { cls: "url", canonical: "WebFetch" },
  WebFetch: { cls: "url", canonical: "WebFetch" },
  web_search: { cls: "search", canonical: "WebSearch" },
  WebSearch: { cls: "search", canonical: "WebSearch" },
  web_search_premium: { cls: "search", canonical: "WebSearchPremium" },
  WebSearchPremium: { cls: "search", canonical: "WebSearchPremium" },
  get_search_content: { cls: "search", canonical: "get_search_content" },
  code_search: { cls: "search", canonical: "code_search" },
  mcp: { cls: "mcp", canonical: "mcp" },
  mcpScript: { cls: "mcp", canonical: "mcpScript" }
};
function lookup(name) {
  return Object.prototype.hasOwnProperty.call(ENTRIES, name) ? ENTRIES[name] : void 0;
}
function classOf(name) {
  const entry = lookup(name);
  if (entry) return entry.cls;
  return name.startsWith("memory_") ? "memory" : "unlisted";
}
function canonicalToolName(name) {
  return lookup(name)?.canonical ?? name;
}

// cron-cli-command.ts
function isSafeCwdValue(value) {
  return value.startsWith("/") && !value.split("/").includes("..") && !/["$`\\]/.test(value);
}
var ALLOWED_FLAGS = /* @__PURE__ */ new Map([
  ["--chat-id", (value) => /^-?[1-9][0-9]*$/.test(value)],
  ["--thread-id", (value) => /^[1-9][0-9]*$/.test(value)],
  ["--owner-user-id", (value) => /^[1-9][0-9]*$/.test(value)],
  ["--cwd", isSafeCwdValue]
]);
var UNQUOTED_OPERATORS = /* @__PURE__ */ new Set([..."*?[]{}~;&|()<>#!"]);
var NEVER_ALLOWED = /[\\$`\x00-\x08\x0a-\x1f\x7f]/;
var _a;
var WORD = String.raw(_a || (_a = __template(["(?:'[^']*'|\"[^\"]*\"|[^ 	'\"])+"], ["(?:'[^']*'|\"[^\"]*\"|[^ \\t'\"])+"])));
var _b;
var COMMAND_SHAPE = new RegExp(String.raw(_b || (_b = __template(["^[ 	]*(?:", "(?:[ 	]+", ")*)?[ 	]*$"], ["^[ \\t]*(?:", "(?:[ \\t]+", ")*)?[ \\t]*$"])), WORD, WORD));
var WORD_PATTERN = new RegExp(WORD, "g");
var QUOTED_OR_BARE = /'([^']*)'|"([^"]*)"|([^'"]+)/g;
function tokenizeCronCommand(command) {
  if (NEVER_ALLOWED.test(command) || !COMMAND_SHAPE.test(command)) return null;
  const tokens = [];
  for (const word of command.match(WORD_PATTERN) ?? []) {
    const value = unquoteWord(word);
    if (value === null) return null;
    tokens.push(value);
  }
  return tokens;
}
function unquoteWord(word) {
  let value = "";
  for (const [, single, double, bare] of word.matchAll(QUOTED_OR_BARE)) {
    if (bare === void 0) {
      value += single ?? double;
    } else if ([...bare].some((ch) => UNQUOTED_OPERATORS.has(ch))) {
      return null;
    } else {
      value += bare;
    }
  }
  return value;
}
function isAbsoluteCLIPath(path) {
  return path.startsWith("/") && !/[\x00-\x1f\x7f]/.test(path);
}
function isAllowedCronCLICommand(command, cliPath) {
  if (!isAbsoluteCLIPath(cliPath)) return false;
  const tokens = tokenizeCronCommand(command);
  if (tokens === null || tokens.length < 5) return false;
  const [binary, group, verb, expr, prompt, ...flags] = tokens;
  if (binary !== cliPath || group !== "cron") return false;
  if (verb !== "add" && verb !== "once") return false;
  return isPositional(expr) && isPositional(prompt) && flagsAllowed(flags);
}
function isPositional(value) {
  return value.length > 0 && !value.startsWith("-");
}
function flagsAllowed(args) {
  if (args.length % 2 !== 0) return false;
  const seen = /* @__PURE__ */ new Set();
  for (let i = 0; i < args.length; i += 2) {
    const flag = args[i];
    const shape = ALLOWED_FLAGS.get(flag);
    if (shape === void 0 || seen.has(flag) || !shape(args[i + 1])) return false;
    seen.add(flag);
  }
  return true;
}

// bash-policy.ts
var OPERATORS = /* @__PURE__ */ new Set(["&", "|", ";", "(", ")", "`", "\n", "\r", "<", ">"]);
var STATE_FILES = /* @__PURE__ */ new Set(["cron.db", "aurelia.db", "audit.log", "audit-enforcement.log"]);
var GRANTED_VERBS = /* @__PURE__ */ new Set(["cron add", "cron once", "telegram react"]);
var SHELLS = /* @__PURE__ */ new Set(["bash", "sh", "zsh"]);
var ASSIGNMENT = /^[A-Za-z_][A-Za-z0-9_]*=/;
var PLACEHOLDER = "_";
var SENSITIVE_REASON = "access to sensitive path blocked";
function parseBash(command) {
  const lex = { segments: [[]], word: null, unbalanced: false };
  let i = 0;
  while (i < command.length) i = step(command, i, lex);
  endWord(lex);
  return { segments: lex.segments.filter((seg) => seg.length > 0), unbalanced: lex.unbalanced };
}
function bashQuotesUnbalanced(command) {
  return parseBash(command).unbalanced;
}
function step(cmd, i, lex) {
  const ch = cmd[i];
  const next = cmd[i + 1];
  if (ch === "\\") return escapeChar(cmd, i, lex);
  if (ch === "'" || ch === '"') return quotedPart(cmd, i, lex);
  if (ch === "$" && (next === "'" || next === '"')) return i + 1;
  if (ch === " " || ch === "	") {
    endWord(lex);
    return i + 1;
  }
  if (ch === "$" && next === "(") return breakSegment(lex, i + 2);
  if (OPERATORS.has(ch)) return breakSegment(lex, i + 1);
  appendText(lex, ch);
  return i + 1;
}
function breakSegment(lex, next) {
  endWord(lex);
  lex.segments.push([]);
  return next;
}
function escapeChar(cmd, i, lex) {
  const next = cmd[i + 1];
  if (next === void 0) {
    appendText(lex, "\\");
    return i + 1;
  }
  if (next !== "\n") appendText(lex, next);
  return i + 2;
}
function quotedPart(cmd, i, lex) {
  const part = cmd[i] === "'" ? readSingle(cmd, i + 1) : readDouble(cmd, i + 1);
  if (!part.closed) lex.unbalanced = true;
  const word = currentWord(lex);
  word.text += part.text;
  word.subs.push(...part.subs);
  word.quoted = true;
  if (/\s/.test(part.text)) word.spaced = true;
  return part.end;
}
function readSingle(cmd, start) {
  const close = cmd.indexOf("'", start);
  const end = close === -1 ? cmd.length : close;
  return { text: cmd.slice(start, end), subs: [], end: end + 1, closed: close !== -1 };
}
function readDouble(cmd, start) {
  let text = "";
  const subs = [];
  let j = start;
  while (j < cmd.length && cmd[j] !== '"') {
    const ch = cmd[j];
    if (ch === "\\" && j + 1 < cmd.length && /["\\$`]/.test(cmd[j + 1])) {
      text += cmd[j + 1];
      j += 2;
    } else if (ch === "$" && cmd[j + 1] === "(") {
      const close = matchParen(cmd, j + 2);
      subs.push(cmd.slice(j + 2, close));
      j = close + 1;
    } else if (ch === "`") {
      const close = cmd.indexOf("`", j + 1);
      const end = close === -1 ? cmd.length : close;
      subs.push(cmd.slice(j + 1, end));
      j = end + 1;
    } else {
      text += ch;
      j++;
    }
  }
  return { text, subs, end: j + 1, closed: j < cmd.length };
}
function matchParen(cmd, start) {
  let depth = 1;
  let quote = null;
  for (let j = start; j < cmd.length; j++) {
    const ch = cmd[j];
    if (ch === "\\" && quote !== "'") {
      j++;
    } else if (quote !== null) {
      if (ch === quote) quote = null;
    } else if (ch === "'" || ch === '"') {
      quote = ch;
    } else if (ch === "(") {
      depth++;
    } else if (ch === ")" && --depth === 0) {
      return j;
    }
  }
  return cmd.length;
}
function currentWord(lex) {
  if (!lex.word) lex.word = { text: "", subs: [], quoted: false, spaced: false };
  return lex.word;
}
function appendText(lex, ch) {
  currentWord(lex).text += ch;
}
function endWord(lex) {
  const w = lex.word;
  if (!w) return;
  lex.segments[lex.segments.length - 1].push({
    text: w.text,
    quoted: w.quoted,
    judged: w.spaced ? PLACEHOLDER : w.text,
    subs: w.subs
  });
  lex.word = null;
}
function commandWords(seg) {
  let i = 0;
  while (i < seg.length) {
    const text = seg[i].text;
    const spec = WRAPPERS.get(basename(text));
    if (ASSIGNMENT.test(text)) i++;
    else if (spec) i = skipWrapperArgs(seg, i + 1, spec);
    else break;
  }
  return seg.slice(i);
}
function skipWrapperArgs(seg, from, spec) {
  let i = from;
  let positionals = spec.positionals;
  while (i < seg.length) {
    const text = seg[i].text;
    if (text.startsWith("-") && text.length > 1) i += spec.flags.includes(text) ? 2 : 1;
    else if (positionals > 0) {
      positionals--;
      i++;
    } else break;
  }
  return i;
}
function remotePayload(words) {
  let i = 1;
  while (i < words.length && words[i].text.startsWith("-")) {
    i += REMOTE_VALUE_FLAGS.has(words[i].text) ? 2 : 1;
  }
  const rest = words.slice(i + 1);
  return i < words.length && rest.length > 0 ? [rest.map((t) => t.text).join(" ")] : [];
}
function nestedCommands(segments) {
  return segments.flatMap((seg) => [...shellPayloads(commandWords(seg)), ...seg.flatMap((tok) => tok.subs)]);
}
var WRAPPERS = /* @__PURE__ */ new Map([
  ["env", { flags: ["-u", "-C", "-S"], positionals: 0 }],
  ["nice", { flags: ["-n"], positionals: 0 }],
  ["ionice", { flags: ["-c", "-n", "-p"], positionals: 0 }],
  ["stdbuf", { flags: ["-i", "-o", "-e"], positionals: 0 }],
  ["timeout", { flags: ["-s", "-k", "--signal", "--kill-after"], positionals: 1 }],
  ["gtimeout", { flags: ["-s", "-k", "--signal", "--kill-after"], positionals: 1 }],
  ["sudo", { flags: ["-u", "-g", "-C", "-h", "-p", "-r", "-t", "-U"], positionals: 0 }],
  ["doas", { flags: ["-u", "-C"], positionals: 0 }],
  ["watch", { flags: ["-n", "-d"], positionals: 0 }],
  ["caffeinate", { flags: ["-t", "-w"], positionals: 0 }],
  ["nohup", { flags: [], positionals: 0 }],
  ["time", { flags: [], positionals: 0 }],
  ["command", { flags: [], positionals: 0 }],
  ["exec", { flags: [], positionals: 0 }],
  // xargs options that take a value: -I, -n, -P, -L, -d, -E, -s, -a and their long forms.
  ["xargs", { flags: ["-I", "-n", "-P", "-L", "-d", "-E", "-s", "-a", "--max-args", "--max-procs", "--max-lines", "--max-chars", "--delimiter", "--arg-file"], positionals: 0 }],
  ["setsid", { flags: [], positionals: 0 }],
  ["unbuffer", { flags: [], positionals: 0 }]
]);
var REMOTE_SHELLS = /* @__PURE__ */ new Set(["ssh", "sftp"]);
var REMOTE_VALUE_FLAGS = /* @__PURE__ */ new Set(["-b", "-c", "-D", "-E", "-e", "-F", "-I", "-i", "-J", "-L", "-l", "-m", "-O", "-o", "-P", "-p", "-Q", "-R", "-S", "-W", "-w"]);
function shellPayloads(words) {
  if (REMOTE_SHELLS.has(basename(words[0]?.text ?? ""))) return remotePayload(words);
  const head2 = basename(words[0]?.text ?? "");
  if (head2 === "eval") {
    const body = words.slice(1).map((t) => t.text).join(" ");
    return body === "" ? [] : [body];
  }
  if (!SHELLS.has(head2)) return [];
  const flag = words.findIndex((t, i) => i > 0 && /^-[a-zA-Z]*c$/.test(t.text));
  return flag !== -1 && words[flag + 1] ? [words[flag + 1].text] : [];
}
function bashHardViolation(command, cliPath, isSensitive) {
  const { segments, unbalanced } = parseBash(command);
  if (unbalanced) {
    const raw = command.split(/[\s"'`;&|()<>]+/).filter((t) => t !== "");
    if (raw.some((t) => isSensitive(t))) return { rule: "sensitive_path", reason: SENSITIVE_REASON };
  }
  for (const seg of segments) {
    const hit = segmentViolation(seg, cliPath, isSensitive);
    if (hit) return hit;
  }
  return void 0;
}
function segmentViolation(seg, cliPath, isSensitive) {
  const words = commandWords(seg);
  return tokenViolation(seg, words[0], cliPath, isSensitive) ?? daemonVerbViolation(words, cliPath);
}
function tokenViolation(seg, head2, cliPath, isSensitive) {
  for (const tok of seg) {
    const hit = singleTokenViolation(tok, head2, cliPath, isSensitive);
    if (hit) return hit;
  }
  return void 0;
}
function singleTokenViolation(tok, head2, cliPath, isSensitive) {
  if (STATE_FILES.has(basename(tok.text))) {
    return { rule: "state_file", reason: "access to daemon state file blocked" };
  }
  if (cliPath && tok !== head2 && tok.text === cliPath) {
    return { rule: "daemon_binary", reason: "use of the daemon binary outside the granted command blocked" };
  }
  if (judgedValues(tok).some((v) => isSensitive(v))) return { rule: "sensitive_path", reason: SENSITIVE_REASON };
  return void 0;
}
function judgedValues(tok) {
  const eq = tok.text.indexOf("=");
  const values = eq === -1 ? [tok.text] : [tok.text, tok.text.slice(eq + 1)];
  return values.filter((v) => !tok.quoted || !/\s/.test(v) || looksPathLike(v));
}
function daemonVerbViolation(words, cliPath) {
  const first = words[0]?.text ?? "";
  if (first === "" || !(basename(first) === "aurelia" || cliPath !== void 0 && first === cliPath)) {
    return void 0;
  }
  const verb = words[1]?.text === "cron" ? "cron ".concat(words[2]?.text ?? "") : "".concat(words[1]?.text ?? "", " ").concat(words[2]?.text ?? "");
  if (GRANTED_VERBS.has(verb.trim())) return void 0;
  return { rule: "daemon_cli", reason: "daemon CLI verb not granted to the agent" };
}
function isAllowedReactCommand(command, cliPath) {
  if (!isAbsoluteCLIPath(cliPath)) return false;
  const tokens = tokenizeCronCommand(command);
  if (tokens === null || tokens.length !== 6) return false;
  const [bin, group, verb, chat, message, emoji] = tokens;
  return bin === cliPath && group === "telegram" && verb === "react" && /^-?[1-9][0-9]*$/.test(chat) && /^[1-9][0-9]*$/.test(message) && emoji.length > 0 && !emoji.startsWith("-") && !/\s/.test(emoji);
}
function basename(path) {
  const i = path.lastIndexOf("/");
  return i < 0 ? path : path.slice(i + 1);
}
function looksPathLike(text) {
  return text.includes("/") || text.startsWith("~");
}
var AUDIT_PROGRAMS = /* @__PURE__ */ new Set([
  "go",
  "npm",
  "npx",
  "git",
  "make",
  "ls",
  "cat",
  "grep",
  "rg",
  "find",
  "sed",
  "head",
  "tail",
  "wc",
  "python3",
  "node",
  "jq",
  "sqlite3",
  "curl",
  "wget",
  "nc",
  "ssh",
  "scp",
  "rsync",
  "sftp",
  "cp",
  "mv",
  "mkdir",
  "touch",
  "echo",
  "printf",
  "cd",
  "awk",
  "sh",
  "bash",
  "aurelia"
]);
function auditProgram(command) {
  const programs = parseBash(command).segments.map((seg) => basename(commandWords(seg)[0]?.text ?? ""));
  const known = programs.filter((name) => name !== "");
  if (known.length === 0 || known.some((name) => !AUDIT_PROGRAMS.has(name))) return "other";
  return known[0];
}

// bash-composition.ts
var SUBSHELL_CHARS = /* @__PURE__ */ new Set(["(", ")", "`"]);
var SEQUENCE_CHARS = /* @__PURE__ */ new Set([";", "\n", "\r"]);
function compositionShape(command) {
  const found = /* @__PURE__ */ new Set();
  let quote = null;
  for (let i = 0; i < command.length; i++) {
    const ch = command[i];
    if (ch === "\\" && quote !== "'") {
      i++;
      continue;
    }
    if (quote !== null) {
      const state = inQuote(command, i, quote);
      if (state === "unknown") return "unknown";
      quote = state;
      continue;
    }
    if (ch === "'" || ch === '"') {
      quote = ch;
      continue;
    }
    const last = scanOperator(command, i, found);
    if (last === void 0) return "unknown";
    i = last;
  }
  return quote === null ? summarize(found) : "unknown";
}
function inQuote(command, i, quote) {
  const ch = command[i];
  if (quote === "'") return ch === "'" ? null : quote;
  if (ch === '"') return null;
  if (ch === "`" || ch === "$" && command[i + 1] === "(") return "unknown";
  return quote;
}
function scanOperator(cmd, i, found) {
  const ch = cmd[i];
  if (SUBSHELL_CHARS.has(ch)) return void 0;
  if (ch === "$") return cmd[i + 1] === "(" ? void 0 : i;
  if (ch === "<" || ch === ">") return redirect(cmd, i, found);
  if (ch === "&") return ampersand(cmd, i, found);
  if (ch === "|") return pipeOrOr(cmd, i, found);
  if (SEQUENCE_CHARS.has(ch)) found.add("sequence");
  return i;
}
function ampersand(cmd, i, found) {
  if (cmd[i + 1] === "&") {
    found.add("conditional");
    return i + 1;
  }
  if (cmd[i + 1] === ">") return redirect(cmd, i + 1, found);
  found.add("sequence");
  return i;
}
function pipeOrOr(cmd, i, found) {
  if (cmd[i + 1] === "|") {
    found.add("conditional");
    return i + 1;
  }
  found.add("pipe");
  return i;
}
function redirect(cmd, i, found) {
  found.add("redirect");
  return "<>&|".includes(cmd[i + 1] ?? "") ? i + 1 : i;
}
function summarize(found) {
  if (found.size === 0) return "simple";
  if (found.size > 1) return "mixed";
  return [...found][0];
}

// loopback-exemption.ts
var NETWORK_HEADS = /* @__PURE__ */ new Set(["curl", "wget"]);
var ALLOWED_HEADS = /* @__PURE__ */ new Set(["jq", "grep", "head", "tail", "tr", "wc", "cut", "cat", "echo", "printf", "cd", "true", "test"]);
var FORBIDDEN_TOOLS = /\b(nc|ncat|scp|rsync|ssh|sftp)\b/i;
var PROXY_OR_CONFIG = /(?:^|[\s;&|(])(?:export\s+|declare\s+|local\s+)?(?:\w*proxy\w*|CURL_HOME|WGETRC|HOME|XDG_CONFIG_HOME)\s*=|\bexport\s+(?:-\w+\s+)*(?:\w*proxy\w*|CURL_HOME|WGETRC|HOME|XDG_CONFIG_HOME)\b/i;
var ASSIGNMENT2 = /^[A-Za-z_][A-Za-z0-9_]*=/;
var NETWORK_WORD = /\b(curl|wget)\b/gi;
var UPLOAD_OPTION = /^(-[a-zA-Z]*T[a-zA-Z]*|--upload-file)$/;
var MAX_DEPTH = 3;
var CURL = {
  noValueShort: "svSfkgNqI#i",
  valueShort: "HdFoXAumwbcTeCyYzE",
  forbiddenShort: "LKx",
  noValueLong: /* @__PURE__ */ new Set(["--silent", "--show-error", "--verbose", "--include", "--head", "--insecure", "--fail", "--globoff", "--no-buffer", "--compressed", "--progress-bar", "--fail-with-body"]),
  valueLong: /* @__PURE__ */ new Set(["--header", "--data", "--data-raw", "--data-binary", "--data-urlencode", "--data-ascii", "--form", "--output", "--request", "--user-agent", "--user", "--max-time", "--write-out", "--cookie", "--cookie-jar", "--upload-file", "--referer", "--max-redirs", "--retry", "--connect-timeout", "--json", "--oauth2-bearer", "--cert", "--key", "--cacert", "--limit-rate", "--time-cond", "--range", "--continue-at", "--output-dir"]),
  forbiddenLong: /* @__PURE__ */ new Set(["--resolve", "--connect-to", "--config", "--next", "--location", "--location-trusted", "--unix-socket", "--interface", "--dns-servers", "--doh-url"])
};
var WGET = {
  noValueShort: "qScN",
  valueShort: "OoatTwUP",
  forbiddenShort: "ieHrmplL",
  noValueLong: /* @__PURE__ */ new Set(["--quiet", "--server-response", "--continue", "--no-clobber", "--no-check-certificate"]),
  valueLong: /* @__PURE__ */ new Set(["--output-document", "--output-file", "--append-output", "--tries", "--timeout", "--wait", "--user-agent", "--header", "--post-data", "--body-data", "--user", "--password", "--referer", "--directory-prefix", "--load-cookies", "--save-cookies", "--ca-certificate"]),
  forbiddenLong: /* @__PURE__ */ new Set(["--input-file", "--execute", "--recursive", "--mirror", "--span-hosts", "--page-requisites", "--level", "--relative"])
};
function optionKind(text, spec, isCurl) {
  if (text.startsWith("--")) return longOptionKind(text, spec, isCurl);
  const letters = text.slice(1);
  if (letters === "") return "reject";
  for (let i = 0; i < letters.length; i++) {
    const ch = letters[i];
    if (spec.forbiddenShort.includes(ch)) return "reject";
    if (spec.valueShort.includes(ch)) return i === letters.length - 1 ? "value" : "inline";
    if (!spec.noValueShort.includes(ch)) return "reject";
  }
  return "none";
}
function longOptionKind(text, spec, isCurl) {
  const eq = text.indexOf("=");
  const name = eq < 0 ? text : text.slice(0, eq);
  if (spec.forbiddenLong.has(name) || name.startsWith("--proxy") || name.startsWith("--socks")) return "reject";
  if (name === "--url" && isCurl) return eq < 0 ? "url" : "reject";
  if (spec.valueLong.has(name)) return eq < 0 ? "value" : "inline";
  return eq < 0 && spec.noValueLong.has(name) ? "none" : "reject";
}
var LOOPBACK_IPV4 = /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/;
function canonicalLoopbackIPv4(host) {
  const parts = host.split(".");
  return LOOPBACK_IPV4.test(host) && parts.every((p) => String(Number(p)) === p && Number(p) <= 255);
}
function isLoopbackUrl(raw) {
  if (raw === "" || /[$\u0060\\\s]/.test(raw)) return false;
  const scheme = /^([a-z][a-z0-9+.-]*):\/\//i.exec(raw);
  if (scheme && !/^https?$/i.test(scheme[1])) return false;
  const rest = scheme ? raw.slice(scheme[0].length) : raw;
  if (rest.includes("@")) return false;
  const rawHost = rest.split(/[/?#]/)[0].replace(/:\d*$/, "").toLowerCase();
  let url;
  try {
    url = new URL("http://" + rest);
  } catch {
    return false;
  }
  if (url.username !== "" || url.password !== "") return false;
  if (rawHost === "localhost" || rawHost === "[::1]") return url.hostname === rawHost;
  return canonicalLoopbackIPv4(rawHost) && url.hostname === rawHost;
}
function fileOf(option, value) {
  if (UPLOAD_OPTION.test(option)) return value;
  if (value.startsWith("@")) return value.slice(1);
  const at = value.indexOf("=@");
  if (at >= 0) return value.slice(at + 2);
  const lt = value.indexOf("=<");
  if (lt >= 0) return value.slice(lt + 2);
  const name = /^[^=@\s]*@(.+)$/.exec(value);
  return name ? name[1] : void 0;
}
function fileAllowed(option, value, isSensitive) {
  const file = fileOf(option, value);
  return file === void 0 || file !== "-" && file !== "" && !isSensitive(file);
}
function destinationsAreLoopback(words, spec, isCurl, isSensitive) {
  const dests = [];
  for (let i = 1; i < words.length; i++) {
    const text = words[i].text;
    if (!text.startsWith("-")) {
      dests.push(text);
      continue;
    }
    const kind = optionKind(text, spec, isCurl);
    if (kind === "reject") return false;
    if (kind === "none") continue;
    if (kind === "url") {
      i++;
      if (i >= words.length) return false;
      dests.push(words[i].text);
      continue;
    }
    if (kind === "inline") {
      if (!fileAllowed(text, text.startsWith("--") ? text.slice(text.indexOf("=") + 1) : text.slice(2), isSensitive)) return false;
      continue;
    }
    i++;
    if (i >= words.length || !fileAllowed(text, words[i].text, isSensitive)) return false;
  }
  return dests.length > 0 && dests.every(isLoopbackUrl);
}
function head(text) {
  return text.slice(text.lastIndexOf("/") + 1);
}
function networkWordCount(text) {
  return (text.match(NETWORK_WORD) ?? []).length;
}
function allowedSegment(seg) {
  let leading = 0;
  while (leading < seg.length && ASSIGNMENT2.test(seg[leading].text)) leading++;
  const words = seg.slice(leading);
  if (words.length === 0) return { words, leading };
  const name = head(words[0].text);
  if (NETWORK_HEADS.has(name) || ALLOWED_HEADS.has(name)) return { words, leading };
  if (name === "python3" && words.length === 3 && words[1].text === "-m" && words[2].text === "json.tool") return { words, leading };
  return void 0;
}
function runsNetworkTool(command) {
  return parseBash(command).segments.some((seg) => {
    const words = commandWords(seg);
    return words.length > 0 && NETWORK_HEADS.has(head(words[0].text));
  });
}
function isLoopbackOnlyNetwork(command, isSensitive, depth = 0) {
  if (depth > MAX_DEPTH || FORBIDDEN_TOOLS.test(command) || PROXY_OR_CONFIG.test(command)) return false;
  if (networkWordCount(command) === 0) return false;
  const { segments } = parseBash(command);
  const network = [];
  for (const seg of segments) {
    const allowed = allowedSegment(seg);
    if (allowed === void 0) return false;
    if (allowed.words.length > 0 && NETWORK_HEADS.has(head(allowed.words[0].text))) {
      if (allowed.leading > 0) return false;
      network.push(allowed.words);
    }
  }
  const payloads = nestedCommands(segments);
  const payloadCount = payloads.reduce((n, p) => n + networkWordCount(p), 0);
  if (network.length + payloadCount !== networkWordCount(command)) return false;
  if (!payloads.every((p) => networkWordCount(p) === 0 || isLoopbackOnlyNetwork(p, isSensitive, depth + 1))) return false;
  return network.every((words) => {
    const isCurl = head(words[0].text) === "curl";
    return destinationsAreLoopback(words, isCurl ? CURL : WGET, isCurl, isSensitive);
  });
}

// exfiltration.ts
function isExfiltrationCommand(command) {
  const lower = command.trim().toLowerCase();
  const hasNetworkTool = ["curl ", "wget ", "nc ", "ncat ", "scp ", "rsync "].some(
    (t) => lower.includes(t)
  );
  if (!hasNetworkTool) return false;
  const suspicious = [
    "$(cat ",
    "`cat `",
    "`env`",
    "$(env)",
    "<~",
    ".env",
    "id_rsa",
    "token",
    "secret",
    "password",
    "-d @",
    " --data @",
    "--data-raw",
    "--data-binary",
    "-F ",
    "--form ",
    "file=@",
    "| nc ",
    "| ncat "
  ];
  return suspicious.some((s) => lower.includes(s));
}
function splitStages(command) {
  const st = { cur: "", quote: "", depth: 0, piped: false, stages: [] };
  for (let i = 0; i < command.length; i++) {
    i += stepChar(st, command, i);
  }
  if (st.quote !== "" || st.depth !== 0) return void 0;
  flush(st, false);
  return st.stages;
}
function flush(st, nextPiped) {
  const text = st.cur.trim();
  if (text !== "") st.stages.push({ text, piped: st.piped });
  st.cur = "";
  st.piped = nextPiped;
}
function stepChar(st, command, i) {
  const ch = command[i];
  const next = command[i + 1] ?? "";
  if (ch === "\\" && st.quote !== "'") {
    st.cur += ch + next;
    return 1;
  }
  if (st.quote === "'") {
    st.cur += ch;
    if (ch === "'") st.quote = "";
    return 0;
  }
  if (ch === "$" && next === "(") {
    st.depth++;
    st.cur += "$(";
    return 1;
  }
  if (st.depth > 0) {
    if (ch === "(") st.depth++;
    if (ch === ")") st.depth--;
    st.cur += ch;
    return 0;
  }
  if (st.quote === '"') {
    st.cur += ch;
    if (ch === '"') st.quote = "";
    return 0;
  }
  return stepUnquoted(st, ch, next);
}
function stepUnquoted(st, ch, next) {
  if (ch === "'" || ch === '"') {
    st.quote = ch;
    st.cur += ch;
  } else if (ch === "|" && next === "&") {
    flush(st, true);
    return 1;
  } else if ((ch === "|" || ch === "&") && next === ch) {
    flush(st, false);
    return 1;
  } else if (ch === "|") {
    flush(st, true);
  } else if (ch === ";" || ch === "&" || ch === "\n") {
    flush(st, false);
  } else {
    st.cur += ch;
  }
  return 0;
}
var ASSIGNMENT_STAGE = /^[A-Za-z_]\w*=/;
function exfiltrationStage(command) {
  const stages = splitStages(command);
  if (stages === void 0) {
    return runsNetworkTool(command) && isExfiltrationCommand(command) ? command : void 0;
  }
  for (let k = 0; k < stages.length; k++) {
    const stage = stages[k];
    if (!runsNetworkTool(stage.text)) continue;
    let first = k;
    while (first > 0 && stages[first].piped) first--;
    const assignments = stages.slice(0, k).filter((s) => ASSIGNMENT_STAGE.test(s.text));
    const parts = [...assignments, ...stages.slice(first, k), stage];
    const context = parts.map((s) => s.text).join(" ; ");
    if (isExfiltrationCommand(context)) return context;
  }
  return void 0;
}

// tool-path.ts
import { homedir as homedir2 } from "node:os";
import { isAbsolute as isAbsolute2, resolve as resolve2 } from "node:path";
import { fileURLToPath } from "node:url";
var UNICODE_SPACES = /[\u00A0\u2000-\u200A\u202F\u205F\u3000]/g;
var NARROW_NO_BREAK_SPACE = "\u202F";
function resolveToolPaths(input, cwd, lookup2) {
  try {
    const spellings = lookup2 === "single" ? [input] : readSpellings(input);
    return { paths: [...new Set(spellings.map((s) => resolvePathInput(s, cwd)))] };
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return { error: "cannot resolve path ".concat(JSON.stringify(input), ": ").concat(detail) };
  }
}
function resolvePathInput(input, cwd) {
  const normalized = normalizePath(input);
  return isAbsolute2(normalized) ? resolve2(normalized) : resolve2(normalizePath(cwd), normalized);
}
function normalizePath(input) {
  if (input === "~") return homedir2();
  if (input.startsWith("~/")) return resolve2(homedir2(), input.slice(2));
  if (/^file:\/\//.test(input)) return fileURLToPath(input);
  return input;
}
function readSpellings(input) {
  return input.startsWith("file://") ? [input, ...urlForms(input)] : forms(input);
}
function urlForms(href) {
  let url;
  let names;
  try {
    url = new URL(href);
    names = url.pathname.split("/").map((name) => forms(decodeURIComponent(name)));
  } catch {
    return [];
  }
  const changed = /* @__PURE__ */ new Set();
  for (let form = 1; form < names[0].length; form++) {
    if (names.every((name) => name[form] === name[0])) continue;
    const varied = new URL(url);
    varied.pathname = names.map((name) => encodeURIComponent(name[form]).replace(/%3A/gi, ":")).join("/");
    changed.add(varied.href);
  }
  return [...changed];
}
function forms(path) {
  return [...variants(path), ...variants(path.replace(UNICODE_SPACES, " "))];
}
function variants(filePath) {
  const decomposed = filePath.normalize("NFD");
  return [
    filePath,
    filePath.replace(/ (AM|PM)\./gi, "".concat(NARROW_NO_BREAK_SPACE, "$1.")),
    decomposed,
    filePath.replace(/'/g, "\u2019"),
    decomposed.replace(/'/g, "\u2019")
  ];
}

// index.ts
import { createInterface } from "node:readline";
import { appendFileSync, existsSync, lstatSync, mkdirSync, readlinkSync, realpathSync as realpathSync2, renameSync, statSync, truncateSync } from "node:fs";
import { homedir as homedir3 } from "node:os";
import { basename as basename2, dirname, join, resolve as resolve3 } from "node:path";
import { fileURLToPath as fileURLToPath2, pathToFileURL } from "node:url";
import { createHash } from "node:crypto";
import {
  createAgentSession,
  DefaultResourceLoader,
  getAgentDir,
  ModelRuntime,
  SessionManager,
  SettingsManager
} from "@earendil-works/pi-coding-agent";

// query-result.ts
function buildImageContents(images, reqId, context, log2) {
  const blocks = [];
  if (!images) {
    return blocks;
  }
  for (const img of images) {
    if (!img.data || !img.media_type) {
      log2("".concat(context, " image skipped: missing inline data or media type rid=").concat(reqId));
      continue;
    }
    blocks.push({
      type: "image",
      data: img.data,
      mimeType: img.media_type
    });
  }
  return blocks;
}
async function sendQueryPrompt(ctx, session) {
  const images = ctx.images;
  const imageBlocks = buildImageContents(images, ctx.reqId, "query", ctx.log);
  if (images && images.length > 0 && imageBlocks.length > 0) {
    const contentBlocks = [{ type: "text", text: ctx.prompt }];
    contentBlocks.push(...imageBlocks);
    await session.sendUserMessage(contentBlocks);
  } else if (images && images.length > 0) {
    await session.sendUserMessage([{ type: "text", text: ctx.prompt }]);
  } else {
    await session.prompt(ctx.prompt, { source: "rpc" });
  }
}
function captureQueryUsageBaseline(ctx, session) {
  try {
    return ctx.snapshotUsage(session.getSessionStats());
  } catch {
    return void 0;
  }
}
function detectQueryPiError(ctx, session, turnCount) {
  if (ctx.isTerminalEmitted() || ctx.isRequestCanceled()) return;
  const stats = session.getSessionStats();
  const piError = session.state.errorMessage;
  const lastMessages = session.state.messages ?? [];
  let stopReason;
  let lastErrorMsg;
  if (lastMessages.length > 0) {
    const lastMsg = lastMessages[lastMessages.length - 1];
    if (lastMsg.role === "assistant") {
      stopReason = lastMsg.stopReason;
      lastErrorMsg = lastMsg.errorMessage;
    }
  }
  const decision = ctx.classifyCompletion({
    piError,
    stopReason,
    lastErrorMsg,
    zeroTokens: stats.tokens.input === 0 && stats.tokens.output === 0 && stats.cost === 0,
    turnCount,
    assistantMessages: stats.assistantMessages
  });
  if (decision.errorMessage) {
    ctx.log("query PI SDK error: rid=".concat(ctx.reqId, " stopReason=").concat(stopReason ?? "unknown", " ").concat(decision.errorMessage));
    ctx.emitTerminalOnce({ event: "error", message: ctx.redact(decision.errorMessage) });
  } else if (decision.intentionalAbort) {
    ctx.emitTerminalOnce({ event: "error", message: ctx.redact("request canceled") });
  }
}
function emitQueryResultTerminal(ctx, session, params) {
  if (ctx.isTerminalEmitted() || ctx.isRequestCanceled()) return;
  const stats = session.getSessionStats();
  const content = session.getLastAssistantText() ?? "";
  const executionMetrics = ctx.computeExecutionMetrics(params.usageBefore, ctx.snapshotUsage(stats), params.turnCount);
  ctx.emitTerminalOnce({
    event: "result",
    content,
    cost_usd: stats.cost,
    session_id: params.sessionId,
    session_file: session.sessionFile,
    duration_ms: Date.now() - params.startedAt,
    num_turns: params.turnCount || stats.assistantMessages,
    input_tokens: stats.tokens.input,
    output_tokens: stats.tokens.output,
    ...executionMetrics ? { execution_metrics: executionMetrics } : {}
  });
  const currentCs = ctx.lookupChatSession();
  if (currentCs?.owner === ctx.sessionOwner) {
    ctx.startIdleTimer(currentCs, ctx.chatKey);
  }
}

// query-events.ts
function attachQueryEventMonitor(ctx, session) {
  const state = {
    // Seeded now so the initial silence window is covered even if turn_start is missed.
    lastEventTime: Date.now(),
    turnStartedAt: Date.now(),
    turnFirstChunkSeen: false,
    compactionStartAt: void 0,
    compactionEndObserved: false,
    stallSteerSent: false,
    stallUrgentSent: false,
    toolSlowWarnedFor: null,
    healthTimer: void 0
  };
  const rawUnsub = session.subscribe(createSubscriptionListener(ctx, state));
  state.healthTimer = startHealthMonitor(ctx, session, state);
  return {
    // Subscription outlives this request (stays for steer/followUp); tearing
    // it down must also drop request-local telemetry captured by its closure.
    unsubscribe: () => {
      ctx.toolDurations.clear();
      state.compactionStartAt = void 0;
      state.compactionEndObserved = false;
      rawUnsub();
    },
    dispose: () => {
      if (state.healthTimer) clearInterval(state.healthTimer);
      ctx.toolDurations.clear();
      state.compactionStartAt = void 0;
    }
  };
}
function createSubscriptionListener(ctx, state) {
  return (event) => {
    try {
      if (ctx.isTerminalEmitted()) return;
      const sdkEvent = event;
      const rid = ctx.resolveCurrentRequestID();
      const eReq = (obj) => ctx.emit({ ...obj, request_id: rid });
      dispatchSdkEvent(ctx, state, sdkEvent, rid, eReq);
    } catch (err) {
      ctx.log("malformed SDK event ignored: ".concat(err instanceof Error ? err.message : String(err)));
    }
  };
}
function dispatchSdkEvent(ctx, state, sdkEvent, rid, eReq) {
  switch (sdkEvent?.type) {
    case "message_update":
      handleMessageUpdate(ctx, state, sdkEvent, eReq);
      break;
    case "tool_execution_start":
      handleToolExecutionStart(ctx, state, sdkEvent, rid, eReq);
      break;
    case "tool_execution_end":
      handleToolExecutionEnd(ctx, state, sdkEvent, eReq);
      break;
    case "agent_start":
      eReq({ event: "agent_start" });
      break;
    case "agent_end":
      eReq({ event: "agent_end" });
      break;
    case "turn_start":
      state.turnStartedAt = Date.now();
      state.turnFirstChunkSeen = false;
      eReq({ event: "turn_start" });
      break;
    case "turn_end":
      ctx.onTurnEnd();
      eReq({ event: "turn_end" });
      break;
    case "auto_retry_start":
      eReq({
        event: "auto_retry_start",
        attempt: ctx.boundedCounter(sdkEvent.attempt),
        max_attempts: ctx.boundedCounter(sdkEvent.maxAttempts),
        error: ctx.safeLabel(sdkEvent.errorMessage, "unknown")
      });
      break;
    case "auto_retry_end":
      eReq({
        event: "auto_retry_end",
        success: sdkEvent.success === true,
        attempt: ctx.boundedCounter(sdkEvent.attempt),
        error: ctx.safeLabel(sdkEvent.finalError, "unknown")
      });
      break;
    case "compaction_start":
      handleCompactionStart(ctx, state, sdkEvent, eReq);
      break;
    case "compaction_end":
      handleCompactionEnd(ctx, state, sdkEvent, eReq);
      break;
    default:
      break;
  }
}
function handleMessageUpdate(ctx, state, sdkEvent, eReq) {
  state.lastEventTime = Date.now();
  markFirstChunk(ctx, state);
  const update = sdkEvent.assistantMessageEvent;
  if (update?.type === "text_delta" && typeof update.delta === "string") {
    eReq({ event: "assistant", text: ctx.sanitizeBridgeText(update.delta, ctx.maxEventTextRunes) });
  }
}
function handleToolExecutionStart(ctx, state, sdkEvent, rid, eReq) {
  state.lastEventTime = Date.now();
  markFirstChunk(ctx, state);
  const safeName = ctx.safeLabel(sdkEvent.toolName, "tool");
  const safeID = ctx.toolDurations.start(sdkEvent.toolCallId, Date.now(), safeName);
  ctx.log("tool: ".concat(safeName, " id=").concat(safeID, " rid=").concat(rid));
  eReq({ event: "tool_use", id: safeID, tool_call_id: safeID, name: safeName, input: ctx.sanitizeToolInput(sdkEvent.args) });
}
function handleToolExecutionEnd(ctx, state, sdkEvent, eReq) {
  state.lastEventTime = Date.now();
  markFirstChunk(ctx, state);
  const pair = ctx.toolDurations.endWithID(sdkEvent.toolCallId);
  const safeID = pair?.toolCallID ?? ctx.safeToolCallID(sdkEvent.toolCallId);
  eReq({
    event: "tool_result",
    content: ctx.textFromContent(sdkEvent.result?.content),
    tool_call_id: safeID,
    ...pair ? { duration_measured: true, duration_ms: pair.durationMs } : {}
  });
}
function handleCompactionStart(ctx, state, sdkEvent, eReq) {
  if (state.compactionStartAt === void 0) {
    state.compactionStartAt = Date.now();
    state.compactionEndObserved = false;
    eReq({ event: "compaction_start", reason: ctx.compactionReason(sdkEvent.reason) });
  }
}
function handleCompactionEnd(ctx, state, sdkEvent, eReq) {
  if (state.compactionEndObserved) return;
  state.compactionEndObserved = true;
  const result = sdkEvent.result;
  const tokensBefore = ctx.boundedCounter(result?.tokensBefore) ?? 0;
  const tokensAfter = ctx.boundedCounter(result?.estimatedTokensAfter);
  const durationMs = ctx.measuredElapsed(state.compactionStartAt);
  state.compactionStartAt = void 0;
  eReq(ctx.compactionEndPayload({
    reason: ctx.compactionReason(sdkEvent.reason),
    tokensBefore,
    success: !!result && sdkEvent.aborted !== true && typeof sdkEvent.errorMessage !== "string",
    errored: !result || sdkEvent.aborted === true || typeof sdkEvent.errorMessage === "string",
    tokensAfter,
    durationMs
  }));
}
function markFirstChunk(ctx, state) {
  if (state.turnFirstChunkSeen) return;
  state.turnFirstChunkSeen = true;
  if (state.turnStartedAt !== void 0) {
    const waited = ctx.measuredElapsed(state.turnStartedAt, Date.now());
    if (waited !== void 0 && waited >= 1e3) {
      ctx.log("provider first chunk after ".concat(Math.round(waited / 1e3), "s (rid=").concat(ctx.requestID, ")"));
    }
  }
}
function startHealthMonitor(ctx, session, state) {
  return setInterval(() => {
    if (ctx.isTerminalEmitted() || ctx.isCanceled()) {
      clearInterval(state.healthTimer);
      return;
    }
    const now = Date.now();
    const silent = now - state.lastEventTime;
    const inflight = ctx.toolDurations.inflight(now);
    const inflightID = inflight?.toolCallID ?? null;
    const awaitingFirstChunk = state.turnStartedAt !== void 0 && !state.turnFirstChunkSeen;
    if (state.toolSlowWarnedFor !== null && state.toolSlowWarnedFor !== inflightID) {
      state.toolSlowWarnedFor = null;
    }
    if (silent < 3e4 || inflight || awaitingFirstChunk) {
      state.stallSteerSent = false;
      state.stallUrgentSent = false;
    }
    if (silent >= 3e4 && !inflight) {
      ctx.log(
        awaitingFirstChunk ? "provider wait: no first chunk yet after ".concat(Math.round(silent / 1e3), "s (rid=").concat(ctx.requestID, ")") : "streaming stall: no PI SDK events for ".concat(Math.round(silent / 1e3), "s (rid=").concat(ctx.requestID, ")")
      );
    }
    const decision = healthDecisionFor({
      silentMs: silent,
      inflight,
      awaitingFirstChunk,
      stallWarningSent: state.stallSteerSent,
      stallUrgentSent: state.stallUrgentSent,
      toolSlowWarned: state.toolSlowWarnedFor !== null
    });
    applyHealthDecision(ctx, session, state, decision, silent, inflight);
  }, HEALTH_TICK_MS);
}
function applyHealthDecision(ctx, session, state, decision, silent, inflight) {
  const emitFixed = (obj) => ctx.emit({ ...obj, request_id: ctx.requestID });
  if (decision.toolRunning) {
    emitFixed({
      event: "tool_running",
      tool_call_id: decision.toolRunning.toolCallID,
      name: decision.toolRunning.name,
      elapsed_ms: ctx.clampElapsedMs(decision.toolRunning.elapsedMs),
      source: "bridge_health"
    });
  }
  if (decision.providerWaitMs !== void 0) {
    emitFixed({ event: "provider_wait", elapsed_ms: ctx.clampElapsedMs(decision.providerWaitMs), source: "bridge_health" });
  }
  if (decision.toolSlow && inflight) {
    state.toolSlowWarnedFor = inflight.toolCallID;
    ctx.log("tool slow: ".concat(inflight.name, " running for ").concat(Math.round(inflight.elapsedMs / 1e3), "s (rid=").concat(ctx.requestID, ")"));
    emitFixed({
      event: "tool_slow",
      tool_call_id: inflight.toolCallID,
      name: inflight.name,
      elapsed_ms: ctx.clampElapsedMs(inflight.elapsedMs),
      source: "bridge_health"
    });
  }
  if (decision.stall === "warning") {
    state.stallSteerSent = true;
    emitFixed({ event: "stall", severity: "warning", silent_ms: silent, source: "bridge_health" });
  }
  if (decision.stall === "urgent") {
    state.stallUrgentSent = true;
    emitFixed({ event: "stall", severity: "urgent", silent_ms: silent, source: "bridge_health" });
  }
  if (decision.steer === "warning") {
    sendStallSteer(ctx, session, "warning", silent);
  }
  if (decision.steer === "urgent") {
    sendStallSteer(ctx, session, "urgent", silent);
  }
}
var STALL_STEER_WARNING_PROMPT = "Continue please. You have been silent for over a minute. If you have finished your current task, present your findings.";
var STALL_STEER_URGENT_PROMPT = "You have been silent for over 2 minutes. Stop your current activity and present a summary of what you have done so far.";
function sendStallSteer(ctx, session, severity, silent) {
  const prompt = severity === "urgent" ? STALL_STEER_URGENT_PROMPT : STALL_STEER_WARNING_PROMPT;
  const label = severity === "urgent" ? "stall urgent steer" : "stall steer";
  const emitFixed = (obj) => ctx.emit({ ...obj, request_id: ctx.requestID });
  try {
    session.steer(prompt).then(() => {
      emitFixed({ event: "steer", severity, silent_ms: silent, source: "bridge_health" });
      ctx.log("".concat(label, " sent at ").concat(Math.round(silent / 1e3), "s (rid=").concat(ctx.requestID, ")"));
    }).catch((err) => {
      ctx.log("".concat(label, " failed: ").concat(err instanceof Error ? err.message : String(err)));
    });
  } catch (err) {
    ctx.log("".concat(label, " failed (sync): ").concat(err instanceof Error ? err.message : String(err)));
  }
}
var TOOL_SLOW_WARN_MS = 10 * 60 * 1e3;
var HEALTH_TICK_MS = 15e3;
var PROVIDER_WAIT_TICK_MS = 15e3;
function healthDecisionFor(input) {
  const out = {};
  const { inflight, silentMs } = input;
  if (inflight) {
    out.toolRunning = inflight;
    if (inflight.elapsedMs >= TOOL_SLOW_WARN_MS && !input.toolSlowWarned) {
      out.toolSlow = true;
    }
    return out;
  }
  if (input.awaitingFirstChunk) {
    if (silentMs >= PROVIDER_WAIT_TICK_MS) {
      out.providerWaitMs = silentMs;
    }
    return out;
  }
  if (silentMs >= 6e4 && !input.stallWarningSent) {
    out.stall = "warning";
    out.steer = "warning";
  }
  if (silentMs >= 12e4 && !input.stallUrgentSent) {
    out.stall = "urgent";
    out.steer = "urgent";
  }
  return out;
}
function stallTelemetryFor(silentMs, warningSent, urgentSent) {
  const decision = healthDecisionFor({
    silentMs,
    inflight: null,
    awaitingFirstChunk: false,
    stallWarningSent: warningSent,
    stallUrgentSent: urgentSent,
    toolSlowWarned: true
  });
  const out = {};
  if (decision.stall) out.stall = decision.stall;
  if (decision.steer) out.steer = decision.steer;
  return out;
}

// query-session.ts
var EXPECTED_EXTENSION_TOOLS = ["web_search", "fetch_content", "memory_query", "memory_write_page"];
function createQuerySessionContext(inputs) {
  const { claimChatOwner, ...rest } = inputs;
  return { ...rest, sessionOwner: claimChatOwner(rest.chatKey) };
}
async function ensureQuerySessionOwned(ctx, session) {
  if (!ctx.isRequestCanceled() && ctx.ownsChat()) return;
  if (session) await ctx.disposeSession(session);
  throw new Error("request canceled");
}
function releaseQueryChatOwnership(ctx) {
  if (!ctx.hasChatSession() && ctx.ownsChat()) {
    ctx.deleteChatOwner();
  }
}
async function waitForQueryExtensionTools(ctx, session, effectiveToolNames) {
  const expectedExtensionTools = EXPECTED_EXTENSION_TOOLS.filter((name) => effectiveToolNames.includes(name));
  const piActive = await ctx.waitForTools(session, expectedExtensionTools);
  await ensureQuerySessionOwned(ctx, session);
  const missingExtensionTools = expectedExtensionTools.filter(
    (name) => !piActive.includes(name)
  );
  if (missingExtensionTools.length > 0) {
    ctx.log(
      "extension tools missing after wait \u2014 rid=".concat(ctx.reqId, " missing=[").concat(missingExtensionTools.join(","), "] registered=[").concat(piActive.join(","), "]")
    );
  }
  const hasMcpProxy = effectiveToolNames.includes("mcp");
  const hasWebSearch = effectiveToolNames.includes("web_search");
  const profile = ctx.options?.security?.profile ?? "none";
  ctx.log(
    "session tools \u2014 rid=".concat(ctx.reqId, " profile=").concat(profile, " ") + "active=[".concat(effectiveToolNames.join(","), "] ") + "pi_active=[".concat(piActive.join(","), "] ") + "mcp_proxy=".concat(hasMcpProxy ? "on" : "off", " web_search=").concat(hasWebSearch ? "on" : "off")
  );
}
function emitQuerySessionSystemEvent(ctx, session, sessionId, effectiveToolNames) {
  ctx.emitReq({
    event: "system",
    session_id: sessionId,
    session_file: session.sessionFile,
    tools: effectiveToolNames,
    model: session.model ? "".concat(session.model.provider, "/").concat(session.model.id) : ""
  });
}
async function prepareQuerySession(ctx) {
  await ctx.cleanupChat();
  await ensureQuerySessionOwned(ctx);
  const effectiveToolNames = ctx.translateTools(ctx.options?.allowed_tools, ctx.options?.disallowed_tools) ?? [];
  const created = await ctx.binding.createSession(() => ctx.createPiSession(ctx.options));
  const session = created.session;
  ctx.trackedSession = session;
  await ensureQuerySessionOwned(ctx, session);
  await ctx.binding.bindSession(session);
  await ensureQuerySessionOwned(ctx, session);
  ctx.rememberSessionInfo(session.sessionId, session.sessionFile);
  await waitForQueryExtensionTools(ctx, session, effectiveToolNames);
  emitQuerySessionSystemEvent(ctx, session, session.sessionId, effectiveToolNames);
  return { session, sessionId: session.sessionId };
}
async function publishQuerySession(ctx, prepared, unsubPersistent) {
  let unsubHook;
  if (ctx.options?.security?.enabled) {
    unsubHook = ctx.installSecurityHook(prepared.session, ctx.options.security, ctx.options.cron_cli_path, ctx.options.soft_rules_enforced);
  }
  const chatSession = {
    session: prepared.session,
    owner: ctx.sessionOwner,
    sessionId: prepared.sessionId,
    sessionFile: prepared.session.sessionFile,
    currentReqId: ctx.reqId,
    cwd: ctx.options?.cwd || process.cwd(),
    unsubPersistent,
    unsubHook,
    createdAt: Date.now()
  };
  if (!ctx.registerChatSession(chatSession)) {
    await ctx.disposeSession(prepared.session);
    throw new Error("request canceled");
  }
  if (ctx.isRequestCanceled() || !ctx.ownsChat()) {
    const current = ctx.lookupChatSession();
    if (current?.session === prepared.session && current.owner === ctx.sessionOwner) {
      await ctx.cleanupChat(ctx.sessionOwner);
    } else {
      await ctx.disposeSession(prepared.session);
    }
    throw new Error("request canceled");
  }
  return chatSession;
}
async function cleanupQuerySessionFailure(ctx, session) {
  if (!session) return;
  const current = ctx.lookupChatSession();
  if (current?.session === session && current.owner === ctx.sessionOwner && ctx.ownsChat()) {
    await ctx.cleanupChat(ctx.sessionOwner);
  } else {
    await ctx.disposeSession(session);
  }
}

// query.ts
var QUERY_TIMEOUT_MS = 30 * 60 * 1e3;
function createQueryRequest(req, deps) {
  const opts = req.options;
  const reqId = req.request_id || "";
  const chatID = opts?.chat_id || opts?.security?.chat_id || 0;
  const threadID = opts?.thread_id ?? opts?.security?.thread_id ?? 0;
  const userID = opts?.user_id ?? opts?.security?.user_id ?? 0;
  deps.log(
    "query start \u2014 rid=".concat(reqId, " chat=").concat(chatID, " thread=").concat(threadID, " user=").concat(userID, " provider=").concat(opts?.provider ?? "default", " model=").concat(opts?.model ?? "default", " resume=").concat(opts?.resume ?? "none")
  );
  return {
    req,
    reqId,
    cKey: deps.chatKey(chatID, threadID, userID),
    emitReq: (event) => deps.emit({ ...event, request_id: reqId }),
    startedAt: Date.now(),
    sessionLifecycle: deps.createRequestLifecycle(),
    toolDurations: deps.createToolDurationTracker(),
    canceled: false,
    terminalEmitted: false,
    turnCount: 0,
    timeout: void 0,
    activeRequest: void 0,
    events: void 0
  };
}
function buildQuerySessionContext(request, deps) {
  const ctx = createQuerySessionContext({
    reqId: request.reqId,
    chatKey: request.cKey,
    options: request.req.options,
    binding: request.sessionLifecycle,
    log: deps.log,
    isRequestCanceled: () => request.canceled,
    ownsChat: () => deps.ownsChat(request.cKey, ctx.sessionOwner),
    createPiSession: (options) => deps.createPiSession(options),
    disposeSession: deps.disposeSession,
    cleanupChat: (expectedOwner) => deps.cleanupChat(request.cKey, expectedOwner),
    lookupChatSession: () => deps.lookupChatSession(request.cKey),
    hasChatSession: () => deps.hasChatSession(request.cKey),
    deleteChatOwner: () => {
      deps.deleteChatOwner(request.cKey);
    },
    registerChatSession: (chatState) => deps.registerChatSession(request.cKey, ctx.sessionOwner, chatState),
    rememberSessionInfo: deps.rememberSessionInfo,
    translateTools: deps.translateTools,
    waitForTools: deps.waitForTools,
    installSecurityHook: deps.installSecurityHook,
    emitReq: request.emitReq,
    claimChatOwner: deps.claimChatOwner
  });
  return ctx;
}
function registerQueryCancellation(request, deps, sessionOwner) {
  const lifecycle = deps.createCancellationLifecycle({
    emitTerminal: (event) => {
      request.terminalEmitted = true;
      request.emitReq(event);
    },
    cleanup: () => Promise.all([deps.cleanupChat(request.cKey, sessionOwner), request.sessionLifecycle.cancel()]).then(() => void 0),
    release: () => {
      if (request.activeRequest && deps.getActiveRequest(request.reqId) === request.activeRequest) {
        deps.deleteActiveRequest(request.reqId);
      }
    }
  });
  const cancelActive = async (reason) => {
    if (request.canceled) return;
    request.canceled = true;
    deps.log("query cancel \u2014 rid=".concat(request.reqId, " reason=").concat(reason));
    await lifecycle.cancel(reason);
  };
  request.activeRequest = { cancel: cancelActive, abort: lifecycle.abort };
  deps.setActiveRequest(request.reqId, request.activeRequest);
  request.timeout = setTimeout(async () => {
    deps.log("query timeout \u2014 rid=".concat(request.reqId, " no result after 30 minutes"));
    await cancelActive("query timeout: no result after 30 minutes");
  }, QUERY_TIMEOUT_MS);
  return lifecycle;
}
function buildQueryResultContext(request, deps, sessionOwner, lifecycle) {
  return {
    reqId: request.reqId,
    chatKey: request.cKey,
    prompt: request.req.prompt,
    images: request.req.options?.images,
    sessionOwner,
    log: deps.log,
    redact: deps.redact,
    isTerminalEmitted: () => request.terminalEmitted,
    isRequestCanceled: () => request.canceled,
    emitTerminalOnce: (event) => lifecycle.emitTerminalOnce(event),
    classifyCompletion: (evidence) => lifecycle.classifyCompletion(evidence),
    snapshotUsage: (stats) => deps.snapshotUsage(stats),
    computeExecutionMetrics: (before, after, turns) => deps.executionMetrics(before, after, turns),
    lookupChatSession: () => deps.lookupChatSession(request.cKey),
    startIdleTimer: (sessionState, key) => deps.startIdleTimer(sessionState, key)
  };
}
function buildQueryEventContext(request, deps) {
  return {
    requestID: request.reqId,
    emit: deps.emit,
    resolveCurrentRequestID: () => deps.safeRequestID(deps.lookupChatSession(request.cKey)?.currentReqId || request.reqId),
    isTerminalEmitted: () => request.terminalEmitted,
    isCanceled: () => request.canceled,
    onTurnEnd: () => {
      request.turnCount = Math.min(request.turnCount + 1, deps.maxCounterValue);
    },
    toolDurations: request.toolDurations,
    log: deps.log,
    sanitizeBridgeText: deps.sanitizeBridgeText,
    maxEventTextRunes: deps.maxEventTextRunes,
    safeLabel: deps.safeLabel,
    safeToolCallID: deps.safeToolCallID,
    sanitizeToolInput: deps.sanitizeToolInput,
    textFromContent: deps.textFromContent,
    boundedCounter: deps.boundedCounter,
    compactionReason: deps.compactionReason,
    compactionEndPayload: deps.compactionEndPayload,
    measuredElapsed: deps.measuredElapsed,
    clampElapsedMs: deps.clampElapsedMs
  };
}
async function executeQueryPipeline(request, sessionCtx, resultCtx, eventCtx) {
  const prepared = await prepareQuerySession(sessionCtx);
  request.events = attachQueryEventMonitor(eventCtx, prepared.session);
  await publishQuerySession(sessionCtx, prepared, request.events.unsubscribe);
  const usageBefore = captureQueryUsageBaseline(resultCtx, prepared.session);
  await sendQueryPrompt(resultCtx, prepared.session);
  detectQueryPiError(resultCtx, prepared.session, request.turnCount);
  emitQueryResultTerminal(resultCtx, prepared.session, {
    sessionId: prepared.sessionId,
    startedAt: request.startedAt,
    turnCount: request.turnCount,
    usageBefore
  });
}
async function runQuery(req, deps) {
  const request = createQueryRequest(req, deps);
  const sessionCtx = buildQuerySessionContext(request, deps);
  const sessionOwner = sessionCtx.sessionOwner;
  const lifecycle = registerQueryCancellation(request, deps, sessionOwner);
  const resultCtx = buildQueryResultContext(request, deps, sessionOwner, lifecycle);
  const eventCtx = buildQueryEventContext(request, deps);
  try {
    await executeQueryPipeline(request, sessionCtx, resultCtx, eventCtx);
  } catch (err) {
    await cleanupQuerySessionFailure(sessionCtx, sessionCtx.trackedSession);
    if (!request.terminalEmitted) {
      deps.emitQueryFailureTerminal(lifecycle, err, (raw) => deps.log("query error: rid=".concat(request.reqId, " ").concat(raw)));
    }
  } finally {
    if (request.timeout) clearTimeout(request.timeout);
    request.events?.dispose();
    if (deps.getActiveRequest(request.reqId) === request.activeRequest) deps.deleteActiveRequest(request.reqId);
    request.sessionLifecycle.markSessionCreationComplete();
    releaseQueryChatOwnership(sessionCtx);
  }
}

// index.ts
var MAX_SESSION_CACHE = 256;
var sessionByID = /* @__PURE__ */ new Map();
var lastSessionID = "";
var activeRequests = /* @__PURE__ */ new Map();
var chatSessions = /* @__PURE__ */ new Map();
var chatSessionOwners = /* @__PURE__ */ new Map();
function registerSessionIfOwner(owners, sessions, key, owner, session) {
  if (owners.get(key) !== owner) return false;
  sessions.set(key, session);
  return true;
}
function removeSessionIfOwner(owners, sessions, key, owner) {
  if (owners.get(key) !== owner) return void 0;
  const session = sessions.get(key);
  if (session === void 0) return void 0;
  sessions.delete(key);
  return session;
}
var pendingChatCleanups = /* @__PURE__ */ new Map();
function claimChatSessionOwner(key) {
  const owner = Symbol("chat-session:".concat(key));
  chatSessionOwners.set(key, owner);
  return owner;
}
function ownsChatSession(key, owner) {
  return chatSessionOwners.get(key) === owner;
}
var bridgeSessionLifecycles = /* @__PURE__ */ new WeakMap();
function bridgeSessionLifecycleFor(session) {
  const existing = bridgeSessionLifecycles.get(session);
  if (existing) return existing;
  const lifecycle = {
    extensionRuntimeLoaded: false,
    extensionActivationStarted: false,
    bindingCompleted: false
  };
  bridgeSessionLifecycles.set(session, lifecycle);
  return lifecycle;
}
function markBridgeSessionExtensionRuntimeLoaded(session) {
  bridgeSessionLifecycleFor(session).extensionRuntimeLoaded = true;
}
async function disposeBridgeSession(session) {
  const lifecycle = bridgeSessionLifecycleFor(session);
  if (!lifecycle.teardownPromise) {
    lifecycle.teardownPromise = Promise.resolve().then(async () => {
      if (lifecycle.extensionRuntimeLoaded || lifecycle.extensionActivationStarted) {
        try {
          await session.extensionRunner.emit({ type: "session_shutdown", reason: "quit" });
        } catch (err) {
          redactedLog(
            "session teardown: session_shutdown failed: ".concat(err instanceof Error ? err.message : String(err))
          );
        }
      }
      try {
        session.dispose();
      } catch (err) {
        redactedLog(
          "session teardown: dispose failed: ".concat(err instanceof Error ? err.message : String(err))
        );
      }
    });
  }
  await lifecycle.teardownPromise;
}
function chatKey(chatID, threadID, userID = 0) {
  return "".concat(chatID, ":").concat(threadID, ":").concat(userID);
}
function cleanupChatSession(key, expectedOwner) {
  const cs = chatSessions.get(key);
  if (expectedOwner && cs && cs.owner !== expectedOwner) return Promise.resolve();
  const pending = pendingChatCleanups.get(key);
  if (pending) {
    if (expectedOwner && pending.owner !== expectedOwner) {
      if (!cs) return Promise.resolve();
      return pending.promise.then(() => cleanupChatSession(key, expectedOwner));
    }
    if (!expectedOwner && cs && pending.owner !== cs.owner) {
      return pending.promise.then(() => cleanupChatSession(key));
    }
    return pending.promise;
  }
  if (!cs) return Promise.resolve();
  if (expectedOwner && cs.owner !== expectedOwner) return Promise.resolve();
  if (expectedOwner) {
    if (!removeSessionIfOwner(chatSessionOwners, chatSessions, key, expectedOwner)) {
      return Promise.resolve();
    }
  } else {
    chatSessions.delete(key);
  }
  if (chatSessionOwners.get(key) === cs.owner) chatSessionOwners.delete(key);
  const cleanup = Promise.resolve().then(async () => {
    clearTimeout(cs.idleTimer);
    try {
      cs.unsubPersistent();
    } catch {
    }
    try {
      if (cs.unsubHook) cs.unsubHook();
    } catch {
    }
    await disposeBridgeSession(cs.session);
  });
  pendingChatCleanups.set(key, { owner: cs.owner, promise: cleanup });
  void cleanup.then(
    () => {
      if (pendingChatCleanups.get(key)?.promise === cleanup) pendingChatCleanups.delete(key);
    },
    () => {
      if (pendingChatCleanups.get(key)?.promise === cleanup) pendingChatCleanups.delete(key);
    }
  );
  return cleanup;
}
function startIdleTimer(cs, key) {
  clearTimeout(cs.idleTimer);
  cs.idleTimer = setTimeout(async () => {
    log("idle timeout: cleaning up session ".concat(cs.sessionId, " for chat ").concat(key));
    await cleanupChatSession(key, cs.owner);
  }, 30 * 60 * 1e3);
}
function rememberSession(id, lookup2) {
  if (sessionByID.has(id)) sessionByID.delete(id);
  sessionByID.set(id, lookup2);
  while (sessionByID.size > MAX_SESSION_CACHE) {
    const oldest = sessionByID.keys().next().value;
    if (oldest === void 0) break;
    sessionByID.delete(oldest);
  }
}
var MAX_BRIDGE_LOG_RUNES = 2048;
var MAX_REQUEST_ID_RUNES = 128;
var MAX_TELEMETRY_LABEL_RUNES = 128;
var MAX_EVENT_TEXT_RUNES = 16 * 1024;
var MAX_RESULT_CONTENT_RUNES = 256 * 1024;
var MAX_EVENT_VALUE_RUNES = 2048;
var MAX_OUT_EVENT_BYTES = 320 * 1024;
var MAX_BRIDGE_REQUEST_BYTES = 256 * 1024;
var MAX_TOOL_INPUT_DEPTH = 3;
var MAX_TOOL_INPUT_KEYS = 32;
var MAX_TOOL_INPUT_ITEMS = 16;
var MAX_COUNTER_VALUE = 1e8;
var MAX_DURATION_MS = 24 * 60 * 60 * 1e3;
function truncateBridgeRunes(value, maxRunes) {
  if (maxRunes <= 0) return "";
  const runes = Array.from(value);
  return runes.length <= maxRunes ? value : runes.slice(0, maxRunes).join("");
}
function removeBridgeControls(value) {
  return Array.from(value).filter((r) => {
    const code = r.codePointAt(0) ?? 0;
    if (code === 9 || code === 10 || code === 13) return true;
    return code >= 32 && code !== 127 && (code < 128 || code > 159);
  }).join("");
}
function sanitizeBridgeText(value, maxRunes) {
  const raw = typeof value === "string" ? value : String(value ?? "");
  return truncateBridgeRunes(removeBridgeControls(redactSDKError(raw)), maxRunes);
}
function safeRequestID(value) {
  if (typeof value !== "string" || value.length === 0 || value.length > MAX_REQUEST_ID_RUNES) return "";
  return /^[A-Za-z0-9][A-Za-z0-9._:-]*$/.test(value) ? value : "";
}
var BRIDGE_COMMANDS = /* @__PURE__ */ new Set([
  "query",
  "ping",
  "cancel",
  "list-models",
  "steer",
  "follow-up",
  "abort",
  "get-state",
  "get-session-stats",
  "get-session-history",
  "compact-session",
  "rotate-session"
]);
function validateBridgeRequest(value) {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return { ok: false, error: "request must be an object" };
  }
  const raw = value;
  const requestID = safeRequestID(raw.request_id);
  if (!requestID) return { ok: false, error: "missing or invalid 'request_id'" };
  if (typeof raw.command !== "string" || !BRIDGE_COMMANDS.has(raw.command)) {
    return { ok: false, error: "missing or invalid 'command' field" };
  }
  if (raw.target_request_id !== void 0 && !safeRequestID(raw.target_request_id)) {
    return { ok: false, error: "invalid 'target_request_id'" };
  }
  if (raw.prompt !== void 0 && typeof raw.prompt !== "string") {
    return { ok: false, error: "'prompt' must be a string" };
  }
  if (raw.options !== void 0 && (typeof raw.options !== "object" || raw.options === null || Array.isArray(raw.options))) {
    return { ok: false, error: "'options' must be an object" };
  }
  if (raw.refresh !== void 0 && typeof raw.refresh !== "boolean") {
    return { ok: false, error: "'refresh' must be a boolean" };
  }
  const command = raw.command;
  if ((command === "query" || command === "steer" || command === "follow-up") && (typeof raw.prompt !== "string" || raw.prompt.length === 0)) {
    return { ok: false, error: "missing 'prompt' field for ".concat(command, " command") };
  }
  if (!safeRequestID(raw.target_request_id) && ["cancel", "abort"].includes(command)) {
    return { ok: false, error: "missing or invalid 'target_request_id' for ".concat(command, " command") };
  }
  return {
    ok: true,
    request: { ...raw, command, request_id: requestID }
  };
}
function toolCallKey(value) {
  if (value === null || value === void 0) return void 0;
  if (typeof value === "string") return "s:".concat(sanitizeBridgeText(value, MAX_TELEMETRY_LABEL_RUNES));
  if (typeof value === "number" || typeof value === "boolean" || typeof value === "bigint") {
    return "".concat(typeof value, ":").concat(String(value));
  }
  return "opaque_tool_id";
}
function safeToolCallID(value) {
  const digest = createHash("sha256").update(toolCallKey(value) ?? "missing_tool_id").digest("hex").slice(0, 20);
  return "tool-".concat(digest);
}
function safeLabel(value, fallback) {
  const label = sanitizeBridgeText(value, MAX_TELEMETRY_LABEL_RUNES).trim();
  return label || fallback;
}
function boundedCounter(value) {
  if (typeof value !== "number" || !Number.isFinite(value) || !Number.isSafeInteger(value)) return void 0;
  if (value < 0) return 0;
  return Math.min(value, MAX_COUNTER_VALUE);
}
function nonNegativeFiniteNumber(value) {
  return typeof value === "number" && Number.isFinite(value) && value >= 0;
}
function snapshotSessionUsage(stats) {
  if (!stats || typeof stats !== "object") return void 0;
  const tokens = stats.tokens;
  if (!tokens || typeof tokens !== "object") return void 0;
  if (!nonNegativeFiniteNumber(tokens.input) || !nonNegativeFiniteNumber(tokens.output) || !nonNegativeFiniteNumber(stats.assistantMessages)) {
    return void 0;
  }
  return {
    input: tokens.input,
    output: tokens.output,
    assistantMessages: stats.assistantMessages
  };
}
function executionMetricsForRequest(before, after, turnCount) {
  if (!before || !after) return void 0;
  const inputDelta = after.input - before.input;
  const outputDelta = after.output - before.output;
  const assistantDelta = after.assistantMessages - before.assistantMessages;
  if (!Number.isFinite(inputDelta) || !Number.isFinite(outputDelta) || !Number.isFinite(assistantDelta) || inputDelta < 0 || outputDelta < 0 || assistantDelta < 0) {
    return void 0;
  }
  const rawTurns = turnCount > 0 ? turnCount : assistantDelta;
  if (!Number.isFinite(rawTurns) || rawTurns < 0) return void 0;
  return {
    version: 1,
    input_tokens: Math.min(Math.trunc(inputDelta), MAX_COUNTER_VALUE),
    output_tokens: Math.min(Math.trunc(outputDelta), MAX_COUNTER_VALUE),
    turns: Math.min(Math.trunc(rawTurns), MAX_COUNTER_VALUE)
  };
}
function boundedDuration(value) {
  if (typeof value !== "number" || !Number.isFinite(value) || !Number.isSafeInteger(value)) return void 0;
  if (value < 0 || value > MAX_DURATION_MS) return void 0;
  return value;
}
function boundedElapsedMs(value) {
  if (!Number.isFinite(value) || value < 0) return 0;
  return Math.min(Math.round(value), MAX_DURATION_MS);
}
function sanitizeToolInput(value, depth = 0) {
  if (depth >= MAX_TOOL_INPUT_DEPTH) return "[input_depth_limit]";
  if (value === null || typeof value === "boolean") return value;
  if (typeof value === "number") return Number.isFinite(value) ? value : "[invalid_number]";
  if (typeof value === "string") return sanitizeBridgeText(value, MAX_EVENT_VALUE_RUNES);
  if (Array.isArray(value)) {
    return value.slice(0, MAX_TOOL_INPUT_ITEMS).map((item) => sanitizeToolInput(item, depth + 1));
  }
  if (typeof value === "object") {
    const out = {};
    let count = 0;
    for (const key in value) {
      if (!Object.prototype.hasOwnProperty.call(value, key)) continue;
      if (count++ >= MAX_TOOL_INPUT_KEYS) break;
      const item = value[key];
      const safeKey = sanitizeBridgeText(key, MAX_TELEMETRY_LABEL_RUNES);
      if (safeKey) out[safeKey] = sanitizeToolInput(item, depth + 1);
    }
    return out;
  }
  return "[unsupported_input]";
}
function sanitizeOutValue(value, depth = 0) {
  if (depth >= 3) return "[value_depth_limit]";
  if (typeof value === "string") return sanitizeBridgeText(value, MAX_EVENT_VALUE_RUNES);
  if (value === null || typeof value === "boolean") return value;
  if (typeof value === "number") return Number.isFinite(value) ? value : 0;
  if (Array.isArray(value)) {
    return value.slice(0, MAX_TOOL_INPUT_ITEMS).map((item) => sanitizeOutValue(item, depth + 1));
  }
  if (typeof value === "object") {
    const out = {};
    let count = 0;
    for (const key in value) {
      if (!Object.prototype.hasOwnProperty.call(value, key)) continue;
      if (count++ >= MAX_TOOL_INPUT_KEYS) break;
      const item = value[key];
      const safeKey = sanitizeBridgeText(key, MAX_TELEMETRY_LABEL_RUNES);
      if (safeKey) out[safeKey] = sanitizeOutValue(item, depth + 1);
    }
    return out;
  }
  return "[unsupported_value]";
}
function sanitizeOutEvent(obj) {
  const event = safeLabel(obj.event, "unknown");
  const out = { event };
  const requestID = safeRequestID(obj.request_id);
  if (requestID) out.request_id = requestID;
  let fieldCount = 0;
  for (const key in obj) {
    if (!Object.prototype.hasOwnProperty.call(obj, key)) continue;
    const value = obj[key];
    if (key === "event" || key === "request_id" || key === "timestamp") continue;
    if (fieldCount++ >= MAX_TOOL_INPUT_KEYS) break;
    if (key === "content" || key === "text" || key === "message") {
      const limit = event === "result" && key === "content" ? MAX_RESULT_CONTENT_RUNES : MAX_EVENT_TEXT_RUNES;
      out[key] = sanitizeBridgeText(value, limit);
    } else if (key === "input") {
      out[key] = sanitizeToolInput(value);
    } else if (key === "name" || key === "tool_name") {
      out[key] = safeLabel(value, "tool");
    } else if (key === "id" || key === "tool_call_id") {
      out[key] = safeToolCallID(value);
    } else if (key === "error") {
      out[key] = safeLabel(value, "unknown");
    } else if (key === "reason") {
      out[key] = compactionReason(value);
    } else if (key === "source") {
      out[key] = value === "bridge_health" ? "bridge_health" : "unknown";
    } else if (key === "severity") {
      out[key] = value === "warning" || value === "urgent" ? value : "unknown";
    } else if (key === "error_class") {
      out[key] = value === "compaction_error" ? value : "unknown";
    } else if (key === "follow_up_status") {
      if (value === "queued" || value === "no_active_session") out[key] = value;
    } else if (key === "code") {
      if (value === SESSION_RESUME_MISSING) out[key] = value;
    } else {
      out[key] = sanitizeOutValue(value);
    }
  }
  return out;
}
function serializedByteLength(value) {
  return Buffer.byteLength(value, "utf8");
}
var StdoutEmissionBudget = class {
  constructor(maxActiveStreams = 32, maxAggregateBytes = 2 * 1024 * 1024, maxPerStreamBytes = 512 * 1024, reservedTerminalBytes = MAX_OUT_EVENT_BYTES) {
    this.maxActiveStreams = maxActiveStreams;
    this.maxAggregateBytes = maxAggregateBytes;
    this.maxPerStreamBytes = maxPerStreamBytes;
    this.reservedTerminalBytes = reservedTerminalBytes;
  }
  maxActiveStreams;
  maxAggregateBytes;
  maxPerStreamBytes;
  reservedTerminalBytes;
  streams = /* @__PURE__ */ new Map();
  aggregateBytes = 0;
  backpressured = false;
  pendingBytes = 0;
  drainAttached = false;
  register(requestID) {
    if (this.streams.has(requestID)) return true;
    if (this.streams.size >= this.maxActiveStreams) return false;
    this.streams.set(requestID, { bytes: 0, owner: Symbol(requestID) });
    return true;
  }
  begin(requestID) {
    const current = this.streams.get(requestID);
    if (current !== void 0) this.aggregateBytes = Math.max(0, this.aggregateBytes - current.bytes);
    else if (this.streams.size >= this.maxActiveStreams) return void 0;
    const owner = Symbol(requestID);
    this.streams.set(requestID, { bytes: 0, owner });
    return owner;
  }
  release(requestID) {
    const entry = this.streams.get(requestID);
    if (entry === void 0) return;
    this.streams.delete(requestID);
    this.aggregateBytes = Math.max(0, this.aggregateBytes - entry.bytes);
  }
  markBackpressure(bytes) {
    this.backpressured = true;
    this.pendingBytes += bytes;
    if (this.drainAttached) return;
    this.drainAttached = true;
    process.stdout.once("drain", () => {
      this.pendingBytes = 0;
      this.backpressured = false;
      this.drainAttached = false;
    });
  }
  /** Write one already-serialized line, returning false when a non-terminal
   * event was bounded/dropped. Terminal events always use the reserved path. */
  write(line, requestID, terminal) {
    const bytes = serializedByteLength(line);
    if (bytes > MAX_OUT_EVENT_BYTES) return false;
    if (!terminal) {
      const entry = this.streams.get(requestID);
      if (entry === void 0 || this.backpressured) return false;
      if (entry.bytes + bytes > this.maxPerStreamBytes) return false;
      if (this.aggregateBytes + bytes > this.maxAggregateBytes - this.reservedTerminalBytes) return false;
      entry.bytes += bytes;
      this.aggregateBytes += bytes;
    }
    try {
      const accepted = process.stdout.write(line);
      if (!accepted) this.markBackpressure(bytes);
      if (terminal) this.release(requestID);
      return true;
    } catch {
      const entry = this.streams.get(requestID);
      if (!terminal && entry !== void 0) {
        entry.bytes = Math.max(0, entry.bytes - bytes);
        this.aggregateBytes = Math.max(0, this.aggregateBytes - bytes);
      }
      return false;
    }
  }
  finish(requestID) {
    this.release(requestID);
  }
  finishOwned(requestID, owner) {
    if (this.streams.get(requestID)?.owner !== owner) return;
    this.release(requestID);
  }
  activeStreamCount() {
    return this.streams.size;
  }
};
var stdoutEmissionBudget = new StdoutEmissionBudget();
function serializeOutEvent(obj) {
  const sanitized = sanitizeOutEvent(obj);
  const candidate = JSON.stringify({ ...sanitized, timestamp: (/* @__PURE__ */ new Date()).toISOString() });
  if (serializedByteLength(candidate) <= MAX_OUT_EVENT_BYTES) return candidate;
  const fallback = {
    event: sanitized.event,
    ...sanitized.request_id ? { request_id: sanitized.request_id } : {},
    timestamp: (/* @__PURE__ */ new Date()).toISOString(),
    payload_truncated: true
  };
  if (sanitized.event === "result" && typeof sanitized.content === "string") {
    fallback.content = truncateBridgeRunes(sanitized.content, 4096);
  } else if (sanitized.event === "error" && typeof sanitized.message === "string") {
    fallback.message = truncateBridgeRunes(sanitized.message, 2048);
  }
  return JSON.stringify(fallback);
}
function emit(obj) {
  const line = serializeOutEvent(obj) + "\n";
  const requestID = safeRequestID(obj.request_id) || "__untracked__";
  const terminal = obj.event === "result" || obj.event === "error" || obj.event === "pong";
  if (!terminal && stdoutEmissionBudget.activeStreamCount() === 0) {
    return;
  }
  if (!stdoutEmissionBudget.write(line, requestID, terminal)) {
    if (!terminal) redactedLog("stdout emission budget dropped event=".concat(safeLabel(obj.event, "unknown")));
  }
}
function formatLogLine(msg) {
  return "[".concat((/* @__PURE__ */ new Date()).toISOString(), "] [bridge] ").concat(sanitizeBridgeText(msg, MAX_BRIDGE_LOG_RUNES));
}
function log(msg) {
  process.stderr.write(formatLogLine(msg) + "\n");
}
var ToolDurationTracker = class {
  constructor(maxEntries = 512, maxAgeMs = 2 * 60 * 60 * 1e3) {
    this.maxEntries = maxEntries;
    this.maxAgeMs = maxAgeMs;
  }
  maxEntries;
  maxAgeMs;
  starts = /* @__PURE__ */ new Map();
  start(toolCallId, now = Date.now(), label = "tool") {
    const key = toolCallKey(toolCallId);
    const safeID = safeToolCallID(toolCallId);
    if (key === void 0) return safeID;
    if (!this.starts.has(key) && this.starts.size >= this.maxEntries) {
      const oldest = this.starts.keys().next().value;
      if (oldest !== void 0) this.starts.delete(oldest);
    }
    this.starts.set(key, { safeID, label: safeLabel(label, "tool"), startedAt: now });
    return safeID;
  }
  /**
   * Returns the tool that has been open the longest (largest elapsed), or null
   * when nothing is in flight. Clock regressions skip the entry rather than
   * reporting a negative elapsed.
   */
  inflight(now = Date.now()) {
    let oldest = null;
    for (const started of this.starts.values()) {
      if (now < started.startedAt) continue;
      const elapsedMs = now - started.startedAt;
      if (oldest === null || elapsedMs > oldest.elapsedMs) {
        oldest = { toolCallID: started.safeID, name: started.label, elapsedMs };
      }
    }
    return oldest;
  }
  end(toolCallId, now = Date.now()) {
    return this.endWithID(toolCallId, now)?.durationMs;
  }
  endWithID(toolCallId, now = Date.now()) {
    const key = toolCallKey(toolCallId);
    if (key === void 0) return void 0;
    const started = this.starts.get(key);
    if (started === void 0) return void 0;
    this.starts.delete(key);
    if (now < started.startedAt) return void 0;
    return { toolCallID: started.safeID, durationMs: now - started.startedAt };
  }
  prune(now = Date.now()) {
    for (const [id, started] of this.starts) {
      if (now - started.startedAt > this.maxAgeMs) this.starts.delete(id);
    }
  }
  /**
   * Drops ALL tracked starts. Called at request teardown (finally) and when
   * the persistent subscription is unsubscribed so no tool-duration state is
   * retained by chatSessions after the request, and leaked starts can never
   * cross into a later request on the same session.
   */
  clear() {
    this.starts.clear();
  }
};
function compactionReason(raw) {
  if (typeof raw !== "string" || !raw) return "unknown";
  switch (raw.trim().toLowerCase()) {
    case "manual":
    case "user":
      return "manual";
    case "auto":
    case "automatic":
    case "system":
    case "context":
    case "context_window":
    case "threshold":
    case "overflow":
      return "automatic";
    default:
      return "unknown";
  }
}
function compactionEndPayload(args) {
  const tokensBefore = boundedCounter(args.tokensBefore) ?? 0;
  const tokensAfter = boundedCounter(args.tokensAfter);
  const durationMs = boundedDuration(args.durationMs);
  return {
    event: "compaction_end",
    reason: args.reason,
    tokens_before: tokensBefore,
    success: args.success,
    // Static enum value only — raw errorMessage never leaves the bridge.
    ...args.errored ? { error_class: "compaction_error" } : {},
    // tokens_after/delta_tokens are only present when the SDK measured
    // them; a negative delta means the context was reduced (effective) and
    // stays observable so a regression is never silently marked as success.
    ...tokensAfter !== void 0 ? { tokens_after: tokensAfter, delta_tokens: tokensAfter - tokensBefore } : {},
    // duration_measured=true is the authoritative presence marker — present
    // even when the measured duration is 0ms.
    ...durationMs !== void 0 ? { duration_measured: true, duration_ms: durationMs } : {}
  };
}
function measuredElapsed(startedAt, now = Date.now()) {
  if (startedAt === void 0) return void 0;
  const elapsed = now - startedAt;
  return elapsed >= 0 ? elapsed : void 0;
}
var BOT_TOKEN_RE = /\bbot\d{6,}(?::|%3A)[A-Za-z0-9_-]{30,}|\b\d{8,}(?::|%3A)[A-Za-z0-9_-]{35}\b/g;
function redactSDKError(msg) {
  return msg.replace(BOT_TOKEN_RE, "[TELEGRAM_TOKEN_REDACTED]").replace(/\bsk-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]").replace(/\bpk-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]").replace(/\bsk-ant-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]").replace(/\bsk-proj-[A-Za-z0-9]{20,}/g, "[API_KEY_REDACTED]").replace(/\bsk_live_[A-Za-z0-9]+/g, "[STRIPE_KEY_REDACTED]").replace(/\bsk_test_[A-Za-z0-9]+/g, "[STRIPE_KEY_REDACTED]").replace(/\bAKIA[A-Z0-9]{16}/g, "[AWS_KEY_REDACTED]").replace(/\bAIza[0-9A-Za-z_-]{35}/g, "[GCP_KEY_REDACTED]").replace(/\bghp_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]").replace(/\bgho_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]").replace(/\bghu_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]").replace(/\bghs_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]").replace(/\bghr_[A-Za-z0-9]{36}/g, "[GH_TOKEN_REDACTED]").replace(/\bgithub_pat_[0-9A-Za-z_-]+/g, "[GH_PAT_REDACTED]").replace(/\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]+/g, "[JWT_REDACTED]").replace(/-----BEGIN (OPENSSH |RSA |DSA |EC |PGP )?PRIVATE KEY-----[\s\S]*?-----END (OPENSSH |RSA |DSA |EC |PGP )?PRIVATE KEY-----/g, "[PRIVATE_KEY_BLOCK_REDACTED]").replace(/(Authorization:\s*(?:Bearer|Basic)\s+)\S+/gi, "$1[REDACTED]").replace(/\bxai-[A-Za-z0-9]{20,}/g, "[XAI_KEY_REDACTED]").replace(/\bglpat-[A-Za-z0-9_-]{20,}/g, "[GL_TOKEN_REDACTED]").replace(/\bhf_[A-Za-z0-9]{20,}/g, "[HF_TOKEN_REDACTED]").replace(/\bnpm_[A-Za-z0-9]{36}/g, "[NPM_TOKEN_REDACTED]").replace(/\bxox[bpasa]-[A-Za-z0-9-]{20,}/g, "[SLACK_TOKEN_REDACTED]").replace(/\bxapp-[A-Za-z0-9-]{20,}/g, "[SLACK_TOKEN_REDACTED]");
}
function redactedLog(msg) {
  log(baseNameSessionPaths(redactSDKError(msg)));
}
function baseNameSessionPaths(msg) {
  return msg.replace(/"\/[^"\n]*\.jsonl"|'\/[^'\n]*\.jsonl'|`\/[^`\n]*\.jsonl`/g, (m) => "".concat(m[0]).concat(m.slice(1, -1).split("/").pop()).concat(m[0])).replace(/(?<![^\s"'`])((?:[\w-]+=)?)[^\s"'`]*\/([^\s"'`/]+\.jsonl)/g, "$1$2");
}
function isBillingError(msg) {
  const lower = msg.toLowerCase();
  return lower.includes("insufficient balance") || lower.includes("insufficient credits") || lower.includes("401") && lower.includes("billing") || lower.includes("billing error");
}
function redactedCommandExcerpt(command, maxLen) {
  const redacted = redactSDKError(command);
  if (redacted.length <= maxLen) return redacted;
  return redacted.slice(0, maxLen) + "...";
}
function redactAuditPath(text) {
  return text.replace(/(?:^|[/~])\.env(?:\b|\/|$)/g, "[SENSITIVE_PATH_REDACTED]").replace(/(?:^|[/~])\.ssh(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]").replace(/(?:^|[/~])\.pi(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]").replace(/(?:^|[/~])\.aurelia\/config(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]").replace(/(?:^|[/~])\.notebooklm(?:\/|$)/g, "[SENSITIVE_PATH_REDACTED]").replace(/(?:^|[/~])\.git\/config(?:\b|\/|$)/g, "[SENSITIVE_PATH_REDACTED]");
}
function escapeUntrustedSummary(text) {
  return redactSDKError(text).replace(/<\/previous_session_summary_untrusted>/gi, "&lt;/previous_session_summary_untrusted&gt;").replace(/<previous_session_summary_untrusted>/gi, "&lt;previous_session_summary_untrusted&gt;");
}
function piAgentDir() {
  return process.env.PI_CODING_AGENT_DIR || join(homedir3(), ".pi", "agent");
}
function mapProvider(provider) {
  if (!provider) return void 0;
  const normalized = provider.trim().toLowerCase();
  const aliases = {
    kimi: "kimi-coding",
    kilo: "opencode-go",
    alibaba: "opencode-go",
    google: "google",
    anthropic: "anthropic",
    openrouter: "openrouter",
    zai: "zai",
    ollama: "ollama"
  };
  return aliases[normalized] ?? normalized;
}
function mapModelForProvider(provider, model) {
  const normalized = model.trim();
  if (provider === "kimi-coding" && (normalized === "k2.5" || normalized === "kimi-k2.5")) {
    return "kimi-for-coding";
  }
  return normalized;
}
function translateToolName(name) {
  const normalized = name.trim();
  const toolMap = {
    Read: "read",
    Write: "write",
    Edit: "edit",
    Bash: "bash",
    Grep: "grep",
    Glob: "find",
    LS: "ls",
    List: "ls",
    WebSearch: "web_search",
    WebSearchPremium: "web_search_premium",
    WebFetch: "web_search"
  };
  return toolMap[normalized] ?? normalized.toLowerCase();
}
var allBuiltinTools = [
  "read",
  "write",
  "edit",
  "bash",
  "grep",
  "find",
  "ls",
  "web_search",
  "web_search_premium"
];
var EXTENSION_UTILITY_TOOLS = [
  "mcp",
  "code_search",
  "fetch_content",
  "get_search_content"
];
function sessionToolAllowlist(opts) {
  if (opts?.security?.enabled && !opts.allowed_tools?.length) return [];
  return translateAllowedTools(opts?.allowed_tools, opts?.disallowed_tools);
}
async function waitForRegisteredTools(session, expected, timeoutMs = 5e3, pollMs = 50) {
  if (expected.length === 0) {
    return session.getAllTools().map((tool) => tool.name).sort();
  }
  const deadline = Date.now() + timeoutMs;
  let names = session.getAllTools().map((tool) => tool.name).sort();
  while (Date.now() < deadline) {
    if (expected.every((name) => names.includes(name))) return names;
    await new Promise((resolve4) => setTimeout(resolve4, pollMs));
    names = session.getAllTools().map((tool) => tool.name).sort();
  }
  return names;
}
function translateAllowedTools(allowed, disallowed) {
  const hasRestriction = allowed && allowed.length > 0 || disallowed && disallowed.length > 0;
  let result;
  if (allowed && allowed.length > 0) {
    result = [...new Set(allowed.map(translateToolName))];
  }
  if (disallowed && disallowed.length > 0) {
    const denied = new Set(disallowed.map(translateToolName));
    if (result) {
      result = result.filter((t) => !denied.has(t));
    } else {
      result = allBuiltinTools.filter((t) => !denied.has(t));
    }
  }
  if (result !== void 0) {
    const denied = new Set((disallowed ?? []).map(translateToolName));
    for (const ext of EXTENSION_UTILITY_TOOLS) {
      if (!denied.has(ext) && !result.includes(ext)) {
        result.push(ext);
      }
    }
  }
  if (!result || result.length === 0) {
    return hasRestriction ? [] : void 0;
  }
  return result;
}
var DEFAULT_SENSITIVE_PATTERNS = [
  ".env",
  ".env.*",
  "*.pem",
  "*.key",
  "id_rsa",
  "id_ed25519",
  "config.json",
  "credentials.json",
  "*.credentials",
  "service-account*.json",
  ".ssh/*",
  ".pi/*",
  ".aurelia/config/*",
  ".notebooklm/*",
  ".git/config"
];
var globRegexes = /* @__PURE__ */ new Map();
function compileGlob(pattern) {
  const regexStr = "^" + pattern.replace(/\./g, "\\.").replace(/\*/g, ".*").replace(/\?/g, ".") + "$";
  try {
    return new RegExp(regexStr, "i");
  } catch {
    return null;
  }
}
function matchesGlob(pattern, name) {
  if (!globRegexes.has(pattern)) globRegexes.set(pattern, compileGlob(pattern));
  const re = globRegexes.get(pattern);
  return re !== null && re !== void 0 && re.test(name);
}
function isSensitivePath(path, patterns) {
  const clean = path.replace(/\\/g, "/");
  const parts = clean.split("/");
  const base = parts[parts.length - 1] || "";
  for (const pat of patterns) {
    if (matchesGlob(pat, base)) return true;
    if (matchesGlob(pat, clean)) return true;
  }
  if (inSensitiveDir(clean.toLowerCase() + "/", SENSITIVE_DIRS)) return true;
  return false;
}
function recursiveAfter(lower, command) {
  const at = lower.indexOf(command);
  return at !== -1 && lower.indexOf("-r", at + command.length) !== -1;
}
function isDestructiveCommand(command) {
  const lower = command.trim().toLowerCase();
  if (/^rm\s+.*-rf/i.test(lower) || /^rm\s+.*-fr/i.test(lower)) {
    for (const bad of ["/ ", "/*", "/.", "~/", "/etc", "/usr", "/bin", "/lib", "/home", "/root", "/var"]) {
      if (lower.includes(bad)) return true;
    }
  }
  if (/rm\s+\//.test(lower) || /rm -rf \//.test(lower)) return true;
  if (/^sudo\s/.test(lower)) return true;
  if (recursiveAfter(lower, "chmod")) {
    for (const bad of ["/ ", "/etc", "/usr", "/bin", "/lib"]) {
      if (lower.includes(bad)) return true;
    }
  }
  if (recursiveAfter(lower, "chown")) return true;
  if (/^dd\s/.test(lower) && /of=/.test(lower)) return true;
  if (lower.includes(":(){") || lower.includes(":()")) return true;
  if (/^mkfs/.test(lower) || /^fdisk/.test(lower) || /^parted/.test(lower)) return true;
  return false;
}
function echoesSecretVariable(command) {
  const names = [...command.matchAll(/echo\s+["']?\$\{?([A-Za-z_][A-Za-z0-9_]*)/gi)].map((m) => m[1]);
  return names.some((name) => /TOKEN|KEY|SECRET|PASS|CREDENTIAL|AUTH/i.test(name));
}
function matchesEnvAccess(command) {
  const lower = command.trim().toLowerCase();
  if (/^env$/.test(lower) || /^printenv/.test(lower) || /^export(\s+-p)?\s*$/.test(lower)) return true;
  if (lower.includes(".aurelia/config")) return true;
  if (lower.includes(".notebooklm")) return true;
  if (echoesSecretVariable(command)) return true;
  if (lower.includes("cat ~/.aurelia")) return true;
  return false;
}
function hasShellComposition(command) {
  const lower = command.trim().toLowerCase();
  if (/^make(\s|$)/.test(lower)) return false;
  if (lower.includes("&&")) return true;
  if (lower.includes("||")) return true;
  if (lower.includes(";")) return true;
  if (lower.includes("|")) return true;
  if (lower.includes("`")) return true;
  if (lower.includes("$(")) return true;
  if (/[<>]/.test(lower)) return true;
  if (lower.includes("\n")) return true;
  return false;
}
function isDangerousGit(command) {
  const lower = command.trim().toLowerCase();
  if (!lower.startsWith("git ")) return false;
  const dangerous = [
    "git push --force",
    "git push -f",
    "git remote add",
    "git remote set-url",
    "git reset --hard",
    "git clean -f",
    "git reflog delete",
    "git update-ref -d",
    "git credential",
    "git gc"
  ];
  return dangerous.some((d) => lower.includes(d));
}
var SAFE_MAKE_TARGETS = /* @__PURE__ */ new Set([
  "build",
  "test",
  "check",
  "lint",
  "vet",
  "typecheck",
  "generate"
]);
function isSafeMakeCommand(command) {
  const lower = command.trim().toLowerCase();
  const hasMetachar = /[;&|`$]/.test(lower) || /[<>]/.test(lower) || lower.includes("\n") || lower.includes("\r");
  if (hasMetachar) return false;
  if (/^make$/.test(lower)) return true;
  const rest = lower.slice(5).trim();
  if (!rest) return true;
  const tokens = rest.split(/\s+/);
  for (const tok of tokens) {
    if (tok.startsWith("-")) return false;
    if (tok.includes("=")) return false;
    let ok = false;
    for (const safe of SAFE_MAKE_TARGETS) {
      if (tok === safe) {
        ok = true;
        break;
      }
      if (tok.startsWith(safe + "-") || tok.startsWith(safe + "_")) {
        ok = true;
        break;
      }
    }
    if (!ok) return false;
  }
  return true;
}
function matchesBuildOrTest(command) {
  const lower = command.trim().toLowerCase();
  const buildPatterns = [
    /^go\s+(build|install|mod)/,
    /^npm\s+run\s+(build|prod|compile|typecheck|check)/,
    /^npx\s+(tsc|esbuild|webpack)/,
    /^cargo\s+(build|check)/,
    /^dotnet\s+(build|publish)/,
    /^(gradle\s+build|mvn\s+(compile|package))/,
    /^bun\s+run\s+build/,
    /^yarn(\s+run)?\s+build/,
    /^tsc(\s|$)/
  ];
  const testPatterns = [
    /^go\s+(test|vet|fmt)/,
    /^npm\s+(test|run\s+test)/,
    /^npx\s+(jest|mocha|vitest)/,
    /^yarn\s+(test|run\s+test)/,
    /^bun\s+test/,
    /^cargo\s+test/,
    /^dotnet\s+test/,
    /^gradle\s+test/,
    /^mvn\s+test/,
    /^pytest/,
    /^rspec/,
    /^rails\s+test/
  ];
  if (/^make(\s|$)/.test(lower)) {
    if (!isSafeMakeCommand(command)) return false;
    return true;
  }
  return [...buildPatterns, ...testPatterns].some((p) => p.test(lower));
}
function gitHasSensitiveArgs(command) {
  const lower = command.trim().toLowerCase();
  if (!lower.startsWith("git ")) return false;
  if (lower.includes("--no-index")) return true;
  if (/HEAD\s*:\s*\.(env|ssh|git\/config)\b/i.test(command)) return true;
  const args = command.slice(3).trim();
  if (/(?:^|\s)\.env(?:\b|$)/.test(args)) return true;
  if (/\.ssh(?:\/|$)/.test(args)) return true;
  if (/\.pi(?:\/|$)/.test(args)) return true;
  if (/\.aurelia\/config(?:\/|$)/.test(args)) return true;
  if (/\.notebooklm(?:\/|$)/.test(args)) return true;
  if (/\.git\/config(?:\b|$)/.test(args)) return true;
  if (/~\/\./.test(args)) return true;
  return false;
}
function matchesSafeGit(command) {
  const lower = command.trim().toLowerCase();
  const safePrefixes = [
    "git status",
    "git diff",
    "git log",
    "git show",
    "git branch",
    "git checkout",
    "git stash list",
    "git describe",
    "git rev-parse",
    "git rev-list",
    // Intentionally excludes "git config": reveals remote tokens, credential
    // helpers, emails, and .git/config contents. Use /cwd or Read instead.
    "git ls-files",
    "git ls-tree",
    "git tag",
    "git blame",
    "git shortlog",
    "git cherry",
    "git cherry-pick --abort"
  ];
  return safePrefixes.some((p) => lower.startsWith(p));
}
function isPathInsideCwd(path, cwd, allowedOutside) {
  if (!path || !cwd) return true;
  const clean = path.replace(/\\/g, "/");
  const cwdNorm = cwd.replace(/\\/g, "/").replace(/\/+$/, "");
  if (clean === ".." || clean.startsWith("../")) return false;
  if (clean === ".") return true;
  if (!clean.startsWith("/")) {
    const resolved2 = resolve3(cwdNorm, clean);
    const cwdResolved2 = resolve3(cwdNorm);
    if (resolved2.startsWith(cwdResolved2 + "/") || resolved2 === cwdResolved2) {
      return true;
    }
    for (const allowed of allowedOutside) {
      const allowedResolved = resolve3(allowed.replace(/\\/g, "/"));
      if (resolved2.startsWith(allowedResolved + "/") || resolved2 === allowedResolved) {
        return true;
      }
    }
    return false;
  }
  const resolved = resolve3(clean);
  const cwdResolved = resolve3(cwdNorm);
  if (!resolved.startsWith(cwdResolved + "/") && resolved !== cwdResolved) {
    for (const allowed of allowedOutside) {
      const allowedResolved = resolve3(allowed.replace(/\\/g, "/"));
      if (resolved.startsWith(allowedResolved + "/") || resolved === allowedResolved) {
        return true;
      }
    }
    return false;
  }
  return true;
}
function isBlockedWebFetchURL(urlString) {
  let url;
  try {
    url = new URL(urlString);
  } catch {
    return { blocked: true, reason: "URL is invalid or unparseable" };
  }
  const hostname = url.hostname;
  if (!hostname) {
    return { blocked: true, reason: "URL has no hostname" };
  }
  const lower = hostname.toLowerCase();
  if (lower === "localhost" || lower === "localhost.localdomain" || lower === "localhost6" || lower === "localhost6.localdomain6") {
    return { blocked: true, reason: "URL targets loopback address" };
  }
  const checkIPv4 = (octets) => {
    if (octets[0] === 0) {
      return { blocked: true, reason: "URL targets unspecified address" };
    }
    if (octets[0] === 127) {
      return { blocked: true, reason: "URL targets loopback address" };
    }
    if (octets[0] === 169 && octets[1] === 254) {
      return { blocked: true, reason: "URL targets link-local address" };
    }
    if (octets[0] === 100 && octets[1] >= 64 && octets[1] <= 127) {
      return { blocked: true, reason: "URL targets shared address space" };
    }
    if (octets[0] === 10) {
      return { blocked: true, reason: "URL targets private IP address" };
    }
    if (octets[0] === 172 && octets[1] >= 16 && octets[1] <= 31) {
      return { blocked: true, reason: "URL targets private IP address" };
    }
    if (octets[0] === 192 && octets[1] === 168) {
      return { blocked: true, reason: "URL targets private IP address" };
    }
    return null;
  };
  const ipv4Match = hostname.match(/^(\d+)\.(\d+)\.(\d+)\.(\d+)$/);
  if (ipv4Match) {
    const octets = ipv4Match.slice(1).map(Number);
    if (octets.some((o) => o > 255)) {
      return { blocked: true, reason: "URL has invalid IP address" };
    }
    const blocked = checkIPv4(octets);
    if (blocked) return blocked;
    return { blocked: false };
  }
  if (hostname.includes(":")) {
    const ipv6 = hostname.toLowerCase().replace(/^\[|\]$/g, "");
    if (ipv6 === "::1" || ipv6 === "0:0:0:0:0:0:0:1") {
      return { blocked: true, reason: "URL targets loopback address" };
    }
    if (/^fe[89ab]/.test(ipv6)) {
      return { blocked: true, reason: "URL targets link-local address" };
    }
    if (ipv6.startsWith("fc") || ipv6.startsWith("fd")) {
      return { blocked: true, reason: "URL targets unique local address (ULA)" };
    }
    let embeddedOctets = null;
    const ipv4MappedHex = ipv6.match(/^::ffff:([0-9a-f]{1,4}):([0-9a-f]{1,4})$/);
    if (ipv4MappedHex) {
      const hi = parseInt(ipv4MappedHex[1], 16);
      const lo = parseInt(ipv4MappedHex[2], 16);
      embeddedOctets = [
        hi >> 8 & 255,
        hi & 255,
        lo >> 8 & 255,
        lo & 255
      ];
    } else {
      const ipv4MappedMixed = ipv6.match(
        /^::ffff:(\d+)\.(\d+)\.(\d+)\.(\d+)$/
      );
      if (ipv4MappedMixed) {
        embeddedOctets = ipv4MappedMixed.slice(1).map(Number);
      }
    }
    if (embeddedOctets) {
      const blocked = checkIPv4(embeddedOctets);
      if (blocked) return blocked;
      return { blocked: false };
    }
    return { blocked: false };
  }
  return { blocked: false };
}
var MAX_SYMLINK_HOPS = 40;
function canonicalPath(absolute, hops = 0) {
  if (hops > MAX_SYMLINK_HOPS) return absolute;
  try {
    return realpathSync2(absolute);
  } catch (err) {
    if (isSymlinkEntry(absolute)) return canonicalPath(resolve3(dirname(absolute), readlinkSync(absolute)), hops + 1);
    if (isErrnoIn(err, ["ELOOP"])) return absolute;
    if (!isErrnoIn(err, ["ENOENT", "ENOTDIR"])) throw err;
    const parent = dirname(absolute);
    return parent === absolute ? absolute : join(canonicalPath(parent, hops + 1), basename2(absolute));
  }
}
function isSymlinkEntry(path) {
  try {
    return lstatSync(path).isSymbolicLink();
  } catch (err) {
    if (isErrnoIn(err, ["ENOENT", "ENOTDIR"])) return false;
    throw err;
  }
}
function isErrnoIn(err, codes) {
  return err instanceof Error && "code" in err && typeof err.code === "string" && codes.includes(err.code);
}
var PATH_LOOKUP = {
  Write: "single",
  // write.js: resolveToCwd
  Read: "variants",
  // read.js: readCandidates
  Edit: "variants",
  // edit.js: readCandidates
  Grep: "variants",
  // grep.js: readCandidates
  Glob: "variants",
  // find.js: readCandidates
  LS: "variants"
  // ls.js: readCandidates
};
var ALWAYS_SENSITIVE_DIRS = [".ssh", ".aurelia/config", ".notebooklm"];
var SENSITIVE_DIRS = [...ALWAYS_SENSITIVE_DIRS, ".pi"];
var PI_CREDENTIAL_FILES = ["auth.json", "models.json", "mcp.json"];
function inSensitiveDir(path, dirs) {
  return dirs.some((dir) => path.includes("/" + dir + "/") || path.startsWith(dir + "/"));
}
function isSensitiveResolved(absolute, cwd, patterns) {
  const root = resolve3(cwd);
  if (/(^|\/)\.pi(\/|$)/.test(root) && absolute.startsWith(root + "/")) {
    const relative2 = absolute.slice(root.length + 1);
    return isSensitivePath(relative2, patterns) || PI_CREDENTIAL_FILES.includes(basename2(relative2)) || inSensitiveDir(absolute, ALWAYS_SENSITIVE_DIRS);
  }
  return isSensitivePath(absolute, patterns);
}
function hasSensitivePath(rawPath, candidates, cwd, patterns) {
  return isSensitivePath(rawPath, patterns) || candidates.some((p) => isSensitiveResolved(p, cwd, patterns));
}
function sensitiveInPiArea(rel, patterns) {
  return isSensitivePath(rel, patterns) || PI_CREDENTIAL_FILES.includes(basename2(rel));
}
function readSensitive(path, cwd, patterns) {
  const rel = piReadableRelative(path, cwd);
  if (rel !== void 0) return sensitiveInPiArea(rel, patterns);
  return isSensitiveResolved(path, cwd, patterns);
}
function isRcConfig(path) {
  const base = path.slice(path.lastIndexOf("/") + 1);
  return base === ".curlrc" || base === ".wgetrc";
}
function bashTokenSensitive(token, cwd, patterns) {
  if (isRcConfig(token)) return true;
  const resolved = resolvePathInput(token, cwd);
  if (piReadableRelative(resolved, cwd) === void 0) return isSensitivePath(token, patterns);
  return readSensitive(resolved, cwd, patterns) || readSensitive(canonicalOrSelf(resolved), cwd, patterns);
}
function checkGrantedCLI(candidates, cronCLIPath, cwd) {
  try {
    const granted = canonicalPath(resolvePathInput(cronCLIPath, cwd));
    return { targeted: candidates.some((p) => canonicalPath(p) === granted) };
  } catch (err) {
    return { error: err instanceof Error ? err.message : String(err) };
  }
}
function grantedCLIRefusal(rawPath, candidates, cronCLIPath, cwd) {
  const check = checkGrantedCLI(candidates, cronCLIPath, cwd);
  if ("error" in check) {
    return hardDecision("daemon_binary", "cannot verify that ".concat(rawPath, " is not the cron CLI: ").concat(check.error));
  }
  if (check.targeted) return hardDecision("daemon_binary", "write to the cron CLI path blocked: ".concat(rawPath));
  return void 0;
}
function pathSensitive(job) {
  if (job.isWrite) {
    return hasSensitivePath(job.rawPath, job.canonical, canonicalOrSelf(job.cwd), job.patterns) || job.lexical.some(inPiAgentFolder) || job.canonical.some(inPiAgentFolder);
  }
  const inAgentFolder = job.lexical.some((p) => piReadableRelative(p, job.cwd) !== void 0);
  const cwdCanon = canonicalOrSelf(job.cwd);
  return !inAgentFolder && isSensitivePath(job.rawPath, job.patterns) || job.lexical.some((p) => readSensitive(p, job.cwd, job.patterns)) || job.canonical.some((c) => readSensitive(c, cwdCanon, job.patterns));
}
function writeRefusal(args) {
  if (!args.isWrite) return void 0;
  if (args.cronCLIPath) {
    const refusal = grantedCLIRefusal(args.rawPath, args.candidates, args.cronCLIPath, args.cwd);
    if (refusal) return refusal;
  }
  if (args.candidates.some(isRcConfig)) {
    return hardDecision("sensitive_path", "write to curl or wget config blocked: " + args.rawPath);
  }
  return void 0;
}
function evaluatePathTool(toolName, rawPath, cfg, enforce, cronCLIPath) {
  const isWrite = toolName === "Write" || toolName === "Edit";
  const cwd = cfg.cwd || process.cwd();
  const resolution = resolveToolPaths(rawPath, cwd, PATH_LOOKUP[toolName] ?? "variants");
  if ("error" in resolution) return hardDecision("path_unresolved", resolution.error);
  const candidates = [...new Set(resolution.paths.map(canonicalOrSelf))];
  const refusal = writeRefusal({ isWrite, rawPath, candidates, cronCLIPath, cwd });
  if (refusal) return refusal;
  const patterns = cfg.sensitive_paths || DEFAULT_SENSITIVE_PATTERNS;
  if (pathSensitive({ isWrite, rawPath, lexical: resolution.paths, canonical: candidates, cwd, patterns })) {
    return hardDecision("sensitive_path", (isWrite ? "write to" : "access to") + " sensitive path blocked: " + rawPath);
  }
  const outside = isWrite ? candidates : candidates.filter((p) => piReadableRelative(p, cwd) === void 0);
  if (cfg.cwd && hasPathOutsideCwd(outside, cfg)) {
    return softDecision("outside_cwd", (isWrite ? "write to path" : "path") + " outside working directory; use a path inside the working directory", enforce);
  }
  return { decision: "allow" };
}
function canonicalOrSelf(path) {
  try {
    return canonicalPath(path);
  } catch {
    return path;
  }
}
function hasPathOutsideCwd(paths, cfg) {
  const cwd = canonicalOrSelf(cfg.cwd);
  const allowed = (cfg.allowed_outside_cwd || []).map((entry) => canonicalOrSelf(resolvePathInput(entry, cfg.cwd)));
  return paths.some((p) => !isPathInsideCwd(canonicalOrSelf(p), cwd, allowed));
}
var SYSTEM_TARGET = /^(\/\*?|\/(etc|usr|bin|lib|home|root|var)\/?|~\/?|\$home\/?|\$\{home\}\/?)$/;
function isRecursiveSystemRemoval(text) {
  const words = text.trim().toLowerCase().split(/\s+/);
  if (words[0] !== "rm") return false;
  const recursive = words.some((w) => /^-[a-z]*r[a-z]*$/.test(w) || w === "--recursive");
  return recursive && words.slice(1).some((w) => !w.startsWith("-") && SYSTEM_TARGET.test(w));
}
function withBasenameHead(raw) {
  return raw.trimStart().replace(/^\S*\//, "");
}
function hardBashRule(raw) {
  const text = withBasenameHead(raw);
  const excerpt = (prefix) => prefix + ": " + redactedCommandExcerpt(text, 80);
  if (isDestructiveCommand(text) || isRecursiveSystemRemoval(text)) {
    return { code: "destructive", reason: excerpt("destructive command blocked") };
  }
  if (matchesEnvAccess(text)) return { code: "env_access", reason: "environment access blocked: command reads env vars or secrets" };
  if (isDangerousGit(text)) return { code: "dangerous_git", reason: "dangerous git operation blocked" };
  if (/^make(\s|$)/.test(text) && !isSafeMakeCommand(text)) return { code: "unsafe_make", reason: excerpt("unsafe make blocked") };
  return void 0;
}
function exfiltrationReason(stage) {
  return "exfiltration blocked: " + redactedCommandExcerpt(stage, 160) + ". Requests carrying credentials are allowed only to localhost or 127.0.0.1, without redirects or proxies; filter with jq or grep.";
}
function hardBashViolation(command, cfg, cronCLIPath, depth = 0) {
  const { segments, unbalanced } = parseBash(command);
  const texts = judgedTexts(command, segments, unbalanced);
  const hard = texts.map((text) => hardBashRule(text)).find((h) => h !== void 0);
  if (hard) return hardDecision(hard.code, hard.reason);
  const patterns = cfg.sensitive_paths || DEFAULT_SENSITIVE_PATTERNS;
  const cwd = cfg.cwd || process.cwd();
  const sensitive = (t) => bashTokenSensitive(t, cwd, patterns);
  if (!isLoopbackOnlyNetwork(command, sensitive)) {
    const stage = exfiltrationStage(command);
    if (stage !== void 0) return hardDecision("exfiltration", exfiltrationReason(stage));
  }
  if (texts.some((text) => /^git\s/.test(text.trim()) && gitHasSensitiveArgs(text))) {
    return hardDecision("git_sensitive_args", "git sensitive args blocked");
  }
  const token = bashHardViolation(command, cronCLIPath, sensitive);
  if (token) return hardDecision(token.rule, token.reason);
  return nestedShellViolation(command, cfg, cronCLIPath, depth);
}
function judgedTexts(command, segments, unbalanced) {
  const texts = [segments.map((seg) => joinJudged(seg)).join(" | ")];
  for (const seg of segments) texts.push(joinJudged(seg), joinJudged(commandWords(seg)));
  if (unbalanced) texts.push(command);
  return [...new Set(texts)];
}
function joinJudged(words) {
  const network = NETWORK_TOOLS.has(basename2(commandWords(words)[0]?.text ?? ""));
  return words.map((t) => network ? t.text : t.judged).join(" ");
}
var NETWORK_TOOLS = /* @__PURE__ */ new Set(["curl", "wget", "nc", "ncat", "scp", "rsync", "ssh", "sftp"]);
var MAX_NESTED_SHELL_DEPTH = 3;
function nestedShellViolation(command, cfg, cronCLIPath, depth) {
  for (const payload of nestedCommands(parseBash(command).segments)) {
    if (depth >= MAX_NESTED_SHELL_DEPTH) {
      return hardDecision("nested_shell", "nested shell command deeper than ".concat(MAX_NESTED_SHELL_DEPTH, " levels blocked"));
    }
    const hit = hardBashViolation(payload, cfg, cronCLIPath, depth + 1);
    if (hit) return hit;
  }
  return void 0;
}
function evaluateBash(input, cfg, enforce, cronCLIPath) {
  const command = input.command || "";
  if (!command) return { decision: "allow" };
  const hard = hardBashViolation(command, cfg, cronCLIPath);
  if (hard) return hard;
  return softBashDecision(command, cfg, enforce, cronCLIPath);
}
function softBashDecision(command, cfg, enforce, cronCLIPath) {
  if (cronCLIPath && isAllowedCronCLICommand(command, cronCLIPath)) return { decision: "allow", reason: "cron CLI scheduling allowed" };
  if (cronCLIPath && isAllowedReactCommand(command, cronCLIPath)) return { decision: "allow", reason: "telegram react allowed" };
  if (hasShellComposition(command) || bashQuotesUnbalanced(command)) {
    return softDecision("composition", "shell composition; run one command per call, without &&, ||, ;, |, redirects or $( )", enforce);
  }
  if (matchesSafeGit(command)) return { decision: "allow", reason: "safe git command allowed" };
  if (matchesBuildOrTest(command)) return { decision: "allow", reason: "build/test command allowed" };
  if (cfg.profile === "execute_safe") {
    return softDecision("bash_allowlist", "command not on allowlist; run one allowlisted command per call", enforce);
  }
  return { decision: "allow" };
}
function evaluateWebFetch(input) {
  const url = input.url || "";
  if (!url) return hardDecision("url_missing", "WebFetch blocked: no URL provided");
  const check = isBlockedWebFetchURL(url);
  if (check.blocked) return hardDecision("private_url", "WebFetch blocked: " + check.reason);
  return { decision: "allow" };
}
function evaluateToolPolicy(toolName, input, security, cronCLIPath, softRules = false) {
  const cfg = security;
  if (cfg.request_source === "cron" && (toolName === "mcp" || toolName === "mcpScript" || toolName.startsWith("mcp__"))) {
    return evaluateCronMCPPolicy(toolName, input, cfg);
  }
  if (cfg.profile === "privileged") {
    return { decision: "allow", reason: "privileged profile bypass" };
  }
  const enforce = softEnforced(cfg.mode, softRules);
  switch (classOf(toolName)) {
    case "path":
      return evaluatePathTool(canonicalToolName(toolName), input.path || ".", cfg, enforce, cronCLIPath);
    case "shell":
      return evaluateBash(input, cfg, enforce, cronCLIPath);
    case "url":
      return evaluateWebFetch(input);
    case "unlisted":
      return softDecision("unlisted_tool", "unlisted tool; use a listed tool", enforce);
    default:
      return { decision: "allow" };
  }
}
function evaluateCronMCPPolicy(toolName, input, cfg) {
  if (toolName !== "mcp") {
    return {
      decision: "block",
      reason: "direct or script MCP tools are not available to cron; use the mcp gateway with an approved server"
    };
  }
  const allowed = cfg.allowed_mcp_servers ?? [];
  const toolGate = gateToolGrantedCall(input, cfg.allowed_mcp_tools, allowed);
  if (toolGate !== void 0) return toolGate;
  if (input.action !== void 0) {
    return {
      decision: "block",
      reason: "mutating MCP gateway actions are blocked for cron"
    };
  }
  if (input.cancelTask !== void 0) {
    return {
      decision: "block",
      reason: "MCP task cancellation is blocked for cron"
    };
  }
  const server = typeof input.server === "string" ? input.server : "";
  const connect = typeof input.connect === "string" ? input.connect : "";
  const instructions = typeof input.instructions === "string" ? input.instructions : "";
  const serverFields = [server, connect, instructions].filter((value) => value !== "");
  for (const candidate of serverFields) {
    if (!allowed.includes(candidate)) {
      return { decision: "block", reason: "MCP server not approved: ".concat(candidate) };
    }
  }
  if (input.tool !== void 0) {
    if (!server) {
      return {
        decision: "block",
        reason: "MCP tool calls from cron must name the approved server with server"
      };
    }
    return { decision: "allow" };
  }
  if (serverFields.length > 0) {
    return { decision: "allow" };
  }
  return {
    decision: "block",
    reason: "MCP calls from cron must name an approved server"
  };
}
var auditLogMaxBytes = 5 * 1024 * 1024;
var auditLogBackups = 3;
var MAX_AUDIT_LINE_BYTES = 16 * 1024;
function auditLogPath() {
  const root = process.env.AURELIA_HOME?.trim() || join(homedir3(), ".aurelia");
  return join(root, "audit.log");
}
function enforcementLogPath() {
  return join(dirname(auditLogPath()), "audit-enforcement.log");
}
function rotateAuditLogIfNeeded(path, incomingBytes) {
  try {
    if (!existsSync(path)) return;
    const size = statSync(path).size;
    if (size + incomingBytes <= auditLogMaxBytes) return;
    if (auditLogBackups <= 0) {
      truncateSync(path, 0);
      return;
    }
    for (let i = auditLogBackups - 1; i >= 1; i--) {
      const oldPath = "".concat(path, ".").concat(i);
      const newPath = "".concat(path, ".").concat(i + 1);
      if (existsSync(oldPath)) renameSync(oldPath, newPath);
    }
    renameSync(path, "".concat(path, ".1"));
  } catch {
  }
}
function writeAuditFile(line, path) {
  try {
    if (serializedByteLength(line) > MAX_AUDIT_LINE_BYTES) return;
    mkdirSync(dirname(path), { recursive: true, mode: 448 });
    rotateAuditLogIfNeeded(path, Buffer.byteLength(line));
    appendFileSync(path, line, { encoding: "utf8", mode: 384 });
  } catch {
  }
}
function homeRoots() {
  const home = homedir3();
  const roots = [home];
  try {
    const canonical2 = realpathSync2(home);
    if (canonical2 !== home) roots.push(canonical2);
  } catch {
  }
  return roots.filter((root) => root.length > 1).sort((a, b) => b.length - a.length);
}
function tildeHome(value) {
  let out = value;
  for (const root of homeRoots()) {
    let at = out.indexOf(root);
    while (at !== -1) {
      const after = out.charAt(at + root.length);
      if (after === "" || after === "/" || /[\s"']/.test(after)) out = out.slice(0, at) + "~" + out.slice(at + root.length);
      at = out.indexOf(root, at + 1);
    }
  }
  return out;
}
function writeAuditStderr(line) {
  try {
    process.stderr.write(line);
  } catch {
  }
}
function bestEffortLog(message) {
  try {
    redactedLog(message);
  } catch {
  }
}
function logAudit(entry) {
  entry.timestamp = (/* @__PURE__ */ new Date()).toISOString();
  entry.redacted = true;
  const sanitizeAuditText = (value, maxRunes) => {
    const redacted = tildeHome(redactAuditPath(redactSDKError(typeof value === "string" ? value : String(value ?? ""))));
    return truncateBridgeRunes(removeBridgeControls(redacted), maxRunes);
  };
  entry.decision = sanitizeAuditText(entry.decision, 64);
  entry.tool_name = sanitizeAuditText(entry.tool_name, 128);
  entry.reason = sanitizeAuditText(entry.reason, MAX_BRIDGE_LOG_RUNES);
  if (entry.rule) entry.rule = sanitizeAuditText(entry.rule, 64);
  entry.cwd = sanitizeAuditText(entry.cwd, MAX_EVENT_VALUE_RUNES);
  entry.profile = sanitizeAuditText(entry.profile, 64);
  if (entry.agent_name) entry.agent_name = sanitizeAuditText(entry.agent_name, 128);
  if (isSoftRule(entry.rule)) {
    entry.cwd = "";
    delete entry.agent_name;
  }
  let serialized = JSON.stringify(entry);
  if (serializedByteLength(serialized) > MAX_AUDIT_LINE_BYTES) {
    serialized = JSON.stringify({
      timestamp: entry.timestamp,
      decision: entry.decision,
      tool_name: entry.tool_name,
      profile: entry.profile,
      rule: entry.rule,
      enforcement: entry.enforcement,
      program: entry.program,
      composition: entry.composition,
      redacted: true,
      audit_truncated: true
    });
  }
  const line = "[security] " + serialized + "\n";
  writeAuditFile(line, auditLogPath());
  if (entry.enforcement) writeAuditFile(line, enforcementLogPath());
  writeAuditStderr(line);
}
function commandOf(args) {
  const command = args?.command;
  return typeof command === "string" ? command : "";
}
function installSecurityHook(agent, security, audit = logAudit, cronCLIPath, softRules = false) {
  const origBeforeToolCall = agent.beforeToolCall;
  if (typeof origBeforeToolCall !== "function") {
    throw new Error("security hook not available: PI SDK version too old");
  }
  const { chat_id, agent_name, profile, cwd } = security;
  agent.beforeToolCall = async (ctx, signal) => {
    const decision = decideToolCall(ctx.toolCall.name, ctx.args, security, cronCLIPath, softRules);
    try {
      audit({
        decision: decision.decision,
        tool_name: ctx.toolCall.name,
        reason: decision.reason || "",
        rule: decision.rule || "",
        enforcement: enforcementOf(decision.decision),
        program: ctx.toolCall.name === "bash" ? auditProgram(commandOf(ctx.args)) : void 0,
        composition: ctx.toolCall.name === "bash" ? compositionShape(commandOf(ctx.args)) : void 0,
        chat_id,
        agent_name,
        profile,
        cwd,
        redacted: true
      });
    } catch (auditError) {
      bestEffortLog("security: audit write failed: ".concat(auditError instanceof Error ? auditError.message : String(auditError)));
    }
    if (decision.decision === "block") {
      bestEffortLog("security block: tool=".concat(ctx.toolCall.name, " rule=").concat(decision.rule ?? "policy"));
      return { block: true, reason: decision.reason };
    }
    try {
      return await origBeforeToolCall(ctx, signal);
    } catch (hookError) {
      bestEffortLog(
        "security: tool=".concat(ctx.toolCall.name, " extension hook threw, allowing: ").concat(hookError instanceof Error ? hookError.message : String(hookError))
      );
      return void 0;
    }
  };
  return () => {
    agent.beforeToolCall = origBeforeToolCall;
  };
}
function decideToolCall(name, args, security, cronCLIPath, softRules) {
  try {
    return evaluateToolPolicy(name, args, security, cronCLIPath, softRules);
  } catch (err) {
    return hardDecision("policy_error", "policy error, call blocked: " + (err instanceof Error ? err.message : String(err)));
  }
}
function textFromContent(content) {
  if (!Array.isArray(content)) return "";
  let text = "";
  let usedRunes = 0;
  for (const item of content.slice(0, MAX_TOOL_INPUT_ITEMS)) {
    if (typeof item !== "object" || item === null) continue;
    const block2 = item;
    if (block2.type !== "text" || typeof block2.text !== "string") continue;
    const safeBlock = sanitizeBridgeText(block2.text, MAX_EVENT_TEXT_RUNES);
    const piece = truncateBridgeRunes(safeBlock, MAX_EVENT_TEXT_RUNES - usedRunes);
    text += piece;
    usedRunes += Array.from(piece).length;
    if (usedRunes >= MAX_EVENT_TEXT_RUNES) break;
  }
  return text;
}
function textFromMessageContent(content) {
  if (typeof content === "string") return content;
  if (Array.isArray(content)) return textFromContent(content);
  if (typeof content !== "object" || content === null) return "";
  const obj = content;
  if (typeof obj.text === "string") return obj.text;
  if (obj.content !== void 0) return textFromMessageContent(obj.content);
  return "";
}
function sessionMessageTimestampISO(msg) {
  const raw = msg.timestamp;
  if (typeof raw === "number" && Number.isFinite(raw)) {
    return new Date(raw).toISOString();
  }
  if (typeof raw === "string" && raw.trim() !== "") {
    const parsed = Date.parse(raw);
    if (Number.isFinite(parsed)) return new Date(parsed).toISOString();
  }
  return void 0;
}
function sessionHistoryFromMessages(messages, limit = 100) {
  const history = [];
  for (const raw of messages) {
    if (typeof raw !== "object" || raw === null) continue;
    const msg = raw;
    const role = typeof msg.role === "string" ? msg.role : "";
    const sender = role === "user" ? "Igor" : role === "assistant" ? "Aurelia" : "";
    if (!sender) continue;
    const text = textFromMessageContent(msg.content).trim();
    if (!text) continue;
    const timestamp = sessionMessageTimestampISO(msg);
    history.push({ sender, text, ...timestamp ? { timestamp } : {} });
  }
  if (history.length <= limit) return history;
  return history.slice(history.length - limit);
}
function boundSessionHistoryPayload(history, maxTextRunes = 6e3, maxPayloadRunes = 192e3) {
  const bounded = [];
  let budget = maxPayloadRunes;
  for (let i = history.length - 1; i >= 0; i--) {
    const msg = history[i];
    const text = truncateBridgeRunes(msg.text, maxTextRunes);
    const entry = {
      sender: msg.sender,
      text,
      ...msg.timestamp ? { timestamp: msg.timestamp } : {}
    };
    const cost = Array.from(JSON.stringify(entry)).length;
    if (budget - cost < 0) break;
    budget -= cost;
    bounded.push(entry);
  }
  bounded.reverse();
  return bounded;
}
function resolveModel(modelRuntime, provider, modelID) {
  if (!modelID) return void 0;
  const mappedProvider = mapProvider(provider);
  const mappedModel = mapModelForProvider(mappedProvider, modelID);
  if (mappedProvider) {
    const found = modelRuntime.getModel(mappedProvider, mappedModel);
    if (found) return found;
  }
  return modelRuntime.getModels().find((m) => m.id === mappedModel);
}
async function createModelRuntime(agentDir) {
  return ModelRuntime.create({
    authPath: join(agentDir, "auth.json"),
    modelsPath: join(agentDir, "models.json"),
    modelsStorePath: join(agentDir, "models-store.json"),
    allowModelNetwork: false
  });
}
var SESSION_RESUME_MISSING = "session_resume_missing";
var SessionResumeMissingError = class extends Error {
  code = SESSION_RESUME_MISSING;
  constructor(target, reason, options) {
    super("session resume target is unavailable (".concat(reason, "): ").concat(redactSDKError(target)), options);
    this.name = "SessionResumeMissingError";
  }
};
function productionSessionManagerDeps() {
  return {
    existsSync: (path) => existsSync(path),
    listAll: () => SessionManager.listAll(),
    open: (file, cwd) => SessionManager.open(file, void 0, cwd),
    create: (cwd) => SessionManager.create(cwd),
    inMemory: (cwd) => SessionManager.inMemory(cwd),
    sessionByID,
    log: redactedLog
  };
}
async function openResumeTarget(deps, file, cwd, explicit) {
  try {
    return deps.open(file, cwd);
  } catch (err) {
    if (!explicit) throw err;
    const reason = err instanceof Error ? err.message : String(err);
    throw new SessionResumeMissingError(file, reason, { cause: err });
  }
}
async function resolveSessionManagerWith(deps, opts, implicitTarget) {
  const cwd = opts?.cwd || process.cwd();
  if (opts?.persist_session === false) {
    return deps.inMemory(cwd);
  }
  const explicitResume = opts?.resume || "";
  const target = explicitResume || (opts?.continue ? implicitTarget : "");
  if (target) {
    const cached = deps.sessionByID.get(target);
    if (cached?.file && deps.existsSync(cached.file)) {
      return openResumeTarget(deps, cached.file, cwd, Boolean(explicitResume));
    }
    if (deps.existsSync(target)) {
      return openResumeTarget(deps, target, cwd, Boolean(explicitResume));
    }
    const sessions = await deps.listAll();
    const match = sessions.find((session) => session.id === target || session.id.startsWith(target));
    if (match) {
      return openResumeTarget(deps, match.path, cwd, Boolean(explicitResume));
    }
    if (explicitResume) {
      throw new SessionResumeMissingError(explicitResume, "not found as a cached file, path, or session id");
    }
    deps.log?.("session not found for resume=".concat(redactSDKError(target), "; starting a new session"));
  }
  return deps.create(cwd);
}
async function resolveSessionManager(opts) {
  return resolveSessionManagerWith(productionSessionManagerDeps(), opts, lastSessionID);
}
function createPiSessionSerializer() {
  let piSessionLock = Promise.resolve();
  async function serialize(create, isCanceled) {
    const prev = piSessionLock;
    let release;
    piSessionLock = new Promise((resolve4) => {
      release = resolve4;
    });
    try {
      await prev;
      if (isCanceled?.()) throw new Error("request canceled");
      return await create();
    } finally {
      release();
    }
  }
  return serialize;
}
async function createPiSessionSerialized(opts) {
  const created = await createPiSessionInner(opts);
  markBridgeSessionExtensionRuntimeLoaded(created.session);
  return created;
}
var serializePiSessionCreation = createPiSessionSerializer();
var piSessionFactoryForTests;
function setPiSessionFactoryForTests(factory) {
  piSessionFactoryForTests = factory;
}
var createPiSession = (opts, isCanceled) => piSessionFactoryForTests ? piSessionFactoryForTests(opts) : serializePiSessionCreation(createPiSessionSerialized.bind(void 0, opts), isCanceled);
async function createPiSessionInner(opts) {
  const cwd = opts?.cwd || process.cwd();
  const agentDir = piAgentDir() || getAgentDir();
  const settingsManager = opts?.no_user_settings ? SettingsManager.inMemory({
    compaction: { enabled: true },
    retry: { enabled: true, maxRetries: 2 }
  }) : SettingsManager.create(cwd, agentDir);
  const modelRuntime = await createModelRuntime(agentDir);
  const model = resolveModel(modelRuntime, opts?.provider, opts?.model);
  if (opts?.model && !model) {
    throw new Error("Modelo n\xE3o encontrado no PI registry: provider=".concat(opts.provider ?? "", " model=").concat(opts.model, ". Use /model para listar os dispon\xEDveis."));
  }
  const resourceLoader = new DefaultResourceLoader({
    cwd,
    agentDir,
    settingsManager,
    noContextFiles: false,
    // let PI discover CLAUDE.md/AGENTS.md
    noExtensions: opts?.no_user_settings ?? false,
    noSkills: opts?.no_user_settings ?? false,
    noPromptTemplates: opts?.no_user_settings ?? false,
    noThemes: true,
    systemPromptOverride: () => opts?.system_prompt || void 0
  });
  await resourceLoader.reload();
  const sessionManager = await resolveSessionManager(opts);
  const effectiveTools = sessionToolAllowlist(opts);
  return createAgentSession({
    cwd,
    agentDir,
    modelRuntime,
    model,
    resourceLoader,
    sessionManager,
    settingsManager,
    tools: effectiveTools
  });
}
async function bindBridgeSessionExtensions(session) {
  const lifecycle = bridgeSessionLifecycleFor(session);
  if (lifecycle.bindingCompleted) return;
  lifecycle.extensionActivationStarted = true;
  try {
    await session.bindExtensions({ mode: "print" });
    lifecycle.bindingCompleted = true;
  } catch (err) {
    await disposeBridgeSession(session);
    throw err;
  }
}
function createBridgeSessionRequestLifecycle() {
  let trackedSession;
  let sessionCreationComplete = false;
  let resolveSessionCreation;
  const sessionCreated = new Promise((resolve4) => {
    resolveSessionCreation = resolve4;
  });
  let canceled = false;
  let inFlightBind;
  let cancelPromise;
  const trackSession = (session) => {
    if (trackedSession && trackedSession !== session) {
      throw new Error("bridge request cannot track more than one session");
    }
    trackedSession = session;
    markBridgeSessionExtensionRuntimeLoaded(session);
  };
  const markSessionCreationComplete = () => {
    if (sessionCreationComplete) return;
    sessionCreationComplete = true;
    resolveSessionCreation();
  };
  const createSession = async (factory) => {
    try {
      const created = await factory();
      trackSession(created.session);
      return created;
    } finally {
      markSessionCreationComplete();
    }
  };
  const bindSession = async (session) => {
    if (trackedSession !== session) {
      throw new Error("bridge request bind does not match its tracked session");
    }
    if (canceled) {
      await disposeBridgeSession(session);
      throw new Error("request canceled");
    }
    const bindPromise = bindBridgeSessionExtensions(session);
    const pending = { session, promise: bindPromise };
    inFlightBind = pending;
    try {
      await bindPromise;
    } finally {
      if (inFlightBind === pending) inFlightBind = void 0;
    }
  };
  const cancel = () => {
    canceled = true;
    if (!cancelPromise) {
      cancelPromise = (async () => {
        await sessionCreated;
        const pending = inFlightBind;
        if (pending) {
          try {
            await pending.promise;
          } catch {
          }
        }
        if (trackedSession) {
          await disposeBridgeSession(trackedSession);
        }
      })();
    }
    return cancelPromise;
  };
  return {
    createSession,
    trackSession,
    markSessionCreationComplete,
    isCanceled: () => canceled,
    bindSession,
    cancel
  };
}
var PI_ABORT_STREAM_SIGNATURE = "OpenAI Responses stream ended before a terminal response event";
function queryCompletionErrorMessage(e, realError) {
  const explicit = realError || e.piError || e.lastErrorMsg;
  if (explicit) return explicit;
  if (e.stopReason === "error") return "PI SDK error (stopReason=error, 0 tokens)";
  return !e.zeroTokens ? void 0 : e.turnCount > 0 || e.assistantMessages > 0 ? "PI SDK completed with 0 tokens \u2014 possible API error (check provider credits/auth)" : "PI SDK completed with no work done";
}
function classifyQueryCompletion(abortIntent, e) {
  const realError = [e.piError, e.lastErrorMsg].find(function isRealError(msg) {
    return Boolean(msg) && msg !== PI_ABORT_STREAM_SIGNATURE;
  });
  if (abortIntent && e.stopReason === "aborted" && !realError) return { intentionalAbort: true };
  if (!e.piError && !e.lastErrorMsg && e.stopReason !== "error" && !e.zeroTokens) return { intentionalAbort: false };
  return { intentionalAbort: false, errorMessage: queryCompletionErrorMessage(e, realError) || "PI SDK returned error state" };
}
function createQueryCancellationLifecycle(deps) {
  let abortIntent = false, canceled = false, terminalClaimed = false;
  let cleanupPromise, cancelPromise;
  const cleanupOnce = () => {
    if (cleanupPromise) return cleanupPromise;
    deps.release();
    try {
      cleanupPromise = deps.cleanup();
    } catch (err) {
      cleanupPromise = Promise.reject(err);
    }
    return cleanupPromise;
  };
  const emitTerminalOnce = (event) => {
    if (terminalClaimed) return false;
    terminalClaimed = true;
    deps.emitTerminal(event);
    return true;
  };
  const cancel = (reason) => {
    if (cancelPromise) return cancelPromise;
    canceled = true;
    cancelPromise = cleanupOnce();
    emitTerminalOnce({ event: "error", message: redactSDKError(reason) });
    return cancelPromise;
  };
  const abort = async (runAbort) => {
    if (canceled) return;
    abortIntent = true;
    try {
      await runAbort();
    } finally {
      await cleanupOnce();
    }
  };
  return {
    markAbortIntent: () => {
      abortIntent = true;
    },
    isAbortIntent: () => abortIntent,
    classifyCompletion: (e) => classifyQueryCompletion(abortIntent, e),
    emitTerminalOnce,
    cancel,
    abort,
    isCanceled: () => canceled
  };
}
function terminalErrorEvent(err) {
  if (err instanceof SessionResumeMissingError) {
    return { event: "error", code: SESSION_RESUME_MISSING, message: redactSDKError(err.message) };
  }
  const rawErrMsg = err instanceof Error ? err.message : String(err);
  const userFriendlyMsg = isBillingError(rawErrMsg) ? "Provider sem cr\xE9ditos suficientes. Troque o modelo com /model ou adicione cr\xE9ditos." : rawErrMsg;
  return { event: "error", message: redactSDKError(userFriendlyMsg) };
}
function emitQueryFailureTerminal(lifecycle, err, log2) {
  const rawErrMsg = err instanceof Error ? err.message : String(err);
  if (!lifecycle.emitTerminalOnce(terminalErrorEvent(err))) return;
  if (log2) log2(rawErrMsg);
}
var queryRuntimeDeps = {
  emit,
  log: redactedLog,
  redact: redactSDKError,
  chatKey,
  claimChatOwner: claimChatSessionOwner,
  ownsChat: ownsChatSession,
  cleanupChat: cleanupChatSession,
  lookupChatSession: (key) => chatSessions.get(key),
  hasChatSession: (key) => chatSessions.has(key),
  deleteChatOwner: (key) => {
    chatSessionOwners.delete(key);
  },
  registerChatSession: (key, owner, state) => registerSessionIfOwner(chatSessionOwners, chatSessions, key, owner, state),
  rememberSessionInfo: (sessionId, sessionFile) => {
    lastSessionID = sessionId;
    rememberSession(sessionId, { id: sessionId, file: sessionFile });
  },
  createPiSession: (options) => createPiSession(options),
  disposeSession: disposeBridgeSession,
  createRequestLifecycle: createBridgeSessionRequestLifecycle,
  createCancellationLifecycle: createQueryCancellationLifecycle,
  setActiveRequest: (reqId, request) => {
    activeRequests.set(reqId, request);
  },
  getActiveRequest: (reqId) => activeRequests.get(reqId),
  deleteActiveRequest: (reqId) => {
    activeRequests.delete(reqId);
  },
  translateTools: translateAllowedTools,
  waitForTools: waitForRegisteredTools,
  installSecurityHook: (session, security, cronCLIPath, softRules) => installSecurityHook(session.agent, security, void 0, cronCLIPath, softRules),
  safeRequestID,
  snapshotUsage: snapshotSessionUsage,
  executionMetrics: executionMetricsForRequest,
  startIdleTimer,
  createToolDurationTracker: () => new ToolDurationTracker(),
  emitQueryFailureTerminal,
  sanitizeBridgeText,
  maxEventTextRunes: MAX_EVENT_TEXT_RUNES,
  maxCounterValue: MAX_COUNTER_VALUE,
  safeLabel,
  safeToolCallID,
  sanitizeToolInput,
  textFromContent,
  boundedCounter,
  compactionReason,
  compactionEndPayload,
  measuredElapsed,
  clampElapsedMs: boundedElapsedMs
};
async function handleQuery(req) {
  await runQuery(req, queryRuntimeDeps);
}
async function handleSteer(req) {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  const cs = chatSessions.get(cKey);
  if (!cs) {
    emitReq({ event: "result", content: "no active session" });
    return;
  }
  clearTimeout(cs.idleTimer);
  redactedLog("steer \u2014 rid=".concat(reqId, " chat=").concat(chatID, " thread=").concat(threadID, " user=").concat(userID));
  try {
    const imageBlocks = buildImageContents(req.options?.images, reqId, "steer", redactedLog);
    if (imageBlocks.length > 0) {
      await cs.session.steer(req.prompt, imageBlocks);
    } else {
      await cs.session.steer(req.prompt);
    }
    emitReq({ event: "result", content: "steer queued" });
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog("steer error: rid=".concat(reqId, " ").concat(errMsg));
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    startIdleTimer(cs, cKey);
  }
}
async function queueTargetedFollowUp(sessions, key, targetRequestID, cwd, prompt) {
  const target = sessions.get(key);
  if (!target || !cwd || target.currentReqId !== targetRequestID || target.cwd !== cwd) {
    throw new Error("document target session or project changed; resend the document");
  }
  const disposition = await target.session.followUp(prompt);
  if (disposition !== "queued") {
    throw new Error("document follow-up was not queued; resend the document");
  }
}
async function deliverFollowUp(sessions, key, input) {
  const target = sessions.get(key);
  if (!target) {
    if (input.targetRequestID) {
      return { status: "error", message: "document target session is no longer active; resend the document" };
    }
    return { status: "no_active_session" };
  }
  try {
    if (input.targetRequestID) {
      await queueTargetedFollowUp(sessions, key, input.targetRequestID, input.cwd || "", input.prompt);
    } else if ((input.images?.length ?? 0) > 0) {
      const disposition = await target.session.followUp(input.prompt, input.images);
      if (disposition !== "queued") {
        return { status: "error", message: "follow-up was not queued; resend the message" };
      }
    } else {
      const disposition = await target.session.followUp(input.prompt);
      if (disposition !== "queued") {
        return { status: "error", message: "follow-up was not queued; resend the message" };
      }
    }
    return { status: "queued" };
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    return { status: "error", message: errMsg };
  }
}
function followUpReplyEvent(delivery) {
  switch (delivery.status) {
    case "queued":
      return { event: "result", content: "follow-up queued", follow_up_status: "queued" };
    case "no_active_session":
      return { event: "result", content: "no active session", follow_up_status: "no_active_session" };
    default:
      return { event: "error", message: redactSDKError(delivery.message) };
  }
}
async function handleFollowUp(req) {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  const cs = chatSessions.get(cKey);
  if (!cs) {
    emitReq(req.target_request_id ? { event: "error", message: "document target session is no longer active; resend the document" } : followUpReplyEvent({ status: "no_active_session" }));
    return;
  }
  clearTimeout(cs.idleTimer);
  redactedLog("followUp \u2014 rid=".concat(reqId, " chat=").concat(chatID, " thread=").concat(threadID, " user=").concat(userID));
  try {
    const imageBlocks = buildImageContents(req.options?.images, reqId, "followUp", redactedLog);
    const delivery = await deliverFollowUp(chatSessions, cKey, {
      prompt: req.prompt,
      images: imageBlocks,
      targetRequestID: req.target_request_id,
      cwd: req.options?.cwd || ""
    });
    if (delivery.status === "error") {
      redactedLog("followUp error: rid=".concat(reqId, " ").concat(delivery.message));
    }
    emitReq(followUpReplyEvent(delivery));
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog("followUp error: rid=".concat(reqId, " ").concat(errMsg));
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    startIdleTimer(cs, cKey);
  }
}
async function handleAbort(req) {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  const cs = chatSessions.get(cKey);
  if (!cs || !req.target_request_id || cs.currentReqId !== req.target_request_id) {
    emitReq({ event: "result", content: "no active session" });
    return;
  }
  redactedLog("abort \u2014 rid=".concat(reqId, " chat=").concat(chatID, " thread=").concat(threadID, " user=").concat(userID));
  const active = activeRequests.get(cs.currentReqId);
  try {
    if (active?.abort) {
      await active.abort(() => cs.session.abort());
    } else {
      await cs.session.abort();
    }
    emitReq({ event: "result", content: "session aborted" });
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog("abort error: rid=".concat(reqId, " ").concat(errMsg));
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    if (!active?.abort) await cleanupChatSession(cKey, cs.owner);
  }
}
async function handleGetState(req) {
  const reqId = req.request_id || "";
  const chatID = req.options?.chat_id || req.options?.security?.chat_id || 0;
  const threadID = req.options?.thread_id ?? req.options?.security?.thread_id ?? 0;
  const userID = req.options?.user_id ?? req.options?.security?.user_id ?? 0;
  const cKey = chatKey(chatID, threadID, userID);
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  const cs = chatSessions.get(cKey);
  if (!cs) {
    emitReq({ event: "result", content: JSON.stringify({ is_streaming: false, pending_count: 0, session_id: "" }) });
    return;
  }
  emitReq({
    event: "result",
    content: JSON.stringify({
      is_streaming: cs.session.isStreaming,
      pending_count: cs.session.pendingMessageCount,
      session_id: cs.sessionId
    })
  });
}
function statsErrorMessage(err) {
  return err instanceof Error ? err.message : String(err);
}
function statsFailureEvent(err, message) {
  if (err instanceof SessionResumeMissingError && isNonResumableOpenCause(err.cause)) return terminalErrorEvent(err);
  return { event: "error", message: redactSDKError(message) };
}
function isNonResumableOpenCause(cause) {
  const code = cause?.code;
  if (typeof code !== "string") return true;
  return code === "ENOENT" || code === "ENOTDIR";
}
async function safeDisposeStatsSession(session, dispose, requestId) {
  try {
    await dispose(session);
  } catch (err) {
    const rid = requestId ? " rid=".concat(requestId) : "";
    redactedLog("get-session-stats dispose failed:".concat(rid, " ").concat(statsErrorMessage(err)));
  }
}
function createGetSessionStatsRequestLifecycle(deps) {
  let canceled = false, started = false, terminalEmitted = false, disposed = false;
  let session, cancelPromise;
  let resolveRunDone;
  const captureRunDone = (resolve4) => {
    resolveRunDone = resolve4;
  };
  const runDone = new Promise(captureRunDone);
  const emitOnce = (event) => {
    if (!canceled && !terminalEmitted) {
      terminalEmitted = true;
      deps.emit(event);
    }
  };
  const disposeTracked = async () => {
    if (session === void 0 || disposed) return;
    disposed = true;
    await safeDisposeStatsSession(session, deps.disposeSession, deps.requestId);
  };
  const reportFailure = (err) => {
    if (canceled) return;
    const message = statsErrorMessage(err);
    redactedLog("get-session-stats error:".concat(deps.requestId ? " rid=".concat(deps.requestId) : "", " ").concat(baseNameSessionPaths(redactSDKError(message))));
    emitOnce(statsFailureEvent(err, message));
  };
  const run = async () => {
    started = true;
    try {
      await Promise.resolve();
      if (canceled) return;
      const created = await deps.createSession();
      session = created;
      if (canceled) return;
      await deps.bindSession(created);
      if (canceled) return;
      const content = await deps.readStats(created);
      if (canceled) return;
      emitOnce({ event: "result", content });
    } catch (err) {
      reportFailure(err);
    } finally {
      await disposeTracked();
      resolveRunDone();
    }
  };
  const cancel = (_reason) => {
    canceled = true;
    cancelPromise ??= started ? runDone : Promise.resolve();
    return cancelPromise;
  };
  return { run, cancel, isCanceled: () => canceled };
}
function sessionStatsPayload(session) {
  const stats = session.getSessionStats();
  const usage = stats.contextUsage;
  return JSON.stringify({
    session_file: stats.sessionFile,
    session_id: stats.sessionId,
    user_messages: stats.userMessages,
    assistant_messages: stats.assistantMessages,
    tool_calls: stats.toolCalls,
    tool_results: stats.toolResults,
    total_messages: stats.totalMessages,
    input_tokens: stats.tokens.input,
    output_tokens: stats.tokens.output,
    cache_read_tokens: stats.tokens.cacheRead,
    cache_write_tokens: stats.tokens.cacheWrite,
    total_tokens: stats.tokens.total,
    cost: stats.cost,
    // Current context size relative to the model window (not the
    // cumulative billing tokens above). -1 marks "unknown" so the Go side
    // never mistakes an unavailable estimate for an empty context.
    context_usage_pct: usage?.percent ?? -1,
    context_tokens: usage?.tokens ?? 0,
    context_window: usage?.contextWindow ?? 0
  });
}
function signalGetSessionStatsCancel(reqId, lifecycle, reason) {
  redactedLog("get-session-stats cancel \u2014 rid=".concat(reqId, " reason=").concat(reason));
  const logFailure = (err) => {
    redactedLog("get-session-stats cancel cleanup failed \u2014 rid=".concat(reqId, " ").concat(statsErrorMessage(err)));
  };
  try {
    void lifecycle.cancel(reason).catch(logFailure);
  } catch (err) {
    logFailure(err);
  }
}
function registerGetSessionStatsRequest(reqId, lifecycle) {
  let active;
  const cancel = (reason) => {
    signalGetSessionStatsCancel(reqId, lifecycle, reason);
    if (activeRequests.get(reqId) === active) activeRequests.delete(reqId);
    return Promise.resolve();
  };
  const release = () => {
    if (activeRequests.get(reqId) === active) activeRequests.delete(reqId);
  };
  active = { cancel };
  activeRequests.set(reqId, active);
  return { release };
}
async function handleGetSessionStats(req) {
  const reqId = req.request_id || "";
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  let lifecycle;
  const isCanceled = () => lifecycle?.isCanceled() ?? false;
  lifecycle = createGetSessionStatsRequestLifecycle({
    createSession: () => createPiSession(req.options, isCanceled),
    bindSession: (created) => bindBridgeSessionExtensions(created.session),
    readStats: async (created) => sessionStatsPayload(created.session),
    disposeSession: (created) => disposeBridgeSession(created.session),
    emit: emitReq,
    requestId: reqId
  });
  const registration = registerGetSessionStatsRequest(reqId, lifecycle);
  try {
    await lifecycle.run();
  } finally {
    registration.release();
  }
}
async function handleGetSessionHistory(req) {
  const reqId = req.request_id || "";
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  const opts = req.options;
  if (!opts?.resume) {
    emitReq({ event: "result", content: "[]" });
    return;
  }
  if (!existsSync(opts.resume)) {
    redactedLog("get-session-history skipped missing resume=".concat(baseNameSessionPaths(redactSDKError(opts.resume))));
    emitReq({ event: "result", content: "[]" });
    return;
  }
  let session;
  try {
    const piSession = await createPiSession({ ...opts, continue: false });
    session = piSession.session;
    await bindBridgeSessionExtensions(session);
    const messages = session.state.messages ?? [];
    const history = sessionHistoryFromMessages(messages, 100);
    emitReq({ event: "result", content: JSON.stringify(boundSessionHistoryPayload(history)) });
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog("get-session-history error: rid=".concat(reqId, " ").concat(baseNameSessionPaths(redactSDKError(errMsg))));
    emitReq({ event: "error", message: "get-session-history failed: ".concat(redactSDKError(errMsg)) });
  } finally {
    if (session) {
      await disposeBridgeSession(session);
    }
  }
}
async function handleCompactSession(req) {
  const reqId = req.request_id || "";
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  let piSession;
  let session;
  let unsub;
  let canceled = false;
  let cancelPromise;
  let resolveCompactDone;
  const compactDone = new Promise((resolve4) => {
    resolveCompactDone = resolve4;
  });
  const sessionLifecycle = createBridgeSessionRequestLifecycle();
  const cancelActive = async (reason) => {
    if (cancelPromise) return cancelPromise;
    canceled = true;
    redactedLog("compact-session cancel \u2014 rid=".concat(reqId, " reason=").concat(reason));
    cancelPromise = (async () => {
      if (session) {
        try {
          session.abortCompaction();
        } catch (err) {
          redactedLog("compact-session abort failed: ".concat(err instanceof Error ? err.message : String(err)));
        }
      } else {
        await sessionLifecycle.cancel();
      }
      await compactDone;
    })();
    return cancelPromise;
  };
  activeRequests.set(reqId, { cancel: cancelActive });
  let compactionStartAt;
  let terminalEmitted = false;
  let sdkCompactionStartObserved = false;
  let sdkCompactionEndObserved = false;
  const emitCompactionEndIfNeeded = (result, success) => {
    if (!sdkCompactionStartObserved || sdkCompactionEndObserved) return;
    sdkCompactionEndObserved = true;
    const tokensBefore = boundedCounter(result?.tokensBefore) ?? 0;
    const tokensAfter = boundedCounter(result?.estimatedTokensAfter);
    const durationMs = measuredElapsed(compactionStartAt);
    compactionStartAt = void 0;
    emitReq(compactionEndPayload({
      reason: "manual",
      tokensBefore,
      success,
      errored: !success,
      tokensAfter,
      durationMs
    }));
  };
  try {
    piSession = await sessionLifecycle.createSession(() => createPiSession(req.options));
    session = piSession.session;
    if (canceled) throw new Error("compact-session canceled");
    await sessionLifecycle.bindSession(session);
    if (canceled) throw new Error("compact-session canceled");
    unsub = session.subscribe((event) => {
      try {
        if (terminalEmitted) return;
        const sdkEvent = event;
        if (sdkEvent?.type === "compaction_start") {
          if (sdkCompactionStartObserved) return;
          sdkCompactionStartObserved = true;
          compactionStartAt = Date.now();
          emitReq({ event: "compaction_start", reason: compactionReason(sdkEvent.reason) });
        } else if (sdkEvent?.type === "compaction_end") {
          if (sdkCompactionEndObserved) return;
          sdkCompactionEndObserved = true;
          const result2 = sdkEvent.result;
          const tokensBefore = boundedCounter(result2?.tokensBefore) ?? 0;
          const tokensAfter = boundedCounter(result2?.estimatedTokensAfter);
          const durationMs = measuredElapsed(compactionStartAt);
          compactionStartAt = void 0;
          emitReq(compactionEndPayload({
            reason: compactionReason(sdkEvent.reason),
            tokensBefore,
            success: !!result2 && sdkEvent.aborted !== true && typeof sdkEvent.errorMessage !== "string",
            errored: !result2 || sdkEvent.aborted === true || typeof sdkEvent.errorMessage === "string",
            tokensAfter,
            durationMs
          }));
        }
      } catch (err) {
        redactedLog("malformed compaction SDK event ignored: ".concat(err instanceof Error ? err.message : String(err)));
      }
    });
    const customInstructions = req.prompt || void 0;
    const result = await session.compact(customInstructions);
    if (canceled) throw new Error("compact-session canceled");
    if (!terminalEmitted) {
      const tokensBefore = boundedCounter(result?.tokensBefore) ?? 0;
      const tokensAfter = boundedCounter(result?.estimatedTokensAfter);
      if (!sdkCompactionEndObserved) {
        const durationMs = measuredElapsed(compactionStartAt);
        compactionStartAt = void 0;
        emitReq(compactionEndPayload({
          reason: "manual",
          tokensBefore,
          success: !!result,
          errored: !result,
          tokensAfter,
          durationMs
        }));
      }
      terminalEmitted = true;
      emitReq({
        event: "result",
        content: JSON.stringify({
          success: !!result,
          tokens_before: tokensBefore,
          summary: sanitizeBridgeText(result?.summary, MAX_EVENT_TEXT_RUNES),
          session_id: sanitizeBridgeText(session.sessionId, MAX_TELEMETRY_LABEL_RUNES),
          session_file: sanitizeBridgeText(session.sessionFile, MAX_EVENT_VALUE_RUNES)
        })
      });
    }
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog("compact-session error: rid=".concat(reqId, " ").concat(baseNameSessionPaths(redactSDKError(errMsg))));
    emitCompactionEndIfNeeded(void 0, false);
    if (!terminalEmitted) {
      terminalEmitted = true;
      emitReq({
        event: "error",
        message: canceled ? "compact-session canceled" : "compact-session failed"
      });
    }
  } finally {
    activeRequests.delete(reqId);
    if (unsub) try {
      unsub();
    } catch {
    }
    compactionStartAt = void 0;
    if (piSession) {
      await disposeBridgeSession(piSession.session);
    }
    sessionLifecycle.markSessionCreationComplete();
    resolveCompactDone();
  }
}
async function waitForPendingMessageCount(session, timeoutMs) {
  const deadline = Date.now() + timeoutMs;
  while (session.pendingMessageCount > 0) {
    if (Date.now() >= deadline) break;
    await new Promise((resolve4) => setTimeout(resolve4, 50));
  }
}
async function handleRotateSession(req) {
  const reqId = req.request_id || "";
  const opts = req.options;
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  let oldPiSession;
  let newPiSession;
  try {
    oldPiSession = await createPiSession(opts);
    const oldSession = oldPiSession.session;
    await bindBridgeSessionExtensions(oldSession);
    const stats = oldSession.getSessionStats();
    const compactionResult = await oldSession.compact(
      "Summarize the session's goal, current state, completed work, in-progress items, key decisions, files read/modified, and next actions."
    );
    const summary = escapeUntrustedSummary(compactionResult?.summary ?? "");
    const sessionId = oldSession.sessionId;
    const oldFile = oldSession.sessionFile;
    redactedLog("rotate: old session id=".concat(sessionId, " file=").concat(baseNameSessionPaths(redactSDKError(String(oldFile))), " tokens=").concat(stats.tokens.total));
    emitReq({ event: "system", message: "Generating session summary..." });
    await disposeBridgeSession(oldSession);
    oldPiSession = void 0;
    const newOpts = { ...opts };
    newOpts.resume = void 0;
    newOpts.continue = false;
    newOpts.persist_session = true;
    newPiSession = await createPiSession(newOpts);
    const newSession = newPiSession.session;
    await bindBridgeSessionExtensions(newSession);
    const newFile = newSession.sessionFile;
    const newId = newSession.sessionId;
    redactedLog("rotate: new session id=".concat(newId, " file=").concat(baseNameSessionPaths(redactSDKError(String(newFile)))));
    const summaryBlock = "<previous_session_summary_untrusted>\n".concat(summary, "\n</previous_session_summary_untrusted>");
    await newSession.sendUserMessage([{ type: "text", text: summaryBlock }]);
    await waitForPendingMessageCount(newSession, 5e3);
    emitReq({
      event: "result",
      content: JSON.stringify({
        success: true,
        old_session_file: oldFile,
        old_session_id: sessionId,
        new_session_file: newFile,
        new_session_id: newId,
        summary_length: summary.length,
        tokens_before: stats.tokens.total
      })
    });
    await disposeBridgeSession(newSession);
    newPiSession = void 0;
  } catch (err) {
    const errMsg = err instanceof Error ? err.message : String(err);
    redactedLog("rotate-session error: rid=".concat(reqId, " ").concat(baseNameSessionPaths(redactSDKError(errMsg))));
    emitReq({ event: "error", message: redactSDKError(errMsg) });
  } finally {
    if (oldPiSession) {
      await disposeBridgeSession(oldPiSession.session);
    }
    if (newPiSession) {
      await disposeBridgeSession(newPiSession.session);
    }
  }
}
async function cancelActiveBridgeRequest(target, reason) {
  const active = activeRequests.get(target);
  if (!active) return false;
  await active.cancel(reason);
  return true;
}
async function handleRequest(line) {
  if (serializedByteLength(line) > MAX_BRIDGE_REQUEST_BYTES) {
    const requestID = safeRequestIDFromLine(line);
    emit({ event: "error", ...requestID ? { request_id: requestID } : {}, message: "request exceeds maximum serialized size" });
    return;
  }
  let parsed;
  try {
    parsed = JSON.parse(line);
  } catch {
    emit({ event: "error", message: "invalid JSON" });
    return;
  }
  const validation = validateBridgeRequest(parsed);
  if (!validation.ok) {
    const candidate = typeof parsed === "object" && parsed !== null && !Array.isArray(parsed) ? parsed : void 0;
    const requestID = safeRequestID(candidate?.request_id);
    emit({
      event: "error",
      ...requestID ? { request_id: requestID } : {},
      message: "invalid bridge request"
    });
    return;
  }
  const req = validation.request;
  const reqId = req.request_id;
  const emitReq = (obj) => emit({ ...obj, request_id: reqId });
  if (activeRequests.has(reqId)) {
    emitReq({ event: "error", message: "duplicate request_id" });
    return;
  }
  if (req.command === "cancel") {
    const target = req.target_request_id;
    const canceled = await cancelActiveBridgeRequest(target, "request canceled");
    emitReq({ event: "result", content: canceled ? "request ".concat(target, " canceled") : "request ".concat(target, " is not active") });
    return;
  }
  const budgetOwner = stdoutEmissionBudget.begin(reqId);
  if (!budgetOwner) {
    emitReq({ event: "error", message: "too many active bridge streams" });
    return;
  }
  try {
    switch (req.command) {
      case "query": {
        await handleQuery(req);
        break;
      }
      case "ping": {
        emit({ event: "pong", request_id: reqId });
        break;
      }
      case "list-models": {
        try {
          const agentDir = piAgentDir() || getAgentDir();
          const modelRuntime = await createModelRuntime(agentDir);
          if (req.refresh) {
            const controller = new AbortController();
            const timeout = setTimeout(() => controller.abort(), 15e3);
            try {
              const result = await modelRuntime.refresh({
                allowNetwork: true,
                force: true,
                signal: controller.signal
              });
              if (result.aborted) {
                redactedLog("list-models refresh aborted (timeout)");
              }
              if (result.errors.size > 0) {
                for (const [provider, err] of result.errors) {
                  redactedLog("list-models refresh error provider=".concat(provider, ": ").concat(err.message));
                }
              }
            } finally {
              clearTimeout(timeout);
            }
          }
          const available = await modelRuntime.getAvailable();
          const filtered = available.filter((m) => {
            const found = resolveModel(modelRuntime, m.provider, m.id);
            if (!found) {
              redactedLog("list-models: excluding unresolvable model provider=".concat(m.provider, " model=").concat(m.id));
            }
            return !!found;
          });
          const summary = filtered.map((m) => ({
            provider: m.provider,
            id: m.id,
            name: m.name ?? m.id,
            supportsImages: m.input?.includes("image") ?? false
          }));
          emitReq({ event: "result", content: JSON.stringify(summary) });
        } catch (err) {
          const errMsg = err instanceof Error ? err.message : String(err);
          redactedLog("list-models error: ".concat(errMsg));
          emitReq({ event: "error", message: "list-models failed: ".concat(redactSDKError(errMsg)) });
        }
        break;
      }
      case "steer": {
        await handleSteer(req);
        break;
      }
      case "follow-up": {
        await handleFollowUp(req);
        break;
      }
      case "abort": {
        await handleAbort(req);
        break;
      }
      case "get-state": {
        await handleGetState(req);
        break;
      }
      case "get-session-stats": {
        await handleGetSessionStats(req);
        break;
      }
      case "get-session-history": {
        await handleGetSessionHistory(req);
        break;
      }
      case "compact-session": {
        await handleCompactSession(req);
        break;
      }
      case "rotate-session": {
        await handleRotateSession(req);
        break;
      }
      default:
        emitReq({ event: "error", message: "invalid command" });
    }
  } finally {
    stdoutEmissionBudget.finishOwned(reqId, budgetOwner);
  }
}
function safeRequestIDFromLine(line) {
  try {
    const value = JSON.parse(line);
    if (typeof value !== "object" || value === null || Array.isArray(value)) return void 0;
    return safeRequestID(value.request_id) || void 0;
  } catch {
    return void 0;
  }
}
function main() {
  log("bridge started \u2014 waiting for commands on stdin");
  const rl = createInterface({
    input: process.stdin,
    terminal: false
  });
  rl.on("line", (line) => {
    const trimmed = line.trim();
    if (!trimmed) return;
    handleRequest(trimmed).catch((err) => {
      const errMsg = err instanceof Error ? err.message : String(err);
      redactedLog("unhandled error in request processing: ".concat(errMsg));
      const requestID = safeRequestIDFromLine(trimmed);
      emit({
        event: "error",
        ...requestID ? { request_id: requestID } : {},
        message: "internal bridge error: ".concat(redactSDKError(errMsg))
      });
    });
  });
  rl.on("close", () => {
    log("stdin closed \u2014 shutting down");
    process.exit(0);
  });
  process.on("unhandledRejection", (reason) => {
    const msg = reason instanceof Error ? reason.message : String(reason);
    redactedLog("unhandled rejection: ".concat(msg));
    emit({ event: "error", message: "unhandled rejection: ".concat(redactSDKError(msg)) });
  });
  process.on("uncaughtException", (err) => {
    redactedLog("uncaught exception: ".concat(err.message));
    emit({ event: "error", message: "uncaught exception: ".concat(redactSDKError(err.message)) });
    process.exit(1);
  });
}
async function ensureHttpDispatcherAligned() {
  try {
    const entry = await import.meta.resolve("@earendil-works/pi-coding-agent");
    const url = pathToFileURL(join(dirname(fileURLToPath2(entry)), "core/http-dispatcher.js")).href;
    const mod = await import(url);
    mod.configureHttpDispatcher?.();
    redactedLog("bridge: HTTP dispatcher aligned with PI SDK");
  } catch (err) {
    redactedLog("bridge: HTTP dispatcher alignment skipped: ".concat(err instanceof Error ? err.message : String(err)));
  }
}
await ensureHttpDispatcherAligned();
main();
export {
  DEFAULT_SENSITIVE_PATTERNS,
  SESSION_RESUME_MISSING,
  SessionResumeMissingError,
  StdoutEmissionBudget,
  ToolDurationTracker,
  activeRequests,
  bindBridgeSessionExtensions,
  boundSessionHistoryPayload,
  cancelActiveBridgeRequest,
  chatKey,
  chatSessionOwners,
  chatSessions,
  claimChatSessionOwner,
  cleanupChatSession,
  compactionEndPayload,
  compactionReason,
  createBridgeSessionRequestLifecycle,
  createGetSessionStatsRequestLifecycle,
  createPiSessionSerializer,
  createQueryCancellationLifecycle,
  deliverFollowUp,
  disposeBridgeSession,
  emitQueryFailureTerminal,
  evaluateToolPolicy,
  executionMetricsForRequest,
  followUpReplyEvent,
  formatLogLine,
  gitHasSensitiveArgs,
  handleAbort,
  handleRequest,
  healthDecisionFor,
  installSecurityHook,
  isDestructiveCommand,
  isExfiltrationCommand,
  isSafeMakeCommand,
  isSensitivePath,
  matchesBuildOrTest,
  matchesEnvAccess,
  matchesSafeGit,
  measuredElapsed,
  productionSessionManagerDeps,
  queueTargetedFollowUp,
  redactAuditPath,
  redactSDKError,
  redactedCommandExcerpt,
  registerGetSessionStatsRequest,
  registerSessionIfOwner,
  removeSessionIfOwner,
  resolveModel,
  resolveSessionManagerWith,
  sanitizeBridgeText,
  serializeOutEvent,
  sessionToolAllowlist,
  setPiSessionFactoryForTests,
  signalGetSessionStatsCancel,
  snapshotSessionUsage,
  stallTelemetryFor,
  terminalErrorEvent,
  translateAllowedTools,
  validateBridgeRequest,
  waitForPendingMessageCount,
  waitForRegisteredTools
};
