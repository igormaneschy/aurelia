// Audit-only classifier of how a Bash command is composed. It names one shape for the audit
// record and decides nothing: allow, warn and block stay in bash-policy.ts. It returns no text
// from the command, and any construct it does not model is "unknown".

export type CompositionShape = "simple" | "pipe" | "sequence" | "conditional" | "redirect" | "mixed" | "unknown";
type Separator = Exclude<CompositionShape, "simple" | "mixed" | "unknown">;
type Quote = "'" | '"' | null;

const SUBSHELL_CHARS = new Set(["(", ")", "`"]);
const SEQUENCE_CHARS = new Set([";", "\n", "\r"]);

export function compositionShape(command: string): CompositionShape {
  const found = new Set<Separator>();
  let quote: Quote = null;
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
    if (last === undefined) return "unknown";
    i = last;
  }
  return quote === null ? summarize(found) : "unknown";
}

// inQuote returns the quote state after command[i], which is inside quotes. Double quotes still
// expand a command substitution, so it is "unknown" there; single quotes are literal.
function inQuote(command: string, i: number, quote: Quote): Quote | "unknown" {
  const ch = command[i];
  if (quote === "'") return ch === "'" ? null : quote;
  if (ch === '"') return null;
  if (ch === "`" || (ch === "$" && command[i + 1] === "(")) return "unknown";
  return quote;
}

// scanOperator records the separator that starts at i and returns the index of its last
// character, or undefined when the construct is outside the model.
function scanOperator(cmd: string, i: number, found: Set<Separator>): number | undefined {
  const ch = cmd[i];
  if (SUBSHELL_CHARS.has(ch)) return undefined;
  if (ch === "$") return cmd[i + 1] === "(" ? undefined : i;
  if (ch === "<" || ch === ">") return redirect(cmd, i, found);
  if (ch === "&") return ampersand(cmd, i, found);
  if (ch === "|") return pipeOrOr(cmd, i, found);
  if (SEQUENCE_CHARS.has(ch)) found.add("sequence");
  return i;
}

// ampersand: && is a conditional, &> and &>> are redirects, a lone & backgrounds (a sequence).
function ampersand(cmd: string, i: number, found: Set<Separator>): number {
  if (cmd[i + 1] === "&") {
    found.add("conditional");
    return i + 1;
  }
  if (cmd[i + 1] === ">") return redirect(cmd, i + 1, found);
  found.add("sequence");
  return i;
}

// pipeOrOr: || is a conditional, a single | is a pipe.
function pipeOrOr(cmd: string, i: number, found: Set<Separator>): number {
  if (cmd[i + 1] === "|") {
    found.add("conditional");
    return i + 1;
  }
  found.add("pipe");
  return i;
}

// redirect covers <, >, >&, <&, >|, >>, <<, <> and &> / &>> (the > is passed in at i).
function redirect(cmd: string, i: number, found: Set<Separator>): number {
  found.add("redirect");
  return "<>&|".includes(cmd[i + 1] ?? "") ? i + 1 : i;
}

function summarize(found: Set<Separator>): CompositionShape {
  if (found.size === 0) return "simple";
  if (found.size > 1) return "mixed";
  return [...found][0];
}
