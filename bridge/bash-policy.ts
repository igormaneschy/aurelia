import { isAbsoluteCLIPath, tokenizeCronCommand } from "./cron-cli-command";

// Lexer and hard checks for one Bash command.
//
// parseBash splits a command into segments at | & ; ( ) ` newline < > and $( ). A
// word's text is its value with quotes removed; $'..' and $".." are quoted words.
// Inside double quotes, $( ) and backticks are commands of their own (subs). Inside
// single quotes everything is literal.
//
// Command rules judge the judged form of each word: a quoted word containing
// whitespace becomes a placeholder, every other word keeps its value. Token rules
// (sensitive names, the daemon binary) judge each word's value.

export interface BashToken {
  text: string;
  quoted: boolean;
  judged: string;
  subs: string[];
}

export interface HardHit {
  rule: string;
  reason: string;
}

interface Word {
  text: string;
  subs: string[];
  quoted: boolean;
  spaced: boolean;
}

interface Lexer {
  segments: BashToken[][];
  word: Word | null;
  unbalanced: boolean;
}

interface Part {
  text: string;
  subs: string[];
  end: number;
  closed: boolean;
}

const OPERATORS = new Set(["&", "|", ";", "(", ")", "`", "\n", "\r", "<", ">"]);
// Files whose name alone identifies daemon state. Matched on the basename.
const STATE_FILES = new Set(["cron.db", "aurelia.db", "audit.log", "audit-enforcement.log"]);
// Daemon CLI verbs an agent may reach from Bash. Anything else is a hard block.
const GRANTED_VERBS = new Set(["cron add", "cron once", "telegram react"]);
const SHELLS = new Set(["bash", "sh", "zsh"]);
// Commands that run another command. Leading assignments and their options are skipped.
const ASSIGNMENT = /^[A-Za-z_][A-Za-z0-9_]*=/;
const PLACEHOLDER = "_";
const SENSITIVE_REASON = "access to sensitive path blocked";

export function parseBash(command: string): { segments: BashToken[][]; unbalanced: boolean } {
  const lex: Lexer = { segments: [[]], word: null, unbalanced: false };
  let i = 0;
  while (i < command.length) i = step(command, i, lex);
  endWord(lex);
  return { segments: lex.segments.filter((seg) => seg.length > 0), unbalanced: lex.unbalanced };
}

// bashQuotesUnbalanced is true when a quote is never closed. Such a command is
// recorded as composition, and its raw text is still scanned for sensitive names.
export function bashQuotesUnbalanced(command: string): boolean {
  return parseBash(command).unbalanced;
}

// step consumes one lexical unit at i and returns the next index.
function step(cmd: string, i: number, lex: Lexer): number {
  const ch = cmd[i];
  const next = cmd[i + 1];
  if (ch === "\\") return escapeChar(cmd, i, lex);
  if (ch === "'" || ch === '"') return quotedPart(cmd, i, lex);
  if (ch === "$" && (next === "'" || next === '"')) return i + 1;
  if (ch === " " || ch === "\t") {
    endWord(lex);
    return i + 1;
  }
  if (ch === "$" && next === "(") return breakSegment(lex, i + 2);
  if (OPERATORS.has(ch)) return breakSegment(lex, i + 1);
  appendText(lex, ch);
  return i + 1;
}

function breakSegment(lex: Lexer, next: number): number {
  endWord(lex);
  lex.segments.push([]);
  return next;
}

// escapeChar: outside quotes a backslash makes the next character literal.
function escapeChar(cmd: string, i: number, lex: Lexer): number {
  const next = cmd[i + 1];
  if (next === undefined) {
    appendText(lex, "\\");
    return i + 1;
  }
  if (next !== "\n") appendText(lex, next);
  return i + 2;
}

function quotedPart(cmd: string, i: number, lex: Lexer): number {
  const part = cmd[i] === "'" ? readSingle(cmd, i + 1) : readDouble(cmd, i + 1);
  if (!part.closed) lex.unbalanced = true;
  const word = currentWord(lex);
  word.text += part.text;
  word.subs.push(...part.subs);
  word.quoted = true;
  if (/\s/.test(part.text)) word.spaced = true;
  return part.end;
}

// readSingle reads literal text up to the closing single quote.
function readSingle(cmd: string, start: number): Part {
  const close = cmd.indexOf("'", start);
  const end = close === -1 ? cmd.length : close;
  return { text: cmd.slice(start, end), subs: [], end: end + 1, closed: close !== -1 };
}

