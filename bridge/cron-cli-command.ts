// Strict matcher for the single Bash command an agent may run to schedule a
// job through the daemon's own CLI:
//
//   "<daemon path>" cron add|once "<expr or time>" "<prompt>" [--chat-id N] [--thread-id N] [--owner-user-id N] [--cwd "<absolute path>"]
//
// It is deliberately narrower than the CLI. Quoting is single or double quotes
// only, and any unquoted shell operator, glob, brace, tilde or comment denies
// the command. The daemon path comes from the daemon, never from the model, and
// must be absolute; an empty or relative path allows nothing.

// Flags the agent may pass, with the value shape each accepts. Other CLI flags
// (--mcp-server, --allow-memory-admin, ...) are never granted here.
// isSafeCwdValue accepts an absolute directory with no dot-dot segment and no
// quote, dollar, backtick or backslash. Control characters are refused for the
// whole command by NEVER_ALLOWED. The prompt applies the same rule.
function isSafeCwdValue(value: string): boolean {
  return value.startsWith("/") && !value.split("/").includes("..") && !/["$`\\]/.test(value);
}

const ALLOWED_FLAGS = new Map<string, (value: string) => boolean>([
  ["--chat-id", (value) => /^-?[1-9][0-9]*$/.test(value)],
  ["--thread-id", (value) => /^[1-9][0-9]*$/.test(value)],
  ["--owner-user-id", (value) => /^[1-9][0-9]*$/.test(value)],
  ["--cwd", isSafeCwdValue],
]);

// Unquoted characters that are operators, globs, expansions or comments.
const UNQUOTED_OPERATORS = new Set([..."*?[]{}~;&|()<>#!"]);

// Refused everywhere, even inside quotes: backslash, dollar, backtick and every
// control character except tab (a separator) and space.
const NEVER_ALLOWED = /[\\$`\x00-\x08\x0a-\x1f\x7f]/;

// A word is a run of quoted and bare pieces with no unquoted space or tab. Only
// ASCII space and tab separate words, as in the shell; other Unicode spaces are
// ordinary characters and fall under the bare-character rules below.
const WORD = String.raw`(?:'[^']*'|"[^"]*"|[^ \t'"])+`;
const COMMAND_SHAPE = new RegExp(String.raw`^[ \t]*(?:${WORD}(?:[ \t]+${WORD})*)?[ \t]*$`);
const WORD_PATTERN = new RegExp(WORD, "g");
const QUOTED_OR_BARE = /'([^']*)'|"([^"]*)"|([^'"]+)/g;

// tokenizeCronCommand splits a command into words, honouring single and double
// quotes (no escapes). It returns null for any construct it does not accept:
// control characters, unbalanced quotes, or an unquoted shell operator.
export function tokenizeCronCommand(command: string): string[] | null {
  if (NEVER_ALLOWED.test(command) || !COMMAND_SHAPE.test(command)) return null;
  const tokens: string[] = [];
  for (const word of command.match(WORD_PATTERN) ?? []) {
    const value = unquoteWord(word);
    if (value === null) return null;
    tokens.push(value);
  }
  return tokens;
}

// unquoteWord returns the word's text with its quotes removed, or null when an
// unquoted piece holds a shell operator, glob, expansion or comment marker.
function unquoteWord(word: string): string | null {
  let value = "";
  for (const [, single, double, bare] of word.matchAll(QUOTED_OR_BARE)) {
    if (bare === undefined) {
      value += single ?? double;
    } else if ([...bare].some((ch) => UNQUOTED_OPERATORS.has(ch))) {
      return null;
    } else {
      value += bare;
    }
  }
  return value;
}

// isAbsoluteCLIPath accepts only an absolute path with no control characters.
export function isAbsoluteCLIPath(path: string): boolean {
  return path.startsWith("/") && !/[\x00-\x1f\x7f]/.test(path);
}

// isAllowedCronCLICommand reports whether command is exactly one scheduling
// invocation of cliPath. Existing policy checks run before this; this function
// only decides the shape of the one command that is left.
export function isAllowedCronCLICommand(command: string, cliPath: string): boolean {
  if (!isAbsoluteCLIPath(cliPath)) return false;
  const tokens = tokenizeCronCommand(command);
  if (tokens === null || tokens.length < 5) return false;
  const [binary, group, verb, expr, prompt, ...flags] = tokens;
  if (binary !== cliPath || group !== "cron") return false;
  if (verb !== "add" && verb !== "once") return false;
  return isPositional(expr) && isPositional(prompt) && flagsAllowed(flags);
}

function isPositional(value: string): boolean {
  return value.length > 0 && !value.startsWith("-");
}

// flagsAllowed requires flag/value pairs, each flag known, shaped and at most once.
function flagsAllowed(args: string[]): boolean {
  if (args.length % 2 !== 0) return false;
  const seen = new Set<string>();
  for (let i = 0; i < args.length; i += 2) {
    const flag = args[i];
    const shape = ALLOWED_FLAGS.get(flag);
    if (shape === undefined || seen.has(flag) || !shape(args[i + 1])) return false;
    seen.add(flag);
  }
  return true;
}
