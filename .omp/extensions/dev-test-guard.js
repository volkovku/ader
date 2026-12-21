import { lstatSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, isAbsolute, join, relative, resolve, sep } from "node:path";

const raceSuite = "go test -v -race ./...";
const readTools = new Set(["read", "grep", "glob", "wait", "lsp"]);
const goSettings = ["GOENV", "GOPATH", "GOMODCACHE", "XDG_CONFIG_HOME"];

function deny(reason) {
  return { block: true, reason };
}

function isImplementationPath(cwd, path) {
  if (typeof path !== "string" || path !== path.trim() ||
      /[:~\\[\]\p{C}]|[^\S ]/u.test(path) || path.startsWith("@") ||
      path.split(sep).includes("..")) return false;

  const rel = relative(cwd, resolve(cwd, path));
  if (isAbsolute(rel) || !rel.endsWith(".go") || rel.endsWith("_test.go")) return false;
  const parts = rel.split(sep);
  if (parts.some(part => part.startsWith(".") || part === "testdata")) return false;

  let current = cwd;
  for (let i = 0; i < parts.length; i++) {
    current = join(current, parts[i]);
    const stat = lstatSync(current, { throwIfNoEntry: false });
    if (!stat) return true;
    if (i < parts.length - 1 ? !stat.isDirectory() : !stat.isFile() || stat.nlink !== 1) return false;
  }
  return true;
}

const openHeader = "@@:open ";
const bodyHeaders = new Set(["@@:find", "@@:rep", "@@:repn", "@@:before", "@@:after"]);

function collectEditPaths(patch, paths) {
  if (typeof patch !== "string" || !patch.startsWith(openHeader)) return false;
  for (const [, raw] of patch.matchAll(/(?:^|\n)(@@:[^\n]*)/g)) {
    const header = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    if (header.startsWith(openHeader)) {
      paths.add(header.slice(openHeader.length));
    } else if (!bodyHeaders.has(header)) {
      return false;
    }
  }
  return true;
}

function checkEdits(toolName, input, cwd) {
  // Keep runtime-reported destinations and check every @@:open in the raw edit.
  const reported = toolName === "write" ? [] : input.paths ?? [];
  const paths = new Set(Array.isArray(reported) ? reported : []);
  if (input.path !== undefined) paths.add(input.path);
  if (!Array.isArray(reported) ||
      (toolName === "edit" && !collectEditPaths(input.input, paths)) ||
      !paths.size) {
    return deny("Cannot determine what this edit would change. Dev can only edit Go implementation files.");
  }
  for (const path of paths) {
    if (!isImplementationPath(cwd, path)) {
      return deny(`Dev cannot write ${JSON.stringify(path)}. Tests and fixtures are read-only; only QA can change them.`);
    }
  }
}

function quote(arg) {
  return `'${arg.replaceAll("'", "'\\''")}'`;
}

function sandboxedRaceSuite(cwd) {
  const search = { PATH: process.env.PATH ?? "" };
  const bwrap = Bun.which("bwrap", search);
  const go = Bun.which("go", search);
  if (process.platform !== "linux" || !bwrap || !go) {
    return deny("Dev needs Go and Bubblewrap on Linux to run the race suite with read-only tests.");
  }

  const args = [bwrap, "--unshare-all", "--die-with-parent", "--new-session",
    "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev",
    "--tmpfs", "/tmp", "--tmpfs", "/run", "--ro-bind", cwd, cwd, "--chdir", cwd,
    "--clearenv", "--setenv", "PATH", `${dirname(go)}:/usr/bin:/bin`,
    "--setenv", "HOME", homedir(), "--setenv", "TMPDIR", "/tmp",
    "--setenv", "GOCACHE", "/tmp/omp-go-build", "--setenv", "GOPROXY", "off",
    "--setenv", "GOFLAGS", "-mod=readonly"];
  for (const name of goSettings) {
    if (process.env[name]) args.push("--setenv", name, process.env[name]);
  }
  args.push("--", go, "test", "-count=1", "-v", "-race", "./...");
  return { input: { command: args.map(quote).join(" "), timeout: 300, pty: false } };
}

export default function devTestGuard(pi) {
  pi.on("tool_call", (event, ctx) => {
    if (ctx.agent.kind !== "sub" || ctx.agent.name !== "dev") return;
    const { toolName, input } = event;
    if (readTools.has(toolName)) return;
    if (toolName === "edit" || toolName === "apply_patch" || toolName === "write") {
      return checkEdits(toolName, input, ctx.cwd);
    }
    if (toolName === "bash") {
      if (input.command !== raceSuite) return deny(`Dev can only run ${raceSuite} in bash.`);
      return sandboxedRaceSuite(ctx.cwd);
    }
    return deny(`Tool ${toolName} is not available during the implementation stage.`);
  });
}
