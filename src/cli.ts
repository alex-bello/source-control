import { existsSync, readFileSync } from "node:fs";
import { spawnSync } from "node:child_process";
import process from "node:process";
import type { CommandOptions, ExitCode, GlobalOptions, JsonRecord, NativeResult, ParsedOptions, Provider } from "./types.ts";

const EXIT: { usage: 2; detection: 3; unsupported: 4; missing: 5; auth: 6; native: 7; normalize: 8; version: 9 } = {
  usage: 2,
  detection: 3,
  unsupported: 4,
  missing: 5,
  auth: 6,
  native: 7,
  normalize: 8,
  version: 9,
};

const COMMENT_PAGE_SIZE = 30;
const MAX_COMMENT_PAGES = 100;
const REPO_SEARCH_PAGE_SIZE = 100;
const MAX_REPO_SEARCH_PAGES = 100;
const LABEL_PAGE_SIZE = 100;
const MAX_LABEL_PAGES = 100;
// Minimum native tool versions. Hosts install these independently (for example
// through Homebrew) and drift, so sc verifies them before its first native call.
// tea 0.15.0: `tea labels list` also returns the org-level labels a repository
// inherits. tea 0.14.1 returns only the repository's own labels, so callers see
// labels such as status/committed as missing even though they exist.
const MIN_TEA_VERSION = "0.15.0";
// gh 2.57.0: `gh auth status --active` was added in 2.57.0 (absent in 2.56.0).
// It is the newest feature sc depends on; `gh pr checks --json` with the
// `bucket` field needs 2.50.0, and every other flag and --json field sc uses
// (label list, issue/pr list and view, repo view) predates both.
const MIN_GH_VERSION = "2.57.0";
const SKIP_VERSION_CHECK_ENV = "SC_SKIP_VERSION_CHECK";
const VERSION = "0.14.1";
const sensitiveValues = new Set<string>();
// Registered values are replaced verbatim wherever they appear in output, so a
// short value such as `1` (CLAUDE_CODE_SDK_HAS_HOST_AUTH_REFRESH=1) would
// corrupt every digit, date, SHA, and version string. Real credentials are far
// longer than this floor; values below it are never registered.
const MIN_SENSITIVE_VALUE_LENGTH = 8;
// Flag-like values are never credentials, whatever the variable is called.
const NON_SECRET_VALUES = new Set(["0", "1", "true", "false", "yes", "no", "on", "off"]);
// The marker written in place of each scrubbed value.
const REDACTION_MARKER = "[redacted]";
// Words containing one of these fragments are sensitive wherever the fragment
// sits, so plural and fused spellings (`TOKENS`, `GITHUBTOKEN`, `PASSWORDS`,
// `PRIVATEKEY`, `AUTHTOKEN`) are covered as they were by the former substring match.
const SENSITIVE_NAME_FRAGMENTS = ["token", "secret", "password", "credential", "privatekey"];
// `auth` is the one fragment that cannot match as a substring: it sits inside
// `OAUTH` and `AUTHOR`. It matches as a whole word, as the trailing word of a
// fused name (`BASICAUTH`) unless that word is `oauth`, or with one of these
// suffixes (`AUTHORIZATION`, `AUTHKEY`).
const AUTH_WORD = /^(?:[a-z0-9]*[^o])?auth(?:s|orization|orisation|entication|key|header|cookie)?$/;

// Names are split on `_` and other non-alphanumerics and compared
// case-insensitively, so `USE_LOCAL_OAUTH` and `GIT_AUTHOR_NAME` do not match.
// `PRIVATE_KEY` and `PRIVATE_KEYS` are the adjacent words `private` + `key(s)`.
function isSensitiveName(name: string): boolean {
  const words = name.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean);
  return words.some((word, index) =>
    SENSITIVE_NAME_FRAGMENTS.some((fragment) => word.includes(fragment))
    || AUTH_WORD.test(word)
    || (word === "private" && /^keys?$/.test(words[index + 1] ?? "")));
}

// Filesystem and socket paths (for example SSH_AUTH_SOCK) locate secrets but
// are not secrets themselves, and they appear legitimately in output.
function isFilesystemPath(value: string): boolean {
  return /^(?:~?\/|\.\.?\/|[A-Za-z]:[\\/])\S*$/.test(value);
}

// Environment values and body-file contents are registered only when, after
// trimming, they are long enough, not flag-like, and not a path.
function rememberSensitiveValue(value: string): void {
  const candidate = value.trim();
  if (candidate.length < MIN_SENSITIVE_VALUE_LENGTH) return;
  if (NON_SECRET_VALUES.has(candidate.toLowerCase())) return;
  if (isFilesystemPath(candidate)) return;
  sensitiveValues.add(candidate);
}

function rememberSensitiveValues() {
  for (const [name, value] of Object.entries(process.env)) {
    if (typeof value === "string" && isSensitiveName(name)) rememberSensitiveValue(value);
  }
}

rememberSensitiveValues();

