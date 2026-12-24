// One table from every tool name the bridge can receive (PI SDK lowercase names,
// configured capitalized names and extension names) to a policy class. The
// evaluator switches on the class, so a known class never falls through to allow.
// The allowlist side (translateToolName in index.ts) is guarded by a golden test.

export type PolicyClass = "path" | "shell" | "url" | "search" | "mcp" | "memory" | "unlisted";

interface Entry {
  cls: PolicyClass;
  canonical: string;
}

const ENTRIES: Record<string, Entry> = {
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
  mcpScript: { cls: "mcp", canonical: "mcpScript" },
};

function lookup(name: string): Entry | undefined {
  return Object.prototype.hasOwnProperty.call(ENTRIES, name) ? ENTRIES[name] : undefined;
}

export function classOf(name: string): PolicyClass {
  const entry = lookup(name);
  if (entry) return entry.cls;
  return name.startsWith("memory_") ? "memory" : "unlisted";
}

export function canonicalToolName(name: string): string {
  return lookup(name)?.canonical ?? name;
}
