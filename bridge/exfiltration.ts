import { runsNetworkTool } from "./loopback-exemption";

// Keyword rules for a request that may carry a credential. Only the listed words are
// judged; the stage split below keeps unrelated stages of one line from being joined.
export function isExfiltrationCommand(command: string): boolean {
  const lower = command.trim().toLowerCase();

  const hasNetworkTool = ["curl ", "wget ", "nc ", "ncat ", "scp ", "rsync "].some(
    (t) => lower.includes(t),
  );
  if (!hasNetworkTool) return false;

  const suspicious = [
    "$(cat ", "`cat `", "`env`", "$(env)",
    "<~", ".env", "id_rsa", "token", "secret", "password",
    "-d @", " --data @", "--data-raw", "--data-binary",
    "-F ", "--form ", "file=@",
    "| nc ", "| ncat ",
  ];
  return suspicious.some((s) => lower.includes(s));
}

interface Stage {
  text: string;
  piped: boolean;
}

interface SplitState {
  cur: string;
  quote: string;
  depth: number;
  piped: boolean;
  stages: Stage[];
}

// splitStages cuts a line at unquoted |, ||, &&, ; and newline. A stage that follows a
// single | is marked piped. Quotes and $( ) are kept whole. Undefined when a quote or
// substitution is left open.
function splitStages(command: string): Stage[] | undefined {
  const st: SplitState = { cur: "", quote: "", depth: 0, piped: false, stages: [] };
  for (let i = 0; i < command.length; i++) {
    i += stepChar(st, command, i);
  }
  if (st.quote !== "" || st.depth !== 0) return undefined;
  flush(st, false);
  return st.stages;
}

// flush ends the current stage. nextPiped says whether the stage that follows is piped.
function flush(st: SplitState, nextPiped: boolean): void {
  const text = st.cur.trim();
  if (text !== "") st.stages.push({ text, piped: st.piped });
  st.cur = "";
  st.piped = nextPiped;
}

// stepChar consumes the character at i and returns how many extra characters it used.
function stepChar(st: SplitState, command: string, i: number): number {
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

// stepUnquoted handles a character outside quotes and substitutions: quote openers and
// the stage separators.
function stepUnquoted(st: SplitState, ch: string, next: string): number {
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

// ASSIGNMENT_STAGE matches a stage that only sets a variable.
const ASSIGNMENT_STAGE = /^[A-Za-z_]\w*=/;

// exfiltrationStage returns the context of the first network stage that carries a
// credential keyword, or undefined. The context is the stage's own text, the earlier stages
// of its | or |& pipeline, and every earlier assignment stage, so a value set in one stage
// and used by a later curl or wget is judged with the substitution that produced it.
export function exfiltrationStage(command: string): string | undefined {
  const stages = splitStages(command);
  if (stages === undefined) {
    return runsNetworkTool(command) && isExfiltrationCommand(command) ? command : undefined;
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
  return undefined;
}
