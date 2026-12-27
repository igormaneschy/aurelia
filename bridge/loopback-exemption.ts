import { commandWords, nestedCommands, parseBash, type BashToken } from "./bash-policy";

// Loopback exemption for the exfiltration rule. A command that carries a credential into
// curl or wget is judged soft, not hard, only when every network command in it, nested
// payloads included, names literal loopback destinations, and every other command is on
// a fixed allowlist. Any doubt keeps the hard rule.

const NETWORK_HEADS = new Set(["curl", "wget"]);
const ALLOWED_HEADS = new Set(["jq", "grep", "head", "tail", "tr", "wc", "cut", "cat", "echo", "printf", "cd", "true", "test"]);
const FORBIDDEN_TOOLS = /\b(nc|ncat|scp|rsync|ssh|sftp)\b/i;
// Proxy and config-location variables, set or exported, change where a request goes.
const PROXY_OR_CONFIG = /(?:^|[\s;&|(])(?:export\s+|declare\s+|local\s+)?(?:\w*proxy\w*|CURL_HOME|WGETRC|HOME|XDG_CONFIG_HOME)\s*=|\bexport\s+(?:-\w+\s+)*(?:\w*proxy\w*|CURL_HOME|WGETRC|HOME|XDG_CONFIG_HOME)\b/i;
const ASSIGNMENT = /^[A-Za-z_][A-Za-z0-9_]*=/;
const NETWORK_WORD = /\b(curl|wget)\b/gi;
const UPLOAD_OPTION = /^(-[a-zA-Z]*T[a-zA-Z]*|--upload-file)$/;
const MAX_DEPTH = 3;

interface ToolSpec {
  noValueShort: string;
  valueShort: string;
  forbiddenShort: string;
  noValueLong: Set<string>;
  valueLong: Set<string>;
  forbiddenLong: Set<string>;
}

const CURL: ToolSpec = {
  noValueShort: "svSfkgNqI#i",
  valueShort: "HdFoXAumwbcTeCyYzE",
  forbiddenShort: "LKx",
  noValueLong: new Set(["--silent", "--show-error", "--verbose", "--include", "--head", "--insecure", "--fail", "--globoff", "--no-buffer", "--compressed", "--progress-bar", "--fail-with-body"]),
  valueLong: new Set(["--header", "--data", "--data-raw", "--data-binary", "--data-urlencode", "--data-ascii", "--form", "--output", "--request", "--user-agent", "--user", "--max-time", "--write-out", "--cookie", "--cookie-jar", "--upload-file", "--referer", "--max-redirs", "--retry", "--connect-timeout", "--json", "--oauth2-bearer", "--cert", "--key", "--cacert", "--limit-rate", "--time-cond", "--range", "--continue-at", "--output-dir"]),
  forbiddenLong: new Set(["--resolve", "--connect-to", "--config", "--next", "--location", "--location-trusted", "--unix-socket", "--interface", "--dns-servers", "--doh-url"]),
};

const WGET: ToolSpec = {
  noValueShort: "qScN",
  valueShort: "OoatTwUP",
  forbiddenShort: "ieHrmplL",
  noValueLong: new Set(["--quiet", "--server-response", "--continue", "--no-clobber", "--no-check-certificate"]),
  valueLong: new Set(["--output-document", "--output-file", "--append-output", "--tries", "--timeout", "--wait", "--user-agent", "--header", "--post-data", "--body-data", "--user", "--password", "--referer", "--directory-prefix", "--load-cookies", "--save-cookies", "--ca-certificate"]),
  forbiddenLong: new Set(["--input-file", "--execute", "--recursive", "--mirror", "--span-hosts", "--page-requisites", "--level", "--relative"]),
};

type OptionKind = "none" | "value" | "inline" | "url" | "reject";

// optionKind classifies one option word. "value" consumes the next word, "inline" carries
// its value in the same word, and "url" names a curl --url destination.
function optionKind(text: string, spec: ToolSpec, isCurl: boolean): OptionKind {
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

function longOptionKind(text: string, spec: ToolSpec, isCurl: boolean): OptionKind {
  const eq = text.indexOf("=");
  const name = eq < 0 ? text : text.slice(0, eq);
  if (spec.forbiddenLong.has(name) || name.startsWith("--proxy") || name.startsWith("--socks")) return "reject";
  if (name === "--url" && isCurl) return eq < 0 ? "url" : "reject";
  if (spec.valueLong.has(name)) return eq < 0 ? "value" : "inline";
  return eq < 0 && spec.noValueLong.has(name) ? "none" : "reject";
}

const LOOPBACK_IPV4 = /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/;

function canonicalLoopbackIPv4(host: string): boolean {
  const parts = host.split(".");
  return LOOPBACK_IPV4.test(host) && parts.every((p) => String(Number(p)) === p && Number(p) <= 255);
}

// isLoopbackUrl accepts only a literal loopback host (127.0.0.0/8, localhost, [::1])
// over http, https or no scheme. Variables, substitutions, userinfo and any host that is
// not exactly the literal are rejected.
export function isLoopbackUrl(raw: string): boolean {
  if (raw === "" || /[$\u0060\\\s]/.test(raw)) return false;
  const scheme = /^([a-z][a-z0-9+.-]*):\/\//i.exec(raw);
  if (scheme && !/^https?$/i.test(scheme[1])) return false;
  const rest = scheme ? raw.slice(scheme[0].length) : raw;
  if (rest.includes("@")) return false;
  const rawHost = rest.split(/[/?#]/)[0].replace(/:\d*$/, "").toLowerCase();
  let url: URL;
  try {
    url = new URL("http://" + rest);
  } catch {
    return false;
  }
  if (url.username !== "" || url.password !== "") return false;
  if (rawHost === "localhost" || rawHost === "[::1]") return url.hostname === rawHost;
  return canonicalLoopbackIPv4(rawHost) && url.hostname === rawHost;
}

// fileOf returns the local file an option value reads, if any: @file, name=@file,
// name=<file, name@file, and the operand of -T and --upload-file.
function fileOf(option: string, value: string): string | undefined {
  if (UPLOAD_OPTION.test(option)) return value;
  if (value.startsWith("@")) return value.slice(1);
  const at = value.indexOf("=@");
  if (at >= 0) return value.slice(at + 2);
  const lt = value.indexOf("=<");
  if (lt >= 0) return value.slice(lt + 2);
  const name = /^[^=@\s]*@(.+)$/.exec(value);
  return name ? name[1] : undefined;
}

// fileAllowed is false for stdin and for a file whose name is sensitive.
function fileAllowed(option: string, value: string, isSensitive: (token: string) => boolean): boolean {
  const file = fileOf(option, value);
  return file === undefined || (file !== "-" && file !== "" && !isSensitive(file));
}

// destinationsAreLoopback walks one curl or wget invocation. It returns false on any
// option the exemption does not know, any file that is sensitive, and any destination
// that is not loopback.
function destinationsAreLoopback(words: BashToken[], spec: ToolSpec, isCurl: boolean, isSensitive: (token: string) => boolean): boolean {
  const dests: string[] = [];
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

function head(text: string): string {
  return text.slice(text.lastIndexOf("/") + 1);
}

function networkWordCount(text: string): number {
  return (text.match(NETWORK_WORD) ?? []).length;
}

// allowedSegment returns the words of one command after its leading assignments, and how
// many assignments came first. It is undefined when the command is not on the allowlist.
function allowedSegment(seg: BashToken[]): { words: BashToken[]; leading: number } | undefined {
  let leading = 0;
  while (leading < seg.length && ASSIGNMENT.test(seg[leading].text)) leading++;
  const words = seg.slice(leading);
  if (words.length === 0) return { words, leading };
  const name = head(words[0].text);
  if (NETWORK_HEADS.has(name) || ALLOWED_HEADS.has(name)) return { words, leading };
  if (name === "python3" && words.length === 3 && words[1].text === "-m" && words[2].text === "json.tool") return { words, leading };
  return undefined;
}

// runsNetworkTool is true when a top-level command of the line is curl or wget. Quoted
// prose that merely mentions them does not count.
export function runsNetworkTool(command: string): boolean {
  return parseBash(command).segments.some((seg) => {
    const words = commandWords(seg);
    return words.length > 0 && NETWORK_HEADS.has(head(words[0].text));
  });
}

// isLoopbackOnlyNetwork is true when the command runs curl or wget, every such call names
// only loopback destinations and no other network or proxy setting, every other command is
// on the allowlist, and nested payloads pass the same test.
export function isLoopbackOnlyNetwork(command: string, isSensitive: (token: string) => boolean, depth = 0): boolean {
  if (depth > MAX_DEPTH || FORBIDDEN_TOOLS.test(command) || PROXY_OR_CONFIG.test(command)) return false;
  if (networkWordCount(command) === 0) return false;
  const { segments } = parseBash(command);
  const network: BashToken[][] = [];
  for (const seg of segments) {
    const allowed = allowedSegment(seg);
    if (allowed === undefined) return false;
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
