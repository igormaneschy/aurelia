import { describe, it } from "node:test";
import assert from "node:assert";
import { isAllowedCronCLICommand, tokenizeCronCommand } from "./cron-cli-command.ts";

const CLI = "/usr/local/bin/aurelia";

describe("isAllowedCronCLICommand: allowed shapes", () => {
  const allowed: [string, string][] = [
    ["double-quoted add", `"${CLI}" cron add "0 9 * * 1-5" "Me mande o resumo da manhã"`],
    ["single-quoted once", `'${CLI}' cron once '2026-12-25T09:00:00-03:00' 'revisar emails'`],
    ["both quote types", `"${CLI}" cron add '0 9 * * *' "revisar 'emails' às 9h"`],
    ["flags after the prompt", `"${CLI}" cron add "0 9 * * *" "task" --chat-id -1001234 --thread-id 7 --owner-user-id 100`],
    ["negative group chat id only", `"${CLI}" cron add "0 9 * * *" "task" --chat-id -100`],
    ["unquoted path without specials", `${CLI} cron add "0 9 * * *" "task"`],
  ];
  for (const [name, command] of allowed) {
    it(name, () => assert.equal(isAllowedCronCLICommand(command, CLI), true, command));
  }
});

describe("isAllowedCronCLICommand: denied", () => {
  const denied: [string, string, string][] = [
    ["list verb", `"${CLI}" cron list`, CLI],
    ["del verb", `"${CLI}" cron del abc123`, CLI],
    ["pause verb", `"${CLI}" cron pause abc123`, CLI],
    ["resume verb", `"${CLI}" cron resume abc123`, CLI],
    ["bare aurelia", `aurelia cron add "0 9 * * *" "task"`, CLI],
    ["relative path", `./aurelia cron add "0 9 * * *" "task"`, CLI],
    ["other absolute path", `"/tmp/aurelia" cron add "0 9 * * *" "task"`, CLI],
    ["path lookalike suffix", `"/usr/local/bin/aurelia2" cron add "0 9 * * *" "task"`, CLI],
    ["path lookalike traversal", `"/usr/local/bin/../bin/aurelia" cron add "0 9 * * *" "task"`, CLI],
    ["empty configured path", `"${CLI}" cron add "0 9 * * *" "task"`, ""],
    ["relative configured path", `aurelia cron add "0 9 * * *" "task"`, "aurelia"],
    ["leading env assignment", `FOO=1 "${CLI}" cron add "0 9 * * *" "task"`, CLI],
    ["no prompt", `"${CLI}" cron add "0 9 * * *"`, CLI],
    ["empty prompt is not a positional", `"${CLI}" cron add "0 9 * * *" ""`, CLI],
    ["unquoted glob in expression", `"${CLI}" cron add 0 9 * * * "task"`, CLI],
    ["unquoted star in flag value", `"${CLI}" cron add "0 9 * * *" "task" --chat-id *`, CLI],
    ["relative unquoted --cwd", `"${CLI}" cron add "0 9 * * *" "task" --cwd work`, CLI],
    ["unknown flag --mcp-server", `"${CLI}" cron add "0 9 * * *" "task" --mcp-server git`, CLI],
    ["unknown flag --allow-memory-admin", `"${CLI}" cron add "0 9 * * *" "task" --allow-memory-admin`, CLI],
    ["flag with equals form", `"${CLI}" cron add "0 9 * * *" "task" --chat-id=-1001`, CLI],
    ["duplicate flag", `"${CLI}" cron add "0 9 * * *" "task" --chat-id -1 --chat-id -2`, CLI],
    ["flag without value", `"${CLI}" cron add "0 9 * * *" "task" --thread-id`, CLI],
    ["non-numeric chat id", `"${CLI}" cron add "0 9 * * *" "task" --chat-id abc`, CLI],
    ["zero thread id", `"${CLI}" cron add "0 9 * * *" "task" --thread-id 0`, CLI],
    ["negative owner id", `"${CLI}" cron add "0 9 * * *" "task" --owner-user-id -5`, CLI],
    ["positional looks like a flag", `"${CLI}" cron add "-x" "task"`, CLI],
    ["dollar expansion", `"${CLI}" cron add "0 9 * * *" "$HOME"`, CLI],
    ["dollar inside double quotes", `"${CLI}" cron add "0 9 * * *" "ler $X"`, CLI],
    ["backtick", `"${CLI}" cron add "0 9 * * *" "\`id\`"`, CLI],
    ["backslash", `"${CLI}" cron add "0 9 * * *" "a\\b"`, CLI],
    ["semicolon composition", `"${CLI}" cron add "0 9 * * *" "task"; rm x`, CLI],
    ["ampersand composition", `"${CLI}" cron add "0 9 * * *" "task" && id`, CLI],
    ["pipe", `"${CLI}" cron add "0 9 * * *" "task" | sh`, CLI],
    ["redirection", `"${CLI}" cron add "0 9 * * *" "task" > /tmp/x`, CLI],
    ["subshell parentheses", `"${CLI}" cron add "0 9 * * *" "task" (id)`, CLI],
    ["brace expansion", `"${CLI}" cron add "0 9 * * *" {a,b}`, CLI],
    ["tilde", `"${CLI}" cron add "0 9 * * *" ~/x`, CLI],
    ["comment marker", `"${CLI}" cron add "0 9 * * *" "task" #x`, CLI],
    ["history bang", `"${CLI}" cron add "0 9 * * *" task!`, CLI],
    ["newline", `"${CLI}" cron add "0 9 * * *" "task"\nid`, CLI],
    ["carriage return", `"${CLI}" cron add "0 9 * * *" "task"\r`, CLI],
    ["NUL byte", `"${CLI}" cron add "0 9 * * *" "task"\0`, CLI],
    ["unbalanced double quote", `"${CLI}" cron add "0 9 * * *" "task`, CLI],
    ["mismatched quotes", `"${CLI}" cron add "0 9 * * *" 'task"`, CLI],
  ];
  for (const [name, command, path] of denied) {
    it(name, () => assert.equal(isAllowedCronCLICommand(command, path), false, command));
  }
});

