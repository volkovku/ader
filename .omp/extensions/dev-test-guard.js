import { lstatSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, isAbsolute, join, relative, resolve, sep } from "node:path";

const greenTool = "pipeline_green";
const testTool = "pipeline_test";
const phaseEntry = "ader.pipeline.green";
const readTools = new Set(["read", "grep", "glob", "wait", "yield"]);
const lspQueries = new Set([
  "definition", "references", "hover", "symbols", "diagnostics", "type_definition",
  "implementation", "status", "capabilities",
]);
const goSettings = ["GOENV", "GOPATH", "GOMODCACHE", "XDG_CONFIG_HOME"];

function deny(reason) {
  return { block: true, reason };
}

function isGoWritePath(cwd, path, testsOnly) {
  if (typeof path !== "string" || path !== path.trim() ||
      /[:~\\[\]\p{C}]|[^\S ]/u.test(path) || path.startsWith("@") ||
      path.split(sep).includes("..")) return false;

  const rel = relative(cwd, resolve(cwd, path));
  if (isAbsolute(rel) || !rel.endsWith(".go") || rel.endsWith("_test.go") !== testsOnly) return false;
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

function checkEdits(toolName, input, cwd, testsOnly) {
  // Keep runtime-reported destinations and check every @@:open in the raw edit.
  const reported = toolName === "write" ? [] : input.paths ?? [];
  const paths = new Set(Array.isArray(reported) ? reported : []);
  if (input.path !== undefined) paths.add(input.path);
  if (!Array.isArray(reported) ||
      (toolName === "edit" && !collectEditPaths(input.input, paths)) ||
      !paths.size) {
    return deny("Cannot determine all edit targets.");
  }
  for (const path of paths) {
    if (!isGoWritePath(cwd, path, testsOnly)) {
      const policy = testsOnly ? "QA can only edit Go test files." : "Tests and fixtures are read-only during implementation.";
      return deny(`Cannot write ${JSON.stringify(path)}. ${policy}`);
    }
  }
}

const quietOutput = /^(?:=== (?:RUN|PAUSE|CONT|NAME)(?:\s|$)|\s*--- (?:PASS|SKIP):|PASS\s*$)/;

function failedTestOutput(stdout) {
  const diagnostics = [];
  const packages = new Map();
  for (const line of stdout.split("\n")) {
    if (!line) continue;
    let event;
    try {
      event = JSON.parse(line);
    } catch {
      diagnostics.push(`${line}\n`);
      continue;
    }
    const { Action: action, Package: pkg, Test: test, Output: output } = event ?? {};
    if (!pkg || action === "build-output") {
      if (output) diagnostics.push(output);
      continue;
    }
    let result = packages.get(pkg);
    if (!result) {
      result = { failed: false, successful: new Set(), output: [] };
      packages.set(pkg, result);
    }
    if (action === "fail") result.failed = true;
    if (test && (action === "pass" || action === "skip")) result.successful.add(test);
    if (action === "output" && output && !quietOutput.test(output)) {
      result.output.push({ test, output });
    }
  }
  for (const result of packages.values()) {
    if (!result.failed) continue;
    for (const { test, output } of result.output) {
      if (!result.successful.has(test)) diagnostics.push(output);
    }
  }
  return diagnostics.join("").trimEnd();
}

function testResult(result, passed, success, failure) {
  const text = passed ? success : [
    `${failure} (exit ${result.code}).`,
    failedTestOutput(result.stdout),
    result.stderr.trimEnd(),
  ].filter(Boolean).join("\n");
  return { content: [{ type: "text", text }], details: { exitCode: result.code }, isError: !passed };
}

function raceCommand(cwd) {
  const search = { PATH: process.env.PATH ?? "" };
  const bwrap = Bun.which("bwrap", search);
  const go = Bun.which("go", search);
  if (process.platform !== "linux" || !bwrap || !go) {
    return deny("The pipeline needs Go and Bubblewrap on Linux to run the race suite with read-only tests.");
  }

  const args = ["--unshare-all", "--die-with-parent", "--new-session",
    "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev",
    "--tmpfs", "/tmp", "--tmpfs", "/run", "--ro-bind", cwd, cwd, "--chdir", cwd,
    "--clearenv", "--setenv", "PATH", `${dirname(go)}:/usr/bin:/bin`,
    "--setenv", "HOME", homedir(), "--setenv", "TMPDIR", "/tmp",
    "--setenv", "GOCACHE", "/tmp/omp-go-build", "--setenv", "GOPROXY", "off",
    "--setenv", "GOFLAGS", "-mod=readonly"];
  for (const name of goSettings) {
    if (process.env[name]) args.push("--setenv", name, process.env[name]);
  }
  args.push("--", go, "test", "-json", "-count=1", "-race", "./...");
  return { program: bwrap, args };
}

export default function devTestGuard(pi) {
  const sessions = new Map();

  function phase(ctx) {
    const id = ctx.sessionManager.getSessionId();
    let state = sessions.get(id);
    if (!state) {
      const entry = ctx.sessionManager.getBranch().findLast(
        entry => entry.type === "custom" && entry.customType === phaseEntry,
      );
      state = { active: entry?.data?.active === true, running: false };
      sessions.set(id, state);
    }
    return state;
  }

  function setGreen(state, active) {
    pi.appendEntry(phaseEntry, { active });
    state.active = active;
  }

  for (const event of ["session_switch", "session_branch", "session_tree", "session_shutdown"]) {
    pi.on(event, (_event, ctx) => sessions.delete(ctx.sessionManager.getSessionId()));
  }

  pi.registerTool({
    name: testTool,
    label: "Pipeline Go tests",
    description: "Run Go tests for RED or a focused check outside GREEN. Show only failed tests and diagnostics.",
    loadMode: "essential",
    parameters: pi.zod.object({
      package: pi.zod.string().optional().describe("Local Go package pattern, defaults to ./..."),
      run: pi.zod.string().optional().describe("Optional Go test name regular expression"),
    }),
    async execute(_id, { package: pkg = "./...", run }, signal, _onUpdate, ctx) {
      if (ctx.agent.kind !== "main" || phase(ctx).active) {
        throw new Error("Unprotected test execution is only for the main session outside GREEN.");
      }
      if (pkg !== "." && (!pkg.startsWith("./") || pkg.split("/").includes(".."))) {
        throw new Error("Use a local Go package pattern.");
      }
      const args = ["test", "-json"];
      if (run !== undefined) args.push("-run", run);
      args.push(pkg);
      const result = await pi.exec("go", args, { cwd: ctx.cwd, signal, timeout: 300_000 });
      const passed = result.code === 0 && !result.killed && !signal?.aborted;
      return testResult(result, passed, "Go tests passed.", "Go tests failed or did not complete");
    },
  });

  pi.registerTool({
    name: greenTool,
    label: "Pipeline GREEN",
    description: "Start protected GREEN in the main session after RED, or verify it (also for Dev) with the read-only Go race suite. Shows failures only. Invoke on its own.",
    loadMode: "essential",
    parameters: pi.zod.object({ action: pi.zod.enum(["start", "verify"]) }),
    async execute(_id, { action }, signal, _onUpdate, ctx) {
      const main = ctx.agent.kind === "main";
      if (!main && ctx.agent.name !== "dev") {
        throw new Error("Protected verification is only for the main session or Dev.");
      }
      const state = phase(ctx);
      if (action === "start") {
        if (!main) throw new Error("Only the main session starts GREEN.");
        if (!state.active) setGreen(state, true);
        return { content: [{ type: "text", text: "GREEN active. Only implementation Go files are writable. Use pipeline_green verify for the race suite." }] };
      }
      if ((main && !state.active) || state.running) {
        throw new Error("GREEN must be active and have no verification in progress.");
      }
      const command = raceCommand(ctx.cwd);
      if (command.block) throw new Error(command.reason);
      state.running = true;
      try {
        const result = await pi.exec(command.program, command.args, { cwd: ctx.cwd, signal, timeout: 300_000 });
        const passed = result.code === 0 && !result.killed && !signal?.aborted && phase(ctx) === state;
        if (main && passed) setGreen(state, false);
        const success = `Go race suite passed in the read-only checkout.${main ? " GREEN complete." : ""}`;
        return testResult(result, passed, success, "Go race suite failed or did not complete");
      } finally {
        state.running = false;
      }
    },
  });

  pi.registerCommand("pipeline-abort-green", {
    description: "Abandon protected GREEN without marking it as passed",
    handler(_args, ctx) {
      if (ctx.agent.kind !== "main") return;
      if (!ctx.isIdle()) {
        ctx.ui.notify("Stop the active turn before abandoning GREEN.", "warning");
        return;
      }
      const state = phase(ctx);
      if (state.active) {
        setGreen(state, false);
        ctx.ui.notify("GREEN abandoned. Do not proceed to review without a new GREEN pass.", "warning");
      }
    },
  });

  pi.on("tool_call", (event, ctx) => {
    const { toolName, input } = event;
    const main = ctx.agent.kind === "main";
    const role = main ? (phase(ctx).active ? "green" : undefined) : ctx.agent.name;
    if (role !== "green" && role !== "dev" && role !== "qa" && role !== "reviewer") return;
    if (readTools.has(toolName) || (toolName === "lsp" && lspQueries.has(input.action))) return;
    if (toolName === greenTool && (role === "green" || role === "dev")) return;
    if (role === "green" && (toolName === "todo" || toolName === "ask")) return;
    if (role !== "reviewer" && (toolName === "edit" || toolName === "write")) {
      if ((role === "green" || role === "dev") && phase(ctx).running) {
        return deny("Wait for race verification before editing.");
      }
      return checkEdits(toolName, input, ctx.cwd, role === "qa");
    }
    return deny(`Tool ${toolName} is not available for ${role}.`);
  });
}
