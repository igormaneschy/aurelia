// Mirrors how the installed pi-coding-agent turns a tool's path argument into
// the files it may open (utils/paths.js normalizePath and resolvePath, and
// core/tools/path-utils.js readCandidates and resolveToCwd). The policy judges
// these resolved paths, so the check sees the file the SDK will open.
// tool-path-parity.test.ts compares this with the installed SDK; an SDK upgrade
// that changes the rules fails there.

import { homedir } from "node:os";
import { isAbsolute, resolve } from "node:path";
import { fileURLToPath } from "node:url";

/**
 * "single": the path as written (write uses resolveToCwd).
 * "variants": the path and its spellings in the order the SDK tries them
 * (read, edit, grep, find and ls use readCandidates).
 */
export type PathLookup = "single" | "variants";

export type ResolvedPaths = { paths: string[] } | { error: string };

const UNICODE_SPACES = /[\u00A0\u2000-\u200A\u202F\u205F\u3000]/g;
const NARROW_NO_BREAK_SPACE = "\u202F";

/** The absolute paths a tool may open for `input`, or why they cannot be known. */
export function resolveToolPaths(input: string, cwd: string, lookup: PathLookup): ResolvedPaths {
  try {
    const spellings = lookup === "single" ? [input] : readSpellings(input);
    return { paths: [...new Set(spellings.map((s) => resolvePathInput(s, cwd)))] };
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return { error: `cannot resolve path ${JSON.stringify(input)}: ${detail}` };
  }
}

/** `input` as the SDK's resolveToCwd resolves it: `~` expanded, a file URL decoded, a relative path taken from `cwd`. */
export function resolvePathInput(input: string, cwd: string): string {
  const normalized = normalizePath(input);
  return isAbsolute(normalized) ? resolve(normalized) : resolve(normalizePath(cwd), normalized);
}

// normalizePath mirrors utils/paths.js normalizePath with its defaults (no trim, ~ expanded).
function normalizePath(input: string): string {
  if (input === "~") return homedir();
  if (input.startsWith("~/")) return resolve(homedir(), input.slice(2));
  if (/^file:\/\//.test(input)) return fileURLToPath(input);
  return input;
}

function readSpellings(input: string): string[] {
  return input.startsWith("file://") ? [input, ...urlForms(input)] : forms(input);
}

// urlForms mirrors path-utils.js urlForms: the variants of a file URL's decoded
// names, each written back percent-encoded. A malformed URL has no variants; its
// own spelling then fails in resolvePathInput and the call is reported.
function urlForms(href: string): string[] {
  let url: URL;
  let names: string[][];
  try {
    url = new URL(href);
    names = url.pathname.split("/").map((name) => forms(decodeURIComponent(name)));
  } catch {
    return [];
  }
  const changed = new Set<string>();
  for (let form = 1; form < names[0].length; form++) {
    if (names.every((name) => name[form] === name[0])) continue;
    const varied = new URL(url);
    varied.pathname = names.map((name) => encodeURIComponent(name[form]).replace(/%3A/gi, ":")).join("/");
    changed.add(varied.href);
  }
  return [...changed];
}

function forms(path: string): string[] {
  return [...variants(path), ...variants(path.replace(UNICODE_SPACES, " "))];
}

function variants(filePath: string): string[] {
  const decomposed = filePath.normalize("NFD");
  return [
    filePath,
    filePath.replace(/ (AM|PM)\./gi, `${NARROW_NO_BREAK_SPACE}$1.`),
    decomposed,
    filePath.replace(/'/g, "\u2019"),
    decomposed.replace(/'/g, "\u2019"),
  ];
}