describe("tokenizeCronCommand", () => {
  it("keeps accents and both quote types as literal text", () => {
    assert.deepEqual(tokenizeCronCommand(`a "çã õ" 'x y'`), ["a", "çã õ", "x y"]);
  });
  it("returns null for unbalanced quotes", () => {
    assert.equal(tokenizeCronCommand(`a "b`), null);
  });
});

describe("cron CLI --cwd and adversarial tokens", () => {
  const cases: [string, string, boolean][] = [
    ["cwd absolute, double-quoted", `"${CLI}" cron add "0 9 * * *" "task" --cwd "/work/proj"`, true],
    ["cwd with a space in single quotes", `"${CLI}" cron add "0 9 * * *" "task" --cwd '/work/my proj'`, true],
    ["cwd relative", `"${CLI}" cron add "0 9 * * *" "task" --cwd work`, false],
    ["cwd with dotdot segment", `"${CLI}" cron add "0 9 * * *" "task" --cwd "/work/../etc"`, false],
    ["cwd with dollar", `"${CLI}" cron add "0 9 * * *" "task" --cwd "/work/a$b"`, false],
    ["cwd with backslash", `"${CLI}" cron add "0 9 * * *" "task" --cwd "/work/a\\b"`, false],
    ["cwd repeated", `"${CLI}" cron add "0 9 * * *" "task" --cwd "/a" --cwd "/b"`, false],
    ["cwd equals form", `"${CLI}" cron add "0 9 * * *" "task" --cwd=/work`, false],
    ["cwd without value", `"${CLI}" cron add "0 9 * * *" "task" --cwd`, false],
    ["cwd empty quoted", `"${CLI}" cron add "0 9 * * *" "task" --cwd ""`, false],
    ["mcp flag still denied", `"${CLI}" cron add "0 9 * * *" "task" --mcp-server git`, false],
    ["adjacent quotes join into one word", `"${CLI}" cron add "0 9 * * *" "a""b"`, true],
    ["empty quoted expression", `"${CLI}" cron add "" "task"`, false],
    ["empty quoted binary", `"" cron add "0 9 * * *" "task"`, false],
    ["unicode no-break space between words", `"${CLI}" cron add "0 9 * * *"\u00a0"task"`, false],
    ["unicode no-break space in binary", `"${CLI}"\u00a0cron add "0 9 * * *" "task"`, false],
    ["equals-prefixed extra token", `"${CLI}" cron add "0 9 * * *" "task" =evil`, false],
    ["equals-prefixed binary", `=${CLI} cron add "0 9 * * *" "task"`, false],
    ["ampersand after closing quote", `"${CLI}" cron add "0 9 * * *" "task"&`, false],
    ["semicolon after closing quote", `"${CLI}" cron add "0 9 * * *" "task";`, false],
    ["pipe after closing quote", `"${CLI}" cron add "0 9 * * *" "task"|cat`, false],
    ["redirect after closing quote", `"${CLI}" cron add "0 9 * * *" "task">out`, false],
    ["parentheses after closing quote", `"${CLI}" cron add "0 9 * * *" "task"()`, false],
    ["trailing slash on binary", `"${CLI}/" cron add "0 9 * * *" "task"`, false],
    ["dot segment in binary", `"/usr/local/bin/./aurelia" cron add "0 9 * * *" "task"`, false],
    ["double slash in binary", `"//usr/local/bin/aurelia" cron add "0 9 * * *" "task"`, false],
    ["trailing space inside binary quotes", `"${CLI} " cron add "0 9 * * *" "task"`, false],
  ];
  for (const [name, command, want] of cases) {
    it(name, () => assert.equal(isAllowedCronCLICommand(command, CLI), want, command));
  }

  it("a 100k-character prompt is matched quickly", () => {
    const command = `"${CLI}" cron add "0 9 * * *" "${"a".repeat(100_000)}"`;
    const start = Date.now();
    assert.equal(isAllowedCronCLICommand(command, CLI), true);
    assert.ok(Date.now() - start < 1000, "matcher took too long");
  });

  it("an unbalanced 100k-character command is refused quickly", () => {
    const command = `"${CLI}" cron add "0 9 * * *" "${"a".repeat(100_000)}`;
    const start = Date.now();
    assert.equal(isAllowedCronCLICommand(command, CLI), false);
    assert.ok(Date.now() - start < 1000, "matcher took too long");
  });

  it("many spaced words are refused quickly", () => {
    const command = `"${CLI}" cron add ${"a ".repeat(50_000)}"x`;
    const start = Date.now();
    assert.equal(isAllowedCronCLICommand(command, CLI), false);
    assert.ok(Date.now() - start < 1000, "matcher took too long");
  });
});