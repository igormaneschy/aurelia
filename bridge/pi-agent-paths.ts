import * as nodeFs from "node:fs";
import * as nodeOs from "node:os";
import { isAbsolute, relative, resolve, sep } from "node:path";

// Folders the PI SDK presents to the model as skills, context and prompts, and the
// files it reads from them. Read-only tools may open these in place; names are judged
// inside them (see index.ts readSensitive). Write and Edit are never exempt, and every
// write under the two agent folders is hard (see inPiAgentFolder).
// This module must not import `join`: esbuild would rename index.ts's join, and the
// embedded-bundle boundary test matches its text. Paths are built with templates.

const READABLE_SUBTREES = ["skills", "context", "prompts"];
const READABLE_FILES = ["AGENTS.md"];
// A skill directory of an installed package: <pkg>/skills or <@scope>/<pkg>/skills.
const PACKAGE_SKILLS = /^(@[^/]+\/)?[^/]+\/skills(\/|$)/;

interface Area {
  root: string;
  accepts: (rel: string) => boolean;
}

// Successful realpath results are memoized: each token of a long command would
// otherwise repeat several filesystem calls. Failures are not cached, so a folder
// created later is still seen.
const realpaths = new Map<string, string>();

function canonical(path: string): string {
  const known = realpaths.get(path);
  if (known !== undefined) return known;
  try {
    const resolved = nodeFs.realpathSync(path);
    realpaths.set(path, resolved);
    return resolved;
  } catch {
    return path;
  }
}
function topOf(rel: string): string {
  return rel.split(sep)[0];
}

// agentFolders lists the two PI agent folders (the PI CLI folder and the copy Aurelia
// links to), each as written and as its canonical target.
function agentFolders(): string[] {
  const home = nodeOs.homedir();
  const pi = process.env.PI_CODING_AGENT_DIR || `${home}/.pi/agent`;
  const aurelia = process.env.AURELIA_HOME?.trim() || `${home}/.aurelia`;
  return [resolve(pi), resolve(`${aurelia}/pi-agent`)].flatMap((folder) => [folder, canonical(folder)]);
}

// readableAreas lists the roots the SDK loads from: each agent folder with its installed
// packages, and <cwd>/.pi/skills. Each root is listed as written and as its canonical target.
function readableAreas(cwd: string): Area[] {
  const areas: Area[] = [];
  for (const agent of agentFolders()) {
    areas.push({ root: agent, accepts: (rel) => READABLE_SUBTREES.includes(topOf(rel)) || READABLE_FILES.includes(rel) });
    areas.push({ root: `${agent}/npm/node_modules`, accepts: (rel) => PACKAGE_SKILLS.test(rel) });
  }
  const project = resolve(`${cwd}/.pi`);
  areas.push({ root: project, accepts: (rel) => topOf(rel) === "skills" });
  areas.push({ root: canonical(project), accepts: (rel) => topOf(rel) === "skills" });
  return areas;
}

function isInside(rel: string): boolean {
  return rel !== "" && rel !== ".." && !rel.startsWith(`..${sep}`) && !isAbsolute(rel);
}

// piReadableRelative returns the path relative to the readable area that holds it,
// when that area accepts the path; otherwise undefined.
export function piReadableRelative(path: string, cwd: string): string | undefined {
  const abs = resolve(path);
  for (const area of readableAreas(cwd)) {
    const rel = relative(area.root, abs);
    if (isInside(rel) && area.accepts(rel)) return rel;
  }
  return undefined;
}

// inPiAgentFolder is true when the path is inside either PI agent folder.
export function inPiAgentFolder(path: string): boolean {
  const abs = resolve(path);
  return agentFolders().some((root) => isInside(relative(root, abs)));
}