function sanitizeText(value: string): string {
  let result = value;
  for (const secret of sensitiveValues) result = result.split(secret).join("[redacted]");
  return result
    .replace(/(https?:\/\/)[^\s/@]+:[^\s/@]+@/gi, "$1[redacted]@")
    .replace(/([?&](?:access_token|auth|key|password|secret|token)=)[^&#\s]*/gi, "$1[redacted]")
    .replace(/\b(?:gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})\b/g, "[redacted]")
    .replace(/\b(Bearer\s+)[A-Za-z0-9._~+/-]+=*/gi, "$1[redacted]");
}

function sanitizeValue(value: any): any {
  if (typeof value === "string") return sanitizeText(value);
  if (Array.isArray(value)) return value.map(sanitizeValue);
  if (value && typeof value === "object") {
    return Object.fromEntries(Object.entries(value).map(([key, child]) => [key, sanitizeValue(child)]));
  }
  return value;
}

function fail(code: ExitCode, message: string): never {
  process.stderr.write(`sc: ${sanitizeText(message)}\n`);
  process.exit(code);
}

function emit(value: unknown): void {
  process.stdout.write(`${JSON.stringify(sanitizeValue(value))}\n`);
}

function executableExists(name: string): boolean {
  const result = spawnSync("command", ["-v", name], {
    encoding: "utf8",
    shell: true,
    stdio: ["ignore", "ignore", "ignore"],
  });
  return result.status === 0;
}

function run(name: string, args: string[], { allowFailure = false, skipVersionCheck = false }: CommandOptions = {}): NativeResult {
  if (!executableExists(name)) fail(EXIT.missing, `required executable not found: ${name}`);
  if (!skipVersionCheck) requireToolVersion(name);
  const result = spawnSync(name, args, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  if ((result.error as NodeJS.ErrnoException | undefined)?.code === "ENOENT") fail(EXIT.missing, `required executable not found: ${name}`);
  if (result.status !== 0 && !allowFailure) {
    if (result.stderr) process.stderr.write(sanitizeText(result.stderr));
    fail(EXIT.native, `${name} command failed with exit code ${result.status ?? "unknown"}`);
  }
  return result;
}

type ToolName = "tea" | "gh";
type Semver = { core: [number, number, number]; prerelease: string | null; text: string };
type ToolVersionInfo = { tool: ToolName; version: string | null; minimum: string; supported: boolean | null };

const TOOL_REQUIREMENTS: Record<ToolName, { minimum: string; pattern: RegExp; symptom: string; fix: string }> = {
  tea: {
    minimum: MIN_TEA_VERSION,
    pattern: /\bVersion:\s*(v?\d+\.\d+(?:\.\d+)?[0-9A-Za-z.+-]*)/i,
    symptom: "label list omits the org-level labels a repository inherits, so existing labels look missing",
    fix: "brew upgrade tea",
  },
  gh: {
    minimum: MIN_GH_VERSION,
    pattern: /\bgh version\s+(v?\d+\.\d+(?:\.\d+)?[0-9A-Za-z.+-]*)/i,
    symptom: "auth status --active (2.57.0) and pr checks --json (2.50.0) are unavailable, so those commands fail with unknown flag or field errors",
    fix: "brew upgrade gh (other platforms: https://github.com/cli/cli#installation)",
  },
};

const probedTools = new Map<ToolName, { text: string | null; problem: string | null }>();
const verifiedTools = new Set<ToolName>();

function parseSemver(value: string): Semver | null {
  const match = value.match(/^v?(\d+)\.(\d+)(?:\.(\d+))?(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$/);
  if (!match) return null;
  const core: [number, number, number] = [Number(match[1]), Number(match[2]), Number(match[3] ?? 0)];
  const prerelease = match[4] ?? null;
  return { core, prerelease, text: `${core.join(".")}${prerelease ? `-${prerelease}` : ""}` };
}

// Numeric comparison, so 0.9 < 0.15. A pre-release sorts below its own release.
function compareSemver(left: Semver, right: Semver): number {
  for (let index = 0; index < 3; index += 1) {
    if (left.core[index] !== right.core[index]) return left.core[index] < right.core[index] ? -1 : 1;
  }
  if (left.prerelease === right.prerelease) return 0;
  if (left.prerelease === null) return 1;
  if (right.prerelease === null) return -1;
  return left.prerelease < right.prerelease ? -1 : 1;
}

function probeToolVersion(name: ToolName): { text: string | null; problem: string | null } {
  const cached = probedTools.get(name);
  if (cached) return cached;
  const result = spawnSync(name, ["--version"], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  // Strip ANSI escapes: tea colors the version number.
  const output = (result.stdout ?? "").replace(/\x1b\[[0-9;?]*[ -/]*[@-~]/g, "");
  const parsed = result.status === 0 ? output.match(TOOL_REQUIREMENTS[name].pattern)?.[1] : undefined;
  const version = parsed ? parseSemver(parsed) : null;
  const probe = version
    ? { text: version.text, problem: null }
    : { text: null, problem: result.status === 0 ? `unrecognized "${name} --version" output` : `"${name} --version" failed with exit code ${result.status ?? "unknown"}` };
  probedTools.set(name, probe);
  return probe;
}

function toolVersionInfo(name: ToolName): ToolVersionInfo {
  const { minimum } = TOOL_REQUIREMENTS[name];
  const version = executableExists(name) ? probeToolVersion(name).text : null;
  const parsed = version ? parseSemver(version) : null;
  return { tool: name, version, minimum, supported: parsed ? compareSemver(parsed, parseSemver(minimum)!) >= 0 : null };
}

function requireToolVersion(name: string): void {
  if (name !== "tea" && name !== "gh") return;
  if (verifiedTools.has(name)) return;
  verifiedTools.add(name);
  const { minimum, symptom, fix } = TOOL_REQUIREMENTS[name];
  if (process.env[SKIP_VERSION_CHECK_ENV] === "1") {
    process.stderr.write(`sc: warning: ${SKIP_VERSION_CHECK_ENV}=1 set; not verifying that ${name} is at least ${minimum}\n`);
    return;
  }
  const probe = probeToolVersion(name);
  if (probe.text === null) {
    fail(EXIT.version, `could not determine the installed ${name} version (${probe.problem}); sc requires ${name} >= ${minimum}. Fix: install a standard ${name} release, or set ${SKIP_VERSION_CHECK_ENV}=1 to bypass this check`);
  }
  if (compareSemver(parseSemver(probe.text)!, parseSemver(minimum)!) < 0) {
    fail(EXIT.version, `${name} ${probe.text} is older than the minimum supported version ${minimum}: ${symptom}. Fix: ${fix}, or set ${SKIP_VERSION_CHECK_ENV}=1 to bypass this check`);
  }
}

function runForgejoPullList(args: string[]): string {
  const result = run("tea", args, { allowFailure: true });
  if (result.status === 0) return result.stdout;
  if (!/invalid field ['\"]draft['\"]/i.test(result.stderr)) {
    if (result.stderr) process.stderr.write(sanitizeText(result.stderr));
    fail(EXIT.native, `tea command failed with exit code ${result.status ?? "unknown"}`);
  }

  const fallbackArgs = [...args];
  const fieldsIndex = fallbackArgs.indexOf("--fields");
  const fields = fieldsIndex >= 0 ? fallbackArgs[fieldsIndex + 1]?.split(",") ?? [] : [];
  if (!fields.includes("draft")) {
    if (result.stderr) process.stderr.write(sanitizeText(result.stderr));
    fail(EXIT.native, `tea command failed with exit code ${result.status ?? "unknown"}`);
  }
  fallbackArgs[fieldsIndex + 1] = fields.filter((field) => field !== "draft").join(",");
  const fallback = run("tea", fallbackArgs, { allowFailure: true });
  if (fallback.status !== 0) {
    if (fallback.stderr) process.stderr.write(sanitizeText(fallback.stderr));
    fail(EXIT.native, `tea command failed with exit code ${fallback.status ?? "unknown"}`);
  }
  return fallback.stdout;
}

function nativeCommand(name: string, args: string[]): string {
  const safeArgs = args.filter((value) => !sensitiveValues.has(value));
  return [name, ...safeArgs].map((value) => /\s/.test(value) ? JSON.stringify(value) : value).join(" ");
}

function parseJson(text: string, context: string): any {
  try {
    return JSON.parse(text);
  } catch {
    fail(EXIT.normalize, `could not normalize ${context} output as JSON`);
  }
}

function commentNormalizationFailure(context: string, expectedShape: string): never {
  fail(EXIT.normalize, `could not normalize ${context} output: expected ${expectedShape}; safe remediation: check the provider capability and fixture against the source-control command contract`);
}

function parseCommentList(text: string, context: string): JsonRecord[] {
  const trimmed = text.trim();
  if (trimmed === "" || /^no comments(?: found| available)?[.!]?$/i.test(trimmed)) return [];
  let data;
  try {
    data = JSON.parse(trimmed);
  } catch {
    commentNormalizationFailure(context, "a JSON array or empty output");
  }
  if (!Array.isArray(data)) {
    commentNormalizationFailure(context, "a JSON array or empty output");
  }
  return data;
}

function parseForgejoCommentPage(text: string, context: string): { comments: JsonRecord[]; nextPage: number | "implicit" | null } {
  const trimmed = text.trim();
  if (trimmed === "" || /^no comments(?: found| available)?[.!]?$/i.test(trimmed)) {
    return { comments: [], nextPage: null };
  }

  let data;
  try {
    data = JSON.parse(trimmed);
  } catch {
    commentNormalizationFailure(context, "a JSON array or empty output");
  }

  if (Array.isArray(data)) {
    return {
      comments: data,
      nextPage: data.length === COMMENT_PAGE_SIZE ? "implicit" : null,
    };
  }

  if (!data || typeof data !== "object" || Array.isArray(data) || !Array.isArray(data.comments)) {
    commentNormalizationFailure(context, "a JSON array or empty output");
  }

  if (!data.pagination || typeof data.pagination !== "object" || Array.isArray(data.pagination)) {
    commentNormalizationFailure(context, "a JSON array or an object with comments and pagination.next");
  }

  const nextPage = data.pagination.next;
  if (nextPage !== null && (!Number.isInteger(nextPage) || nextPage < 1)) {
    commentNormalizationFailure(context, "pagination.next to be null or a positive integer page number");
  }

  return { comments: data.comments, nextPage };
}

function parseForgejoCommentPages(number: string, scoped: string[], operation: string): JsonRecord[] {
  const comments = [];
  const seenPages = new Set();
  let page = 1;

  for (let count = 0; count < MAX_COMMENT_PAGES; count += 1) {
    const pageReference = page;
    if (seenPages.has(pageReference)) return comments;
    seenPages.add(pageReference);

    const nativeArgs = ["comments", "list", number, "--output", "json", "--limit", String(COMMENT_PAGE_SIZE), "--page", String(page), ...scoped];
    const parsed = parseForgejoCommentPage(run("tea", nativeArgs).stdout, operation);
    comments.push(...parsed.comments);

    if (parsed.nextPage === null) return comments;
    if (parsed.nextPage === "implicit") {
      page += 1;
      continue;
    }
    if (seenPages.has(parsed.nextPage)) return comments;
    page = parsed.nextPage;
  }

  commentNormalizationFailure(operation, `pagination traversal to remain within ${MAX_COMMENT_PAGES} pages`);
}

function findForgejoRepository(owner: string, name: string, isPrivate: boolean, operation: string): JsonRecord | null {
  for (let page = 1; page <= MAX_REPO_SEARCH_PAGES; page += 1) {
    const output = run("tea", ["repos", "search", name, "--owner", owner, "--private", String(isPrivate),
      "--fields", "description,name,owner,url,permission,type", "--limit", String(REPO_SEARCH_PAGE_SIZE),
      "--page", String(page), "--output", "json"]).stdout;
    const data = parseJson(output, operation);
    if (!Array.isArray(data)) fail(EXIT.normalize, `could not normalize ${operation} output: expected a JSON array`);
    const item = data.find((candidate) => candidate.name === name && scalar(candidate.owner) === owner);
    if (item) return item;
    if (data.length < REPO_SEARCH_PAGE_SIZE) return null;
  }
  fail(EXIT.normalize, `could not normalize ${operation} output: repository search exceeded ${MAX_REPO_SEARCH_PAGES} pages`);
}

function listForgejoRepository(owner: string, name: string, operation: string): JsonRecord | null {
  for (let page = 1; page <= MAX_REPO_SEARCH_PAGES; page += 1) {
    const output = run("tea", ["repos", "list", "--owner", owner, "--limit", String(REPO_SEARCH_PAGE_SIZE),
      "--page", String(page), "--fields", "description,name,owner,url,permission,type", "--output", "json"]).stdout;
    const data = parseJson(output, operation);
    if (!Array.isArray(data)) fail(EXIT.normalize, `could not normalize ${operation} output: expected a JSON array`);
    const item = data.find((candidate) => candidate.name === name && scalar(candidate.owner) === owner);
    if (item) return item;
    if (data.length < REPO_SEARCH_PAGE_SIZE) return null;
  }
  fail(EXIT.normalize, `could not normalize ${operation} output: repository listing exceeded ${MAX_REPO_SEARCH_PAGES} pages`);
}

function parseGitHubCommentList(text: string, context: string): JsonRecord[] {
  let data;
  try {
    data = JSON.parse(text);
  } catch {
    commentNormalizationFailure(context, "a JSON object with a comments array");
  }
  if (!data || typeof data !== "object" || Array.isArray(data) || !Array.isArray(data.comments)) {
    commentNormalizationFailure(context, "a JSON object with a comments array");
  }
  return data.comments;
}

function scalar(value: any, fallback: any = null): any {
  if (value === undefined || value === null) return fallback;
  if (typeof value === "object") return value.login ?? value.username ?? value.name ?? fallback;
  return value;
}

function labels(value: any): any[] {
  if (!Array.isArray(value)) {
    if (typeof value === "string") return value ? value.split(",").map((item) => item.trim()) : [];
    return [];
  }
  return value.map((item) => scalar(item)).filter(Boolean);
}

function normalizeItem(item: JsonRecord): JsonRecord {
  return {
    number: Number(item.number ?? item.index),
    title: item.title ?? null,
    body: item.body ?? item.description ?? null,
    state: String(item.state ?? "").toLowerCase() || null,
    author: scalar(item.author ?? item.user),
    url: item.url ?? item.html_url ?? null,
    labels: labels(item.labels),
    createdAt: item.createdAt ?? item.created ?? item.created_at ?? null,
    updatedAt: item.updatedAt ?? item.updated ?? item.updated_at ?? null,
  };
}

function normalizeComment(item: JsonRecord): JsonRecord {
  return {
    id: item.id ?? null,
    author: scalar(item.author ?? item.user),
    body: item.body ?? item.content ?? null,
    url: item.url ?? item.html_url ?? null,
    createdAt: item.createdAt ?? item.created ?? item.created_at ?? null,
    updatedAt: item.updatedAt ?? item.updated ?? item.updated_at ?? null,
  };
}

function normalizeLabel(item: JsonRecord): JsonRecord {
  return {
    id: item.id ?? item.index ?? null,
    name: item.name ?? null,
    color: item.color ?? null,
    description: item.description ?? null,
  };
}

function normalizeIssueLabelRefs(value: any, provider: Provider, number: string, repo: string): JsonRecord[] {
  if (!Array.isArray(value)) {
    fail(EXIT.normalize, `could not verify issue ${number} labels in repository "${repo}": expected a labels array`);
  }
  return value.map((item, index) => {
    if (!item || typeof item !== "object" || Array.isArray(item)) {
      fail(EXIT.normalize, `could not verify issue ${number} labels in repository "${repo}": label ${index + 1} was not an object`);
    }
    const rawId = item.id ?? item.index;
    const id = rawId === undefined || rawId === null ? "" : String(rawId);
    const name = item.name;
    if (!id || typeof name !== "string" || !name) {
      fail(EXIT.normalize, `could not verify issue ${number} labels in repository "${repo}": label ${index + 1} lacked an ID or name`);
    }
    validateLabelId(provider, id);
    return { id, name };
  });
}

function requireRepository(repo: string | null): string {
  if (!repo || !/^[^/]+\/[^/]+$/.test(repo)) fail(EXIT.detection, "repository could not be determined; pass --repo OWNER/NAME");
  return repo;
}

function mutationRepoArgs(repo: string): string[] {
  return ["--repo", repo];
}

function listAllLabels(provider: Provider, repo: string): JsonRecord[] {
  const scoped = mutationRepoArgs(repo);
  if (provider === "github") {
    const data = parseJson(run("gh", ["label", "list", "--limit", "1000", "--json", "id,name,color,description", ...scoped]).stdout, "label resolution");
    if (!Array.isArray(data)) fail(EXIT.normalize, "could not normalize label resolution output: expected a JSON array");
    if (data.length >= 1000) fail(EXIT.normalize, `could not verify complete label set for repository ${repo}; GitHub label listing reached its 1000-item limit`);
    return data;
  }
  const labels = [];
  for (let page = 1; page <= MAX_LABEL_PAGES; page += 1) {
    const items = listForgejoLabels(scoped, LABEL_PAGE_SIZE, page, "label resolution");
    labels.push(...items);
    if (items.length < LABEL_PAGE_SIZE) return labels;
  }
  fail(EXIT.normalize, `could not verify complete label set for repository ${repo}; Forgejo label listing exceeded ${MAX_LABEL_PAGES} pages`);
}

function findLabelById(items: JsonRecord[], id: string, repo: string): JsonRecord {
  const matches = items.filter((item) => String(item.id ?? item.index ?? "") === id);
  if (matches.length === 0) fail(EXIT.missing, `label ID "${id}" was not found in repository "${repo}"`);
  if (matches.length !== 1) fail(EXIT.normalize, `label ID "${id}" is ambiguous in repository "${repo}"`);
  return matches[0];
}

function labelIds(items: JsonRecord[], context: string): string[] {
  const ids = items.map((item) => String(item.id ?? item.index ?? ""));
  if (ids.some((id) => !id) || new Set(ids).size !== ids.length) {
    fail(EXIT.normalize, `could not verify ${context}: repository label IDs were missing or duplicated`);
  }
  return ids;
}

function requireUniqueLabelName(items: JsonRecord[], label: JsonRecord, repo: string): string {
  const name = String(label.name ?? "");
  if (!name) fail(EXIT.normalize, `label ID "${label.id}" has no name in repository "${repo}"`);
  const matches = items.filter((item) => item.name === name);
  if (matches.length !== 1 || String(matches[0]?.id ?? matches[0]?.index ?? "") !== String(label.id ?? label.index ?? "")) {
    fail(EXIT.usage, `label name "${name}" is ambiguous in repository "${repo}"; select a unique label name before mutating`);
  }
  return name;
}

function resolveUniqueNames(items: JsonRecord[], names: string[], repo: string): void {
  for (const name of names) {
    const matches = items.filter((item) => item.name === name);
    if (matches.length > 1) fail(EXIT.usage, `label name "${name}" is ambiguous in repository "${repo}"; use a unique label name`);
  }
}

function validateLabelId(provider: Provider, id: string): void {
  const valid = provider === "forgejo" ? /^[1-9]\d*$/.test(id) : /^LA_[A-Za-z0-9_-]+$/.test(id);
  if (!valid) fail(EXIT.usage, `malformed ${provider} label ID "${id}"`);
}

function readIssue(provider: Provider, number: string, repo: string): JsonRecord {
  const scoped = mutationRepoArgs(repo);
  const normalize = (item: any): JsonRecord => {
    const issueNumber = item?.number ?? item?.index;
    if (!item || typeof item !== "object" || Array.isArray(item) || String(issueNumber ?? "") !== number) {
      fail(EXIT.normalize, `could not verify issue ${number} in repository "${repo}": provider returned a missing, malformed, or mismatched issue record`);
    }
    return { labels: normalizeIssueLabelRefs(item.labels, provider, number, repo) };
  };
  if (provider === "github") {
    const item = parseJson(run("gh", ["issue", "view", number, "--json", "number,labels", ...scoped]).stdout, "issue label verification");
    return normalize(item);
  }
  const data = parseJson(run("tea", ["issues", number, "--fields", "index,labels", "--output", "json", ...scoped]).stdout, "issue label verification");
  if (Array.isArray(data) && data.length !== 1) {
    fail(EXIT.normalize, `could not verify issue ${number} in repository "${repo}": expected exactly one issue record`);
  }
  return normalize(Array.isArray(data) ? data[0] : data);
}

function normalizePullRequest(item: JsonRecord): JsonRecord {
  return {
    ...normalizeItem(item),
    base: scalar(item.base ?? item.baseRefName),
    head: scalar(item.head ?? item.headRefName),
    draft: item.draft ?? item.isDraft ?? null,
    mergeable: item.mergeable ?? null,
  };
}

function canonicalPullRequestUrl(repository: string | null, number: number, host: string): string | null {
  if (!repository || !host) return null;
  return `https://${host}/${repository}/pulls/${number}`;
}

function parseGlobal(argv: string[]): { options: GlobalOptions; rest: string[] } {
  const options: GlobalOptions = { provider: "auto", repo: null, remote: "origin", limit: 30 };
  let index = 0;
  while (index < argv.length && argv[index].startsWith("--")) {
    const flag = argv[index++];
    if (flag === "--provider") options.provider = argv[index++] as GlobalOptions["provider"];
    else if (flag === "--repo") options.repo = argv[index++];
    else if (flag === "--remote") options.remote = argv[index++];
    else if (flag === "--limit") options.limit = Number(argv[index++]);
    else fail(EXIT.usage, `unknown global option: ${flag}`);
  }
  if (!["auto", "forgejo", "github"].includes(options.provider)) {
    fail(EXIT.usage, "--provider must be auto, forgejo, or github");
  }
  if (!Number.isInteger(options.limit) || options.limit < 1 || options.limit > 100) {
    fail(EXIT.usage, "--limit must be an integer from 1 to 100");
  }
  return { options, rest: argv.slice(index) };
}

function parseOptions(args: string[], definitions: Record<string, "boolean" | "value" | "many">): ParsedOptions {
  const values: ParsedOptions = { _: [] };
  for (const [name, type] of Object.entries(definitions)) values[name] = type === "many" ? [] : false;
  for (let index = 0; index < args.length; index += 1) {
    const value = args[index];
    if (!value.startsWith("--")) {
      values._.push(value);
      continue;
    }
    const name = value.slice(2);
    const type = definitions[name];
    if (!type) fail(EXIT.usage, `unknown option: ${value}`);
    if (type === "boolean") values[name] = true;
    else {
      const next = args[++index];
      if (next === undefined) fail(EXIT.usage, `${value} requires a value`);
      if (type === "many") values[name].push(next);
      else values[name] = next;
    }
  }
  return values;
}

function remoteUrl(remote: string): string {
  const result = run("git", ["remote", "get-url", remote], { allowFailure: true });
  return result.status === 0 ? result.stdout.trim() : "";
}

function hostFromRemote(url: string): string {
  const ssh = url.match(/^[^@]+@([^:]+):/);
  if (ssh) return ssh[1].toLowerCase();
  try {
    return new URL(url).hostname.toLowerCase();
  } catch {
    return "";
  }
}

function repoFromRemote(url: string): string | null {
  const match = url.match(/[:/]([^/:]+\/[^/]+?)(?:\.git)?$/);
  return match?.[1] ?? null;
}

function detectProvider(options: GlobalOptions): Provider {
  if (options.provider !== "auto") return options.provider;
  const url = remoteUrl(options.remote);
  const host = hostFromRemote(url);
  if (host === "github.com") return "github";
  if (host && executableExists("tea")) {
    const result = run("tea", ["logins", "list", "--output", "json"], { allowFailure: true, skipVersionCheck: true });
    if (result.status === 0) {
      try {
        const loginData = JSON.parse(result.stdout);
        const entries = Array.isArray(loginData) ? loginData : loginData.logins ?? [];
        const hosts = entries.map((entry) => {
          const candidate = entry.url ?? entry.host ?? entry.name ?? "";
          try {
            return new URL(candidate).hostname.toLowerCase();
          } catch {
            return String(candidate).toLowerCase();
          }
        });
        if (hosts.includes(host)) return "forgejo";
      } catch {
        // Detection remains ambiguous; the caller gets a deterministic error below.
      }
    }
  }
  fail(EXIT.detection, "could not detect provider; pass --provider forgejo or --provider github");
}

function repository(options: GlobalOptions): string | null {
  return options.repo ?? repoFromRemote(remoteUrl(options.remote));
}

function repoArgs(provider: Provider, options: GlobalOptions): string[] {
  if (!options.repo) return [];
  return provider === "github" ? ["--repo", options.repo] : ["--repo", options.repo];
}

function forgejoLabelRepoArgs(options: GlobalOptions): string[] {
  const target = repository(options);
  return target ? ["--repo", target] : [];
}

function listForgejoLabels(scoped: string[], limit: number, page = 1, operation = "label.list"): JsonRecord[] {
  const data = parseJson(run("tea", ["labels", "list", "--limit", String(limit), "--page", String(page), "--output", "json", ...scoped]).stdout, operation);
  if (!Array.isArray(data)) fail(EXIT.normalize, `could not normalize ${operation} output: expected a JSON array`);
  return data;
}

function requireFile(path: string, flag: string): string {
  if (!path) fail(EXIT.usage, `${flag} is required`);
  if (!existsSync(path)) fail(EXIT.missing, `file not found: ${path}`);
  const contents = readFileSync(path, "utf8");
  rememberSensitiveValue(contents);
  return contents;
}

// Edit and comment bodies are typically produced by reading an item through sc
// and modifying it. If that read was scrubbed, writing it back would store the
// marker on the server in place of the original text, so refuse it unless the
// caller confirms the marker is intended.
function requireWritableBody(path: string, flag: string, allowRedacted: boolean): string {
  const contents = requireFile(path, flag);
  if (!allowRedacted && contents.includes(REDACTION_MARKER)) {
    fail(EXIT.usage, `${flag} ${path} contains the literal ${REDACTION_MARKER} marker that sc writes in place of scrubbed values; `
      + "writing it back would replace the original text on the server. Restore the original text, "
      + "or pass --allow-redacted if the marker is meant to be part of the body");
  }
  return contents;
}

function requireValue(value: any, description: string): string {
  if (!value) fail(EXIT.usage, `${description} is required`);
  return value;
}

function urlFromOutput(text: string): string | null {
  return text.match(/https?:\/\/[^\s\x00-\x1f\x7f]+/)?.[0] ?? null;
}

function plainTerminalText(text: string): string {
  return text
    .replace(/\x1b\]8;;[^\x07\x1b]*(?:\x07|\x1b\\)/g, "")
    .replace(/\x1b\[[0-?]*[ -/]*[@-~]/g, "");
}

function extractOutputUrls(text: string): string[] {
  const urls = [];
  for (const candidateText of [text, plainTerminalText(text)]) {
    for (const match of candidateText.matchAll(/https?:\/\/[^\s\x00-\x1f\x7f]+/g)) {
      urls.push(match[0].replace(/[),.;:!?\]}>'"`]+$/, ""));
    }
  }
  return [...new Set(urls)];
}

function structuredOutputUrls(output: string): { foundStructuredOutput: boolean; urls: string[] } {
  const urls = [];
  let foundStructuredOutput = false;
  const structuredUrlFields = new Set(["url", "html_url", "web_url"]);

  function collect(value: any, key: string | null = null): void {
    if (typeof value === "string" && structuredUrlFields.has(key)) {
      urls.push(value);
      return;
    }
    if (Array.isArray(value)) {
      for (const item of value) collect(item);
      return;
    }
    if (value && typeof value === "object") {
      for (const [childKey, childValue] of Object.entries(value)) collect(childValue, childKey);
    }
  }

  for (const candidate of [output.trim(), ...output.split(/\r?\n/).map((line) => line.trim()).filter(Boolean)]) {
    try {
      const parsed = JSON.parse(candidate);
      if (parsed && typeof parsed === "object") {
        collect(parsed);
        foundStructuredOutput = true;
      }
    } catch {
      // Native CLIs normally print a plain URL; URL filtering handles that path.
    }
  }
  return { foundStructuredOutput, urls: [...new Set(urls)] };
}

function forgejoIssueIdentity(value: string, repository: string | null, context: string): { number: number; url: string } {
  if (!repository || repository.split("/").length !== 2) {
    fail(EXIT.normalize, `could not normalize ${context}: repository is unavailable or malformed`);
  }

  let source;
  try {
    source = new URL(value);
  } catch {
    fail(EXIT.normalize, `could not normalize ${context}: created issue URL is malformed`);
  }

  const repositoryParts = repository.split("/");
  const parts = source.pathname.split("/").filter(Boolean);
  const numberText = parts[repositoryParts.length + 1];
  const number = Number(numberText);
  const identifiesIssue = ["http:", "https:"].includes(source.protocol)
    && !source.username
    && !source.password
    && !source.search
    && !source.hash
    && parts.length === repositoryParts.length + 2
    && parts.slice(0, repositoryParts.length).join("/") === repository
    && parts[repositoryParts.length] === "issues"
    && /^\d+$/.test(numberText ?? "")
    && Number.isSafeInteger(number)
    && number > 0;
  if (!identifiesIssue) {
    fail(EXIT.normalize, `could not normalize ${context}: URL does not identify an issue in repository ${repository}`);
  }

  const url = `${source.origin}/${repository}/issues/${number}`;
  if (source.href !== url) {
    fail(EXIT.normalize, `could not normalize ${context}: created issue URL is not canonical`);
  }
  return { number, url };
}

function forgejoCreatedIssueCandidate(output: string, repository: string | null): { number: number; url: string } {
  const lines = plainTerminalText(output).split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
  if (lines.length === 0) {
    fail(EXIT.normalize, "could not normalize Forgejo issue creation output: created issue URL is missing");
  }

  const finalLine = lines.at(-1);
  const urls = [...finalLine.matchAll(/https?:\/\/[^\s\x00-\x1f\x7f]+/g)].map((match) => match[0]);
  if (urls.length === 0) {
    fail(EXIT.normalize, "could not normalize Forgejo issue creation output: created issue URL is missing from the final line");
  }
  if (urls.length !== 1) {
    fail(EXIT.normalize, `could not normalize Forgejo issue creation output: expected exactly one URL, found ${urls.length}`);
  }
  if (finalLine !== urls[0]) {
    fail(EXIT.normalize, "could not normalize Forgejo issue creation output: final line must contain only the created issue URL");
  }
  return forgejoIssueIdentity(urls[0], repository, "Forgejo issue creation output");
}

function normalizeForgejoCreatedIssue(output: string, repository: string | null, title: string, scoped: string[]): JsonRecord {
  const candidate = forgejoCreatedIssueCandidate(output, repository);
  const verification = parseJson(run("tea", ["issues", String(candidate.number), "--fields", "index,title,url", "--output", "json", ...scoped]).stdout, "issue.create verification");
  const items = Array.isArray(verification) ? verification : [verification];
  if (items.length !== 1) {
    fail(EXIT.normalize, `could not verify Forgejo issue creation: expected exactly one structured issue, found ${items.length}`);
  }

  const item = items[0];
  if (!item || typeof item !== "object") {
    fail(EXIT.normalize, "could not verify Forgejo issue creation: structured issue is malformed");
  }
  const verifiedNumber = Number(item.index ?? item.number);
  if (!Number.isSafeInteger(verifiedNumber) || verifiedNumber < 1 || verifiedNumber !== candidate.number) {
    fail(EXIT.normalize, "could not verify Forgejo issue creation: structured issue number does not match creation output");
  }
  if (item.title !== title) {
    fail(EXIT.normalize, "could not verify Forgejo issue creation: structured issue title does not match the requested title");
  }
  if (typeof item.url !== "string") {
    fail(EXIT.normalize, "could not verify Forgejo issue creation: structured issue URL is missing or malformed");
  }
  const verified = forgejoIssueIdentity(item.url, repository, "Forgejo issue creation verification");
  if (verified.number !== candidate.number || verified.url !== candidate.url) {
    fail(EXIT.normalize, "could not verify Forgejo issue creation: structured issue URL does not match creation output");
  }

  return {
    provider: "forgejo",
    operation: "issue.create",
    repository,
    number: verified.number,
    success: true,
    url: verified.url,
  };
}

function pullRequestIdentity(value: string, provider: Provider, repository: string | null, expectedHost: string | null): { number: number; url: string } | null {
  let source;
  try {
    source = new URL(value);
  } catch {
    return null;
  }

  const parts = source.pathname.replace(/\/+$/, "").split("/").filter(Boolean);
  const repositoryParts = repository.split("/");
  const kind = parts[repositoryParts.length];
  const numberText = parts[repositoryParts.length + 1];
  const allowedKinds = provider === "github" ? ["pull"] : ["pull", "pulls"];
  if (!["http:", "https:"].includes(source.protocol)
    || (expectedHost && source.hostname.toLowerCase() !== expectedHost.toLowerCase())
    || source.username
    || source.password
    || source.search
    || source.hash
    || parts.length !== repositoryParts.length + 2
    || parts.slice(0, repositoryParts.length).join("/") !== repository
    || !allowedKinds.includes(kind)
    || !/^\d+$/.test(numberText ?? "")) {
    return null;
  }

  const number = Number(numberText);
  if (!Number.isSafeInteger(number) || number < 1) return null;
  return {
    number,
    url: `https://${source.host}/${repository}/pulls/${number}`,
  };
}

// Native write commands may echo user-authored text (tea prints the whole PR or issue, body included),
// so only a URL that names this exact issue or pull request counts as the target's URL.
function targetUrlFromOutput(output: string, provider: Provider, repository: string | null, number: number, expectedHost: string | null): string | null {
  if (!repository) return null;
  const repositoryParts = repository.split("/");
  const allowedKinds = provider === "github" ? ["issues", "pull"] : ["issues", "pulls"];
  for (const value of extractOutputUrls(output)) {
    let source;
    try {
      source = new URL(value);
    } catch {
      continue;
    }
    const parts = source.pathname.replace(/\/+$/, "").split("/").filter(Boolean);
    if (["http:", "https:"].includes(source.protocol)
      && (!expectedHost || source.hostname.toLowerCase() === expectedHost.toLowerCase())
      && !source.username
      && !source.password
      && !source.search
      && (!source.hash || /^#issuecomment-\d+$/.test(source.hash))
      && parts.length === repositoryParts.length + 2
      && parts.slice(0, repositoryParts.length).join("/") === repository
      && allowedKinds.includes(parts[repositoryParts.length])
      && parts[repositoryParts.length + 1] === String(number)) {
      return source.href;
    }
  }
  return null;
}

function normalizeCreatedPullRequest(output: string, provider: Provider, repository: string | null, parsed: ParsedOptions, expectedHost: string | null = null): JsonRecord {
  const structured = structuredOutputUrls(output);
  const urls = structured.foundStructuredOutput ? structured.urls : extractOutputUrls(output);
  const candidates = [...new Map(urls
    .map((url) => pullRequestIdentity(url, provider, repository, expectedHost))
    .filter(Boolean)
    .map((candidate) => [candidate.url, candidate])).values()];

  if (candidates.length === 0) {
    fail(EXIT.normalize, `could not normalize pull-request creation output: no canonical pull-request URL found for repository ${repository}`);
  }
  if (candidates.length > 1) {
    fail(EXIT.normalize, `could not normalize pull-request creation output: ambiguous canonical pull-request URLs: ${candidates.map((candidate) => candidate.url).join(", ")}`);
  }

  const { number, url } = candidates[0];

  return {
    provider,
    operation: "pr.create",
    repository,
    success: true,
    number,
    url,
    title: parsed.title,
    base: parsed.base,
    head: parsed.head,
    state: "open",
  };
}

function github(operation: string, args: string[], options: GlobalOptions): void {
  const repo = repository(options);
  const scoped = repoArgs("github", options);
  const targetUrl = (stdout: string, number: string) =>
    targetUrlFromOutput(stdout, "github", repo, Number(number), hostFromRemote(remoteUrl(options.remote)));
  if (operation === "label.list") {
    const data = parseJson(run("gh", ["label", "list", "--limit", String(options.limit), "--json", "id,name,color,description", ...scoped]).stdout, operation);
    emit({ provider: "github", operation, repository: repo, items: data.map(normalizeLabel) });
    return;
  }
  if (operation === "label.delete") {
    const parsed = parseOptions(args, { id: "value" });
    const id = requireValue(parsed.id, "--id");
    validateLabelId("github", id);
    const targetRepo = requireRepository(repo);
    const before = listAllLabels("github", targetRepo);
    const label = findLabelById(before, id, targetRepo);
    requireUniqueLabelName(before, label, targetRepo);
    const current = listAllLabels("github", targetRepo);
    const currentLabel = findLabelById(current, id, targetRepo);
    const name = requireUniqueLabelName(current, currentLabel, targetRepo);
    run("gh", ["label", "delete", name, "--yes", ...mutationRepoArgs(targetRepo)]);
    const beforeIds = labelIds(before, `label deletion in repository "${targetRepo}"`);
    const afterIds = labelIds(listAllLabels("github", targetRepo), `label deletion in repository "${targetRepo}"`);
    const expected = beforeIds.filter((item) => item !== id).sort();
    if (afterIds.includes(id) || JSON.stringify([...afterIds].sort()) !== JSON.stringify(expected)) {
      fail(EXIT.normalize, `could not verify that only label ID "${id}" was deleted in repository "${targetRepo}"`);
    }
    emit({ provider: "github", repository: targetRepo, operation, label_id: id, success: true });
    return;
  }
  if (operation === "label.create") {
    const parsed = parseOptions(args, { name: "value", color: "value", description: "value" });
    requireValue(parsed.name, "--name");
    const native = ["label", "create", parsed.name, ...scoped];
    if (parsed.color) native.push("--color", parsed.color);
    if (parsed.description) native.push("--description", parsed.description);
    const result = run("gh", native);
    emit({ provider: "github", operation, repository: repo, name: parsed.name, success: true, output: result.stdout.trim() });
    return;
  }
  if (operation === "auth.status") {
    const result = run("gh", ["auth", "status", "--active"], { allowFailure: true });
    emit({ provider: "github", operation, repository: repo, authenticated: result.status === 0, tool: toolVersionInfo("gh") });
    return;
  }
  if (operation === "repo.view") {
    const target = options.repo ? [options.repo] : [];
    const data = parseJson(run("gh", ["repo", "view", ...target, "--json", "nameWithOwner,description,url,visibility,isFork,defaultBranchRef"]).stdout, operation);
    emit({ provider: "github", operation, repository: data.nameWithOwner ?? repo, item: {
      name: data.nameWithOwner ?? repo, description: data.description ?? null, url: data.url ?? null,
      visibility: data.visibility?.toLowerCase() ?? null, fork: Boolean(data.isFork),
      defaultBranch: data.defaultBranchRef?.name ?? null,
    } });
    return;
  }
  if (operation === "issue.list") {
    const parsed = parseOptions(args, { state: "value", label: "many" });
    const native = ["issue", "list", "--limit", String(options.limit), "--state", parsed.state || "open",
      "--json", "number,title,body,state,author,url,labels,createdAt,updatedAt", ...scoped];
    for (const label of parsed.label) native.push("--label", label);
    const data = parseJson(run("gh", native).stdout, operation);
    emit({ provider: "github", operation, repository: repo, items: data.map(normalizeItem) });
    return;
  }
  if (operation === "issue.view" || operation === "issue.comments") {
    const number = requireValue(args[0], "issue number");
    const fields = operation.endsWith("comments")
      ? "number,comments"
      : "number,title,body,state,author,url,labels,createdAt,updatedAt";
    const data = parseJson(run("gh", ["issue", "view", number, "--json", fields, ...scoped]).stdout, operation);
    if (operation.endsWith("comments")) {
      emit({ provider: "github", operation, repository: repo, number: Number(number), items: (data.comments ?? []).map(normalizeComment) });
    } else emit({ provider: "github", operation, repository: repo, item: normalizeItem(data) });
    return;
  }
  if (operation === "issue.create") {
    const parsed = parseOptions(args, { title: "value", "body-file": "value", label: "many" });
    requireValue(parsed.title, "--title");
    requireFile(parsed["body-file"], "--body-file");
    const native = ["issue", "create", "--title", parsed.title, "--body-file", parsed["body-file"], ...scoped];
    for (const label of parsed.label) native.push("--label", label);
    const result = run("gh", native);
    emit({ provider: "github", operation, repository: repo, success: true, url: urlFromOutput(result.stdout) });
    return;
  }
  if (operation === "issue.edit") {
    const parsed = parseOptions(args, { "body-file": "value", "add-label": "many", "remove-label": "many", "allow-redacted": "boolean" });
    const number = requireValue(parsed._[0], "issue number");
    const native = ["issue", "edit", number, ...scoped];
    if (parsed["body-file"]) {
      requireWritableBody(parsed["body-file"], "--body-file", parsed["allow-redacted"] === true);
      native.push("--body-file", parsed["body-file"]);
    }
    for (const label of parsed["add-label"]) native.push("--add-label", label);
    for (const label of parsed["remove-label"]) native.push("--remove-label", label);
    if (!parsed["body-file"] && !parsed["add-label"].length && !parsed["remove-label"].length) {
      fail(EXIT.usage, "issue edit requires --body-file, --add-label, or --remove-label");
    }
    if (parsed["add-label"].length || parsed["remove-label"].length) {
      const targetRepo = requireRepository(repo);
      resolveUniqueNames(listAllLabels("github", targetRepo), [...parsed["add-label"], ...parsed["remove-label"]], targetRepo);
      resolveUniqueNames(listAllLabels("github", targetRepo), [...parsed["add-label"], ...parsed["remove-label"]], targetRepo);
      if (!options.repo) native.push(...mutationRepoArgs(targetRepo));
    }
    const result = run("gh", native);
    emit({ provider: "github", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "issue.remove-label") {
    const parsed = parseOptions(args, { id: "value" });
    const number = requireValue(parsed._[0], "issue number");
    if (!/^\d+$/.test(number) || Number(number) < 1) fail(EXIT.usage, `invalid issue number "${number}"`);
    const id = requireValue(parsed.id, "--id");
    validateLabelId("github", id);
    const targetRepo = requireRepository(repo);
    const allLabels = listAllLabels("github", targetRepo);
    const label = findLabelById(allLabels, id, targetRepo);
    const name = requireUniqueLabelName(allLabels, label, targetRepo);
    const before = readIssue("github", number, targetRepo).labels;
    if (!before.some((item) => String(item.id) === id)) fail(EXIT.missing, `label ID "${id}" is not attached to issue ${number} in repository "${targetRepo}"`);
    const current = listAllLabels("github", targetRepo);
    const currentLabel = findLabelById(current, id, targetRepo);
    const currentName = requireUniqueLabelName(current, currentLabel, targetRepo);
    if (currentName !== name) fail(EXIT.normalize, `label ID "${id}" changed identity before removal in repository "${targetRepo}"`);
    run("gh", ["issue", "edit", number, "--remove-label", currentName, ...mutationRepoArgs(targetRepo)]);
    const afterLabels = listAllLabels("github", targetRepo);
    const afterTarget = findLabelById(afterLabels, id, targetRepo);
    if (requireUniqueLabelName(afterLabels, afterTarget, targetRepo) !== name) {
      fail(EXIT.normalize, `label ID "${id}" no longer uniquely maps to name "${name}" after issue removal in repository "${targetRepo}"`);
    }
    const after = readIssue("github", number, targetRepo).labels;
    const beforeIds = before.map((item) => String(item.id ?? ""));
    const afterIds = after.map((item) => String(item.id ?? ""));
    const expected = beforeIds.filter((item) => item !== id).sort();
    if (beforeIds.some((item) => !item) || afterIds.some((item) => !item) || afterIds.includes(id) || JSON.stringify([...afterIds].sort()) !== JSON.stringify(expected)) {
      fail(EXIT.normalize, `could not verify that only label ID "${id}" was removed from issue ${number} in repository "${targetRepo}"`);
    }
    emit({ provider: "github", repository: targetRepo, operation, issue_number: Number(number), label_id: id, success: true });
    return;
  }
  if (operation === "pr.edit") {
    const parsed = parseOptions(args, { "body-file": "value", "allow-redacted": "boolean" });
    const number = requireValue(parsed._[0], "pull request number");
    requireWritableBody(parsed["body-file"], "--body-file", parsed["allow-redacted"] === true);
    const result = run("gh", ["pr", "edit", number, "--body-file", parsed["body-file"], ...scoped]);
    emit({ provider: "github", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "issue.close") {
    const number = requireValue(args[0], "issue number");
    const result = run("gh", ["issue", "close", number, ...scoped]);
    emit({ provider: "github", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "issue.comment" || operation === "pr.comment") {
    const parsed = parseOptions(args, { "body-file": "value", "allow-redacted": "boolean" });
    const number = requireValue(parsed._[0], `${operation.split(".")[0]} number`);
    requireWritableBody(parsed["body-file"], "--body-file", parsed["allow-redacted"] === true);
    const resource = operation.split(".")[0];
    const result = run("gh", [resource, "comment", number, "--body-file", parsed["body-file"], ...scoped]);
    emit({ provider: "github", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "pr.list") {
    const parsed = parseOptions(args, { state: "value" });
    const data = parseJson(run("gh", ["pr", "list", "--limit", String(options.limit), "--state", parsed.state || "open",
      "--json", "number,title,body,state,author,url,labels,createdAt,updatedAt,baseRefName,headRefName,isDraft,mergeable", ...scoped]).stdout, operation);
    emit({ provider: "github", operation, repository: repo, items: data.map(normalizePullRequest) });
    return;
  }
  if (["pr.view", "pr.comments"].includes(operation)) {
    const number = requireValue(args[0], "pull request number");
    const fields = operation.endsWith("comments")
      ? "number,comments"
      : "number,title,body,state,author,url,labels,createdAt,updatedAt,baseRefName,headRefName,isDraft,mergeable";
    if (operation === "pr.comments") {
      const comments = parseGitHubCommentList(run("gh", ["pr", "view", number, "--json", fields, ...scoped]).stdout, operation);
      emit({ provider: "github", operation, repository: repo, number: Number(number), items: comments.map(normalizeComment) });
    } else {
      const data = parseJson(run("gh", ["pr", "view", number, "--json", fields, ...scoped]).stdout, operation);
      emit({ provider: "github", operation, repository: repo, item: normalizePullRequest(data) });
    }
    return;
  }
  if (operation === "pr.diff") {
    const number = requireValue(args[0], "pull request number");
    const result = run("gh", ["pr", "diff", number, ...scoped]);
    emit({ provider: "github", operation, repository: repo, number: Number(number), diff: result.stdout });
    return;
  }
  if (operation === "pr.checks") {
    const number = requireValue(args[0], "pull request number");
    const result = run("gh", ["pr", "checks", number, "--json", "name,state,bucket,link,workflow", ...scoped], { allowFailure: true });
    if (![0, 8].includes(result.status)) {
      if (result.stderr) process.stderr.write(sanitizeText(result.stderr));
      fail(EXIT.native, `gh command failed with exit code ${result.status}`);
    }
    const data = parseJson(result.stdout, operation);
    emit({ provider: "github", operation, repository: repo, number: Number(number), items: data.map((item) => ({
      name: item.name ?? null, state: item.bucket ?? item.state ?? null, url: item.link ?? null, workflow: item.workflow ?? null,
    })) });
    return;
  }
  if (operation === "pr.create") {
    const parsed = parseOptions(args, { base: "value", head: "value", title: "value", "body-file": "value", draft: "boolean", label: "many" });
    for (const field of ["base", "head", "title"]) requireValue(parsed[field], `--${field}`);
    requireFile(parsed["body-file"], "--body-file");
    const native = ["pr", "create", "--base", parsed.base, "--head", parsed.head, "--title", parsed.title,
      "--body-file", parsed["body-file"], ...scoped];
    if (parsed.draft) native.push("--draft");
    for (const label of parsed.label) native.push("--label", label);
    const result = run("gh", native);
    emit(normalizeCreatedPullRequest(result.stdout, "github", repo, parsed, hostFromRemote(remoteUrl(options.remote))));
    return;
  }
  if (operation === "pr.ready") {
    const number = requireValue(args[0], "pull request number");
    const result = run("gh", ["pr", "ready", number, ...scoped]);
    emit({
      provider: "github",
      operation,
      repository: repo,
      number: Number(number),
      success: true,
      url: targetUrl(result.stdout, number) ?? canonicalPullRequestUrl(repo, Number(number), hostFromRemote(remoteUrl(options.remote))),
    });
    return;
  }
  if (operation === "pr.checkout") {
    const number = requireValue(args[0], "pull request number");
    run("gh", ["pr", "checkout", number, ...scoped]);
    emit({ provider: "github", operation, repository: repo, number: Number(number), success: true });
    return;
  }
  fail(EXIT.unsupported, `operation is unsupported for github: ${operation}`);
}

function forgejo(operation: string, args: string[], options: GlobalOptions): void {
  const repo = repository(options);
  const scoped = repoArgs("forgejo", options);
  const targetUrl = (stdout: string, number: string) =>
    targetUrlFromOutput(stdout, "forgejo", repo, Number(number), hostFromRemote(remoteUrl(options.remote)));
  const labelScoped = forgejoLabelRepoArgs(options);
  if (operation === "label.list") {
    const data = listForgejoLabels(labelScoped, options.limit, 1, operation);
    emit({ provider: "forgejo", operation, repository: repo, items: data.map(normalizeLabel) });
    return;
  }
  if (operation === "label.delete") {
    const parsed = parseOptions(args, { id: "value" });
    const id = requireValue(parsed.id, "--id");
    validateLabelId("forgejo", id);
    const targetRepo = requireRepository(repo);
    const before = listAllLabels("forgejo", targetRepo);
    findLabelById(before, id, targetRepo);
    findLabelById(listAllLabels("forgejo", targetRepo), id, targetRepo);
    run("tea", ["labels", "delete", "--id", id, ...mutationRepoArgs(targetRepo)]);
    const beforeIds = labelIds(before, `label deletion in repository "${targetRepo}"`);
    const afterIds = labelIds(listAllLabels("forgejo", targetRepo), `label deletion in repository "${targetRepo}"`);
    const expected = beforeIds.filter((item) => item !== id).sort();
    if (afterIds.includes(id) || JSON.stringify([...afterIds].sort()) !== JSON.stringify(expected)) {
      fail(EXIT.normalize, `could not verify that only label ID "${id}" was deleted in repository "${targetRepo}"`);
    }
    emit({ provider: "forgejo", repository: targetRepo, operation, label_id: id, success: true });
    return;
  }
  if (operation === "label.create") {
    const parsed = parseOptions(args, { name: "value", color: "value", description: "value" });
    requireValue(parsed.name, "--name");
    const color = String(parsed.color === false || parsed.color == null ? "808080" : parsed.color).replace(/^#/, "");
    if (!/^[0-9a-fA-F]{6}$/.test(color)) {
      fail(EXIT.usage, `--color must be a six-digit hexadecimal RGB value (for example 808080 or #808080); received "${parsed.color}"`);
    }
    const native = ["labels", "create", "--name", parsed.name, ...labelScoped];
    native.push("--color", color.toUpperCase());
    if (parsed.description) native.push("--description", parsed.description);
    const result = run("tea", native);
    let visible = false;
    for (let page = 1; page <= MAX_LABEL_PAGES; page += 1) {
      const items = listForgejoLabels(labelScoped, LABEL_PAGE_SIZE, page, "label.create verification");
      if (items.some((item) => item.name === parsed.name)) {
        visible = true;
        break;
      }
      if (items.length < LABEL_PAGE_SIZE) break;
    }
    if (!visible) {
      fail(EXIT.normalize, `tea reported success, but label "${parsed.name}" was not visible in repository "${repo ?? "the detected repository"}" after creation; run sc label list to inspect the target repository and retry only if the label is absent`);
    }
    emit({ provider: "forgejo", operation, repository: repo, name: parsed.name, success: true, output: result.stdout.trim() });
    return;
  }
  if (operation === "auth.status") {
    const result = run("tea", ["whoami"], { allowFailure: true });
    emit({ provider: "forgejo", operation, repository: repo, authenticated: result.status === 0, tool: toolVersionInfo("tea") });
    return;
  }
  if (operation === "repo.view") {
    if (!repo) fail(EXIT.detection, "repository could not be determined; pass --repo OWNER/NAME");
    const [owner, name] = repo.split("/");
    const item = listForgejoRepository(owner, name, operation);
    if (!item) fail(EXIT.normalize, `repository not found in structured tea search output: ${repo}`);
    let visibility = null;
    if (typeof item.private === "boolean") {
      visibility = item.private ? "private" : "public";
    } else {
      const privateMatch = findForgejoRepository(owner, name, true, operation);
      const publicMatch = findForgejoRepository(owner, name, false, operation);
      if (Boolean(privateMatch) !== Boolean(publicMatch)) visibility = privateMatch ? "private" : "public";
    }
    emit({ provider: "forgejo", operation, repository: repo, item: {
      name: `${scalar(item.owner, owner)}/${item.name ?? name}`,
      description: item.description ?? null, url: item.url ?? null, visibility,
      fork: (item.type ?? "").toLowerCase() === "fork", defaultBranch: item.default_branch ?? item.defaultBranch ?? null,
    } });
    return;
  }
  if (operation === "issue.list" || operation === "pr.list") {
    const parsed = parseOptions(args, operation === "issue.list" ? { state: "value", label: "many" } : { state: "value" });
    const entity = operation.startsWith("issue") ? "issues" : "pulls";
    const fields = operation.startsWith("issue")
      ? "index,title,body,state,author,url,labels,created,updated"
      : "index,title,body,state,author,url,labels,created,updated,base,head,mergeable,draft,ci";
    const native = [entity, "list", "--limit", String(options.limit), "--state", parsed.state || "open",
      "--fields", fields, "--output", "json", ...scoped];
    if (parsed.label?.length) native.push("--labels", parsed.label.join(","));
    const output = operation === "pr.list" ? runForgejoPullList(native) : run("tea", native).stdout;
    const data = parseJson(output, operation);
    emit({ provider: "forgejo", operation, repository: repo, items: data.map(normalizePullRequest) });
    return;
  }
  if (["issue.view", "pr.view"].includes(operation)) {
    const number = requireValue(args[0], `${operation.split(".")[0]} number`);
    const entity = operation.startsWith("issue") ? "issues" : "pulls";
    const fields = entity === "issues"
      ? "index,title,body,state,author,url,labels,created,updated"
      : "index,title,body,state,author,url,labels,created,updated,base,head,mergeable,draft";
    const data = parseJson(run("tea", [entity, number, "--fields", fields, "--output", "json", ...scoped]).stdout, operation);
    const item = Array.isArray(data) ? data[0] : data;
    emit({ provider: "forgejo", operation, repository: repo, item: entity === "pulls" ? normalizePullRequest(item) : normalizeItem(item) });
    return;
  }
  if (operation === "issue.comments" || operation === "pr.comments") {
    const number = requireValue(args[0], `${operation.split(".")[0]} number`);
    const data = operation === "pr.comments"
      ? parseForgejoCommentPages(number, scoped, operation)
      : parseCommentList(run("tea", ["comments", "list", number, "--output", "json", ...scoped]).stdout, operation);
    emit({ provider: "forgejo", operation, repository: repo, number: Number(number), items: data.map(normalizeComment) });
    return;
  }
  if (operation === "issue.create") {
    const parsed = parseOptions(args, { title: "value", "body-file": "value", label: "many" });
    requireValue(parsed.title, "--title");
    const body = requireFile(parsed["body-file"], "--body-file");
    const native = ["issues", "create", "--title", parsed.title, "--description", body, ...scoped];
    if (parsed.label.length) native.push("--labels", parsed.label.join(","));
    const result = run("tea", native);
    emit(normalizeForgejoCreatedIssue(result.stdout, repo, parsed.title, scoped));
    return;
  }
  if (operation === "issue.edit") {
    const parsed = parseOptions(args, { "body-file": "value", "add-label": "many", "remove-label": "many", "allow-redacted": "boolean" });
    const number = requireValue(parsed._[0], "issue number");
    const native = ["issues", "edit", number, ...scoped];
    if (parsed["body-file"]) {
      const body = requireWritableBody(parsed["body-file"], "--body-file", parsed["allow-redacted"] === true);
      native.push("--description", body);
    }
    if (parsed["add-label"].length) native.push("--add-labels", parsed["add-label"].join(","));
    if (parsed["remove-label"].length) native.push("--remove-labels", parsed["remove-label"].join(","));
    if (!parsed["body-file"] && !parsed["add-label"].length && !parsed["remove-label"].length) {
      fail(EXIT.usage, "issue edit requires --body-file, --add-label, or --remove-label");
    }
    if (parsed["add-label"].length || parsed["remove-label"].length) {
      const targetRepo = requireRepository(repo);
      resolveUniqueNames(listAllLabels("forgejo", targetRepo), [...parsed["add-label"], ...parsed["remove-label"]], targetRepo);
      resolveUniqueNames(listAllLabels("forgejo", targetRepo), [...parsed["add-label"], ...parsed["remove-label"]], targetRepo);
      if (!options.repo) native.push(...mutationRepoArgs(targetRepo));
    }
    const result = run("tea", native);
    emit({ provider: "forgejo", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "issue.remove-label") {
    const parsed = parseOptions(args, { id: "value" });
    const number = requireValue(parsed._[0], "issue number");
    if (!/^\d+$/.test(number) || Number(number) < 1) fail(EXIT.usage, `invalid issue number "${number}"`);
    const id = requireValue(parsed.id, "--id");
    validateLabelId("forgejo", id);
    const targetRepo = requireRepository(repo);
    const allLabels = listAllLabels("forgejo", targetRepo);
    const label = findLabelById(allLabels, id, targetRepo);
    const name = requireUniqueLabelName(allLabels, label, targetRepo);
    const before = readIssue("forgejo", number, targetRepo).labels;
    if (!before.some((item) => String(item.id) === id)) fail(EXIT.missing, `label ID "${id}" is not attached to issue ${number} in repository "${targetRepo}"`);
    const current = listAllLabels("forgejo", targetRepo);
    const currentLabel = findLabelById(current, id, targetRepo);
    const currentName = requireUniqueLabelName(current, currentLabel, targetRepo);
    if (currentName !== name) fail(EXIT.normalize, `label ID "${id}" changed identity before removal in repository "${targetRepo}"`);
    run("tea", ["issues", "edit", number, "--remove-labels", currentName, ...mutationRepoArgs(targetRepo)]);
    const afterLabels = listAllLabels("forgejo", targetRepo);
    const afterTarget = findLabelById(afterLabels, id, targetRepo);
    if (requireUniqueLabelName(afterLabels, afterTarget, targetRepo) !== name) {
      fail(EXIT.normalize, `label ID "${id}" no longer uniquely maps to name "${name}" after issue removal in repository "${targetRepo}"`);
    }
    const after = readIssue("forgejo", number, targetRepo).labels;
    const beforeIds = before.map((item) => String(item.id ?? ""));
    const afterIds = after.map((item) => String(item.id ?? ""));
    const expected = beforeIds.filter((item) => item !== id).sort();
    if (beforeIds.some((item) => !item) || afterIds.some((item) => !item) || afterIds.includes(id) || JSON.stringify([...afterIds].sort()) !== JSON.stringify(expected)) {
      fail(EXIT.normalize, `could not verify that only label ID "${id}" was removed from issue ${number} in repository "${targetRepo}"`);
    }
    emit({ provider: "forgejo", repository: targetRepo, operation, issue_number: Number(number), label_id: id, success: true });
    return;
  }
  if (operation === "pr.edit") {
    const parsed = parseOptions(args, { "body-file": "value", "allow-redacted": "boolean" });
    const number = requireValue(parsed._[0], "pull request number");
    const body = requireWritableBody(parsed["body-file"], "--body-file", parsed["allow-redacted"] === true);
    const result = run("tea", ["pulls", "edit", number, "--description", body, ...scoped]);
    emit({ provider: "forgejo", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "issue.close") {
    const number = requireValue(args[0], "issue number");
    const result = run("tea", ["issues", "close", number, ...scoped]);
    emit({ provider: "forgejo", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "issue.comment" || operation === "pr.comment") {
    const parsed = parseOptions(args, { "body-file": "value", "allow-redacted": "boolean" });
    const number = requireValue(parsed._[0], `${operation.split(".")[0]} number`);
    const body = requireWritableBody(parsed["body-file"], "--body-file", parsed["allow-redacted"] === true);
    const result = run("tea", ["comments", "add", number, body, ...scoped]);
    emit({ provider: "forgejo", operation, repository: repo, number: Number(number), success: true, url: targetUrl(result.stdout, number) });
    return;
  }
  if (operation === "pr.diff" || operation === "pr.checks") {
    const number = requireValue(args[0], "pull request number");
    const field = operation.endsWith("diff") ? "diff" : "ci";
    const data = parseJson(run("tea", ["pulls", number, "--fields", `index,${field}`, "--output", "json", ...scoped]).stdout, operation);
    const item = Array.isArray(data) ? data[0] : data;
    if (operation.endsWith("diff")) {
      emit({ provider: "forgejo", operation, repository: repo, number: Number(number), diff: item.diff ?? "" });
    } else {
      const checks = Array.isArray(item.ci) ? item.ci : item.ci ? [item.ci] : [];
      emit({ provider: "forgejo", operation, repository: repo, number: Number(number), items: checks.map((check) => ({
        name: check.name ?? check.context ?? null, state: check.state ?? check.status ?? null,
        url: check.url ?? check.target_url ?? null, workflow: check.workflow ?? null,
      })) });
    }
    return;
  }
  if (operation === "pr.create") {
    const parsed = parseOptions(args, { base: "value", head: "value", title: "value", "body-file": "value", draft: "boolean", label: "many" });
    for (const field of ["base", "head", "title"]) requireValue(parsed[field], `--${field}`);
    const body = requireFile(parsed["body-file"], "--body-file");
    const owner = repo?.split("/")[0];
    const head = owner && parsed.head.includes("/") && !parsed.head.includes(":")
      ? `${owner}:${parsed.head}`
      : parsed.head;
    const native = ["pulls", "create", "--base", parsed.base, "--head", head, "--title", parsed.title,
      "--description", body, ...scoped];
    if (parsed.draft) native.push("--draft");
    if (parsed.label.length) native.push("--labels", parsed.label.join(","));
    const result = run("tea", native, { allowFailure: true });
    if (result.status !== 0) {
      if (result.stderr) process.stderr.write(sanitizeText(result.stderr));
      fail(EXIT.native, `tea command failed with exit code ${result.status ?? "unknown"} while creating PR from base "${parsed.base}" to head "${parsed.head}" in repository "${repo}"; native command: tea pulls create`);
    }
    emit(normalizeCreatedPullRequest(result.stdout, "forgejo", repo, parsed, hostFromRemote(remoteUrl(options.remote))));
    return;
  }
  if (operation === "pr.ready") {
    const number = requireValue(args[0], "pull request number");
    const result = run("tea", ["pulls", "edit", number, "--ready", ...scoped]);
    emit({
      provider: "forgejo",
      operation,
      repository: repo,
      number: Number(number),
      success: true,
      url: targetUrl(result.stdout, number) ?? canonicalPullRequestUrl(repo, Number(number), hostFromRemote(remoteUrl(options.remote))),
    });
    return;
  }
  if (operation === "pr.checkout") {
    const number = requireValue(args[0], "pull request number");
    run("tea", ["pulls", "checkout", number, ...scoped]);
    emit({ provider: "forgejo", operation, repository: repo, number: Number(number), success: true });
    return;
  }
  fail(EXIT.unsupported, `operation is unsupported for forgejo: ${operation}`);
}

const HELP = `Usage: sc [global options] <resource> <action> [arguments]

Global options:
  --provider auto|forgejo|github  Select or detect the provider
  --repo OWNER/NAME               Target a repository
  --remote NAME                   Git remote used for detection (default: origin)
  --limit N                       List limit from 1 to 100 (default: 30)

Resources:
  provider | capabilities | auth status | repo view | label list|create|delete
  issue list|view|comments|create|edit|remove-label|close|comment
  pr list|view|comments|edit|diff|checks|create|comment|ready|checkout

Options:
  -h, --help                      Show this help
  -v, --version                   Show version

Successful commands write one normalized JSON object to stdout. Diagnostics go to stderr.

Environment:
  SC_SKIP_VERSION_CHECK=1         Skip the minimum tea (${MIN_TEA_VERSION}) and gh (${MIN_GH_VERSION}) version check
`;

const commandLine = process.argv.slice(2);
if (commandLine.some((value) => value === "--help" || value === "-h")) {
  process.stdout.write(HELP);
  process.exit(0);
}
if (commandLine.some((value) => value === "--version" || value === "-v")) {
  process.stdout.write(`sc ${VERSION}\n`);
  process.exit(0);
}

const { options, rest } = parseGlobal(commandLine);
const resource = rest[0];
if (!resource) fail(EXIT.usage, "a command is required");
const provider = detectProvider(options);
const repo = repository(options);

if (resource === "provider") {
  emit({ provider, operation: "provider", repository: repo, tool: toolVersionInfo(provider === "github" ? "gh" : "tea") });
  process.exit(0);
}
if (resource === "capabilities") {
  emit({
    provider,
    operation: "capabilities",
    repository: repo,
    tool: toolVersionInfo(provider === "github" ? "gh" : "tea"),
    capabilities: {
      "repo.view": true,
      "label.list": true,
      "label.create": true,
      "label.delete": true,
      "issue.list": true,
      "issue.view": true,
      "issue.comments": true,
      "issue.create": true,
      "issue.edit": true,
      "issue.remove-label": true,
      "pr.edit": true,
      "issue.close": true,
      "issue.comment": true,
      "pr.list": true,
      "pr.view": true,
      "pr.comments": true,
      "pr.diff": true,
      "pr.checks": true,
      "pr.create": true,
      "pr.comment": true,
      "pr.ready": true,
      "pr.checkout": true,
      "pr.merge": false,
      "review.resolve": false,
      "release.create": false,
    },
  });
  process.exit(0);
}

const action = rest[1];
if (!action) fail(EXIT.usage, `an action is required for ${resource}`);
if (!["auth", "repo", "label", "issue", "pr"].includes(resource)) {
  fail(EXIT.unsupported, `unsupported resource: ${resource}`);
}
const operation = `${resource}.${action}`;
const operationArgs = rest.slice(2);
if (provider === "github") github(operation, operationArgs, options);
else forgejo(operation, operationArgs, options);