// readDouble reads double-quoted text. \" \\ \$ and \` are escapes; $( ) and backticks
// are kept as commands, not as text.
function readDouble(cmd: string, start: number): Part {
  let text = "";
  const subs: string[] = [];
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

// matchParen returns the index of the ')' that closes a $( opened before start. It
// skips single-quoted, double-quoted and backslash-escaped characters, so a
// parenthesis inside quotes does not end the substitution.
function matchParen(cmd: string, start: number): number {
  let depth = 1;
  let quote: string | null = null;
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
function currentWord(lex: Lexer): Word {
  if (!lex.word) lex.word = { text: "", subs: [], quoted: false, spaced: false };
  return lex.word;
}

function appendText(lex: Lexer, ch: string): void {
  currentWord(lex).text += ch;
}

function endWord(lex: Lexer): void {
  const w = lex.word;
  if (!w) return;
  lex.segments[lex.segments.length - 1].push({
    text: w.text,
    quoted: w.quoted,
    judged: w.spaced ? PLACEHOLDER : w.text,
    subs: w.subs,
  });
  lex.word = null;
}

// commandWords drops leading assignments and wrapper commands (env, nohup, sudo, ...)
// with their options, so the command that actually runs is the one judged.
export function commandWords(seg: BashToken[]): BashToken[] {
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

// skipWrapperArgs skips a wrapper's options (with their values) and its positional
// arguments, and returns the index of the command it runs.
function skipWrapperArgs(seg: BashToken[], from: number, spec: WrapperSpec): number {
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

// remotePayload returns the remote command of ssh or sftp: the words after the host,
// joined. A quoted remote command is therefore judged as a command.
function remotePayload(words: BashToken[]): string[] {
  let i = 1;
  while (i < words.length && words[i].text.startsWith("-")) {
    i += REMOTE_VALUE_FLAGS.has(words[i].text) ? 2 : 1;
  }
  const rest = words.slice(i + 1);
  return i < words.length && rest.length > 0 ? [rest.map((t) => t.text).join(" ")] : [];
}
// nestedCommands lists the text a segment hands to a shell (bash -c, sh -c, eval) and
// the $( ) and backtick bodies inside double quotes. Each is checked as a command.
export function nestedCommands(segments: BashToken[][]): string[] {
  return segments.flatMap((seg) => [...shellPayloads(commandWords(seg)), ...seg.flatMap((tok) => tok.subs)]);
}

// Wrapper commands run their argument as a command. flags are options that take a
// value (skipped with it); positionals are arguments before the command (timeout's duration).
interface WrapperSpec {
  flags: string[];
  positionals: number;
}

const WRAPPERS = new Map<string, WrapperSpec>([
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
  ["unbuffer", { flags: [], positionals: 0 }],
]);
// ssh and sftp: options that take a value; the first other word is the host.
const REMOTE_SHELLS = new Set(["ssh", "sftp"]);
const REMOTE_VALUE_FLAGS = new Set(["-b", "-c", "-D", "-E", "-e", "-F", "-I", "-i", "-J", "-L", "-l", "-m", "-O", "-o", "-P", "-p", "-Q", "-R", "-S", "-W", "-w"]);
function shellPayloads(words: BashToken[]): string[] {
  if (REMOTE_SHELLS.has(basename(words[0]?.text ?? ""))) return remotePayload(words);
  const head = basename(words[0]?.text ?? "");
  if (head === "eval") {
    const body = words.slice(1).map((t) => t.text).join(" ");
    return body === "" ? [] : [body];
  }
  if (!SHELLS.has(head)) return [];
  const flag = words.findIndex((t, i) => i > 0 && /^-[a-zA-Z]*c$/.test(t.text));
  return flag !== -1 && words[flag + 1] ? [words[flag + 1].text] : [];
}

// bashHardViolation applies the token rules: sensitive names, state files, the daemon
// binary and the daemon CLI verb. Command rules are applied by the caller.
export function bashHardViolation(
  command: string,
  cliPath: string | undefined,
  isSensitive: (token: string) => boolean,
): HardHit | undefined {
  const { segments, unbalanced } = parseBash(command);
  if (unbalanced) {
    const raw = command.split(/[\s"'`;&|()<>]+/).filter((t) => t !== "");
    if (raw.some((t) => isSensitive(t))) return { rule: "sensitive_path", reason: SENSITIVE_REASON };
  }
  for (const seg of segments) {
    const hit = segmentViolation(seg, cliPath, isSensitive);
    if (hit) return hit;
  }
  return undefined;
}

function segmentViolation(
  seg: BashToken[],
  cliPath: string | undefined,
  isSensitive: (token: string) => boolean,
): HardHit | undefined {
  const words = commandWords(seg);
  return tokenViolation(seg, words[0], cliPath, isSensitive) ?? daemonVerbViolation(words, cliPath);
}

function tokenViolation(
  seg: BashToken[],
  head: BashToken | undefined,
  cliPath: string | undefined,
  isSensitive: (token: string) => boolean,
): HardHit | undefined {
  for (const tok of seg) {
    const hit = singleTokenViolation(tok, head, cliPath, isSensitive);
    if (hit) return hit;
  }
  return undefined;
}

function singleTokenViolation(
  tok: BashToken,
  head: BashToken | undefined,
  cliPath: string | undefined,
  isSensitive: (token: string) => boolean,
): HardHit | undefined {
  if (STATE_FILES.has(basename(tok.text))) {
    return { rule: "state_file", reason: "access to daemon state file blocked" };
  }
  if (cliPath && tok !== head && tok.text === cliPath) {
    return { rule: "daemon_binary", reason: "use of the daemon binary outside the granted command blocked" };
  }
  if (judgedValues(tok).some((v) => isSensitive(v))) return { rule: "sensitive_path", reason: SENSITIVE_REASON };
  return undefined;
}

// judgedValues lists what one word may name: the word itself and the value after its
// first "=", so --file=.env and F=.env are judged. A quoted word with spaces is prose
// and is not judged unless it is path-like.
function judgedValues(tok: BashToken): string[] {
  const eq = tok.text.indexOf("=");
  const values = eq === -1 ? [tok.text] : [tok.text, tok.text.slice(eq + 1)];
  return values.filter((v) => !tok.quoted || !/\s/.test(v) || looksPathLike(v));
}

// daemonVerbViolation refuses any daemon CLI verb outside the granted set. words is
// the command after wrappers, so `nohup aurelia cron list` is judged as `aurelia cron list`.
function daemonVerbViolation(words: BashToken[], cliPath: string | undefined): HardHit | undefined {
  const first = words[0]?.text ?? "";
  if (first === "" || !(basename(first) === "aurelia" || (cliPath !== undefined && first === cliPath))) {
    return undefined;
  }
  const verb = words[1]?.text === "cron" ? `cron ${words[2]?.text ?? ""}` : `${words[1]?.text ?? ""} ${words[2]?.text ?? ""}`;
  if (GRANTED_VERBS.has(verb.trim())) return undefined;
  return { rule: "daemon_cli", reason: "daemon CLI verb not granted to the agent" };
}

// isAllowedReactCommand matches exactly the reaction shape the chat prompt uses:
// <daemon path> telegram react <chat id> <message id> <emoji>, with no composition.
export function isAllowedReactCommand(command: string, cliPath: string): boolean {
  if (!isAbsoluteCLIPath(cliPath)) return false;
  const tokens = tokenizeCronCommand(command);
  if (tokens === null || tokens.length !== 6) return false;
  const [bin, group, verb, chat, message, emoji] = tokens;
  return (
    bin === cliPath &&
    group === "telegram" &&
    verb === "react" &&
    /^-?[1-9][0-9]*$/.test(chat) &&
    /^[1-9][0-9]*$/.test(message) &&
    emoji.length > 0 &&
    !emoji.startsWith("-") &&
    !/\s/.test(emoji)
  );
}

function basename(path: string): string {
  const i = path.lastIndexOf("/");
  return i < 0 ? path : path.slice(i + 1);
}

function looksPathLike(text: string): boolean {
  return text.includes("/") || text.startsWith("~");
}
// AUDIT_PROGRAMS is the fixed list of programs an audit record may name. Any other program
// is recorded as "other", so a private command name or a path never reaches the log.
const AUDIT_PROGRAMS = new Set([
  "go", "npm", "npx", "git", "make", "ls", "cat", "grep", "rg", "find", "sed", "head", "tail", "wc",
  "python3", "node", "jq", "sqlite3", "curl", "wget", "nc", "ssh", "scp", "rsync", "sftp", "cp", "mv",
  "mkdir", "touch", "echo", "printf", "cd", "awk", "sh", "bash", "aurelia",
]);

// auditProgram returns the program a Bash command runs, for the audit record: the command
// word of each segment, after wrappers. A composed command records "other" when any segment
// runs a program outside AUDIT_PROGRAMS.
export function auditProgram(command: string): string {
  const programs = parseBash(command).segments.map((seg) => basename(commandWords(seg)[0]?.text ?? ""));
  const known = programs.filter((name) => name !== "");
  if (known.length === 0 || known.some((name) => !AUDIT_PROGRAMS.has(name))) return "other";
  return known[0];
}
