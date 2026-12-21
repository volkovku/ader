import assert from "node:assert/strict";
import { linkSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import devTestGuard from "../extensions/dev-test-guard.js";

const cwd = mkdtempSync(join(tmpdir(), "ader-dev-guard-"));
const ctx = { ...main("dev", []), agent: { kind: "sub", name: "dev" } };
const qa = { cwd, agent: { kind: "sub", name: "qa" } };
const reviewer = { cwd, agent: { kind: "sub", name: "reviewer" } };

const entries = [];
const notices = [];
function main(sessionId = "main", branch = entries) {
  return {
    cwd,
    agent: { kind: "main" },
    sessionManager: { getSessionId: () => sessionId, getBranch: () => branch },
    isIdle: () => true,
    ui: { notify: text => notices.push(text) },
  };
}

function bindGuard() {
  const handlers = new Map();
  const tools = new Map();
  let abortGreen;
  let run = async () => ({ code: 0, stdout: "", stderr: "", killed: false });
  devTestGuard({
    on: (event, handler) => handlers.set(event, handler),
    registerTool: definition => tools.set(definition.name, definition),
    registerCommand: (_name, command) => { abortGreen = command.handler; },
    appendEntry: (customType, data) => entries.push({ type: "custom", customType, data }),
    zod: { object: shape => shape, enum: choices => choices, string: () => ({ optional: () => ({ describe: () => ({}) }) }) },
    exec: (...args) => run(...args),
  });
  const runTool = (name, args, context, signal) =>
    tools.get(name).execute(name, args, signal, undefined, context);
  return {
    call: (toolName, input, context = ctx) => handlers.get("tool_call")({ toolName, input }, context),
    start: (context = main()) => runTool("pipeline_green", { action: "start" }, context),
    verify: (context = main(), signal) => runTool("pipeline_green", { action: "verify" }, context, signal),
    test: (args = {}, context = main()) => runTool("pipeline_test", args, context),
    setRun: execute => { run = execute; },
    abortGreen,
  };
}

const guard = bindGuard();

function checkEdit(input, metadata = {}) {
  return guard.call("edit", { ...metadata, i: "Editing reader code", input });
}

function editFile(path) {
  return `@@:open ${path}\n@@:find\npackage tui\n@@:after\n\nconst updated = true`;
}

try {
  for (const file of ["reader.go", "help.go"]) {
    writeFileSync(join(cwd, file), "package tui\n");
  }

  assert.equal(checkEdit(editFile("reader.go")), undefined, "allow a normal implementation edit");
  const multi = [editFile("reader.go"), editFile("help.go")].join("\n").replaceAll("\n", "\r\n");
  assert.equal(checkEdit(multi), undefined, "allow an implementation-only edit with CRLF");

  for (const path of ["reader_test.go", "testdata/helper.go", "specs/chapter-modal.md"]) {
    assert.equal(checkEdit(editFile(path))?.block, true, `block an edit to ${path}`);
    assert.equal(guard.call("write", { path })?.block, true, `block a write to ${path}`);
    const mixed = [editFile("reader.go"), editFile(path)].join("\n");
    assert.equal(checkEdit(mixed, { paths: ["reader.go"] })?.block, true, `block the entire mixed edit to ${path}`);
  }

  const literal = `${editFile("reader.go")}\nconst example = \`\n\\@@:open reader_test.go\n\``;
  assert.equal(checkEdit(literal), undefined, "an escaped header is not a target");

  assert.equal(checkEdit(undefined, { path: "reader.go" })?.block, true, "block an edit without a payload");
  const unknown = `${editFile("reader.go")}\n@@:unsupported`;
  assert.equal(checkEdit(unknown, { path: "reader.go" })?.block, true, "block unrecognized directives");

  const test = { path: "reader_test.go" };
  const impl = { path: "reader.go" };
  assert.equal(guard.call("write", test, main()), undefined, "allow RED to write a test");
  assert.equal(guard.call("write", test, qa), undefined, "allow QA to correct a test");
  assert.equal(guard.call("write", impl, qa)?.block, true, "QA cannot change implementation");
  assert.equal(guard.call("bash", { command: "go test ./..." }, qa)?.block, true, "QA cannot execute commands");
  assert.equal(guard.call("read", test, reviewer), undefined, "reviewer can inspect a test");
  assert.equal(guard.call("edit", { input: editFile("reader.go") }, reviewer)?.block, true);
  assert.equal(guard.call("lsp", { action: "rename" }, reviewer)?.block, true);
  assert.equal(guard.call("lsp", { action: "references" }, reviewer), undefined);

  const mixed = { input: [editFile("reader.go"), editFile("reader_test.go")].join("\n") };
  symlinkSync("reader.go", join(cwd, "symlink.go"));
  linkSync(join(cwd, "help.go"), join(cwd, "hardlink.go"));
  assert.equal(guard.call("bash", { command: "go test ./..." })?.block, true);
  assert.equal(guard.call("pipeline_green", { action: "verify" }), undefined, "Dev can verify in the sandbox");
  assert.equal(guard.call("pipeline_test", {})?.block, true, "Dev cannot run unsandboxed tests");
  assert.equal(guard.call("pipeline_test", {}, qa)?.block, true);
  assert.equal(guard.call("pipeline_green", { action: "verify" }, reviewer)?.block, true);

  await assert.rejects(guard.verify(), /GREEN must be active/);
  await assert.rejects(guard.start(qa), /only for the main session or Dev/);
  await assert.rejects(guard.start(ctx), /Only the main session starts/);
  await guard.start();
  assert.equal(guard.call("write", impl, main()), undefined);
  for (const path of [test.path, "testdata/data.go", "symlink.go", "hardlink.go", "../escape.go", "local://escape.go"]) {
    assert.equal(guard.call("write", { path }, main())?.block, true, `GREEN denies ${path}`);
  }
  assert.equal(guard.call("edit", mixed, main())?.block, true, "GREEN rejects the entire mixed edit");
  await assert.rejects(guard.test(), /outside GREEN/);
  for (const tool of ["task", "eval", "bash", "ast_edit"]) {
    assert.equal(guard.call(tool, {}, main())?.block, true, `GREEN denies ${tool}`);
  }
  assert.equal(guard.call("write", test, main("other", [])), undefined, "GREEN is scoped to its session");

  const resumed = bindGuard();
  assert.equal(resumed.call("write", test, main())?.block, true, "resume restores GREEN");
  resumed.setRun(async (_program, args, { cwd: runCwd }) => {
    assert.deepEqual(args.slice(-5), ["test", "-json", "-count=1", "-race", "./..."]);
    assert.ok(args.includes("--unshare-all"));
    assert.deepEqual(args.slice(args.lastIndexOf("--ro-bind"), args.lastIndexOf("--ro-bind") + 3),
      ["--ro-bind", cwd, cwd]);
    assert.equal(runCwd, cwd);
    const events = [
      { Action: "output", Package: "reader", Test: "TestPass", Output: "passing test log\n" },
      { Action: "pass", Package: "reader", Test: "TestPass" },
      { Action: "output", Package: "reader", Test: "TestSkip", Output: "--- SKIP: TestSkip\n" },
      { Action: "skip", Package: "reader", Test: "TestSkip" },
      { Action: "output", Package: "reader", Test: "TestReader", Output: "--- FAIL: TestReader\n" },
      { Action: "output", Package: "reader", Test: "TestReader", Output: "wrong chapter\n" },
      { Action: "fail", Package: "reader", Test: "TestReader" },
      { Action: "fail", Package: "reader" },
    ];
    return { code: 1, killed: false, stdout: events.map(event => JSON.stringify(event)).join("\n"), stderr: "" };
  });
  const failure = await resumed.verify();
  assert.equal(failure.isError, true);
  assert.match(failure.content[0].text, /FAIL: TestReader\nwrong chapter/);
  assert.doesNotMatch(failure.content[0].text, /passing test log|TestSkip/);
  assert.deepEqual(await resumed.verify(ctx), failure, "Dev and main race checks report the same failures");
  assert.equal(resumed.call("write", test, main())?.block, true, "failure preserves GREEN");

  const abort = new AbortController();
  resumed.setRun(async (_program, _args, { signal }) => {
    assert.equal(signal, abort.signal);
    assert.equal(resumed.call("write", impl, main())?.block, true, "no edits during the race run");
    await assert.rejects(resumed.verify(), /no verification in progress/);
    abort.abort();
    return { code: -1, killed: true, stdout: "", stderr: "" };
  });
  assert.equal((await resumed.verify(main(), abort.signal)).isError, true);
  assert.equal(resumed.call("write", test, main())?.block, true, "cancellation preserves GREEN");

  resumed.setRun(async () => ({ code: 0, killed: false, stdout: "", stderr: "" }));
  assert.match((await resumed.verify()).content[0].text, /GREEN complete/);
  assert.equal(bindGuard().call("write", test, main()), undefined, "success persists end of GREEN");

  await resumed.start();
  resumed.abortGreen("", { ...main(), isIdle: () => false });
  assert.equal(resumed.call("write", test, main())?.block, true, "cannot abandon during a turn");
  resumed.abortGreen("", main());
  assert.match(notices.at(-1), /abandoned/);
  await assert.rejects(resumed.verify(), /GREEN must be active/, "abandonment never counts as a pass");

  resumed.setRun(async (program, args) => {
    assert.equal(program, "go");
    assert.deepEqual(args, ["test", "-json", "-run", "^TestReader$", "./internal/tui"]);
    return { code: 0, stdout: "passing test log\n", stderr: "", killed: false };
  });
  const clean = await resumed.test({ package: "./internal/tui", run: "^TestReader$" });
  assert.equal(clean.isError, false);
  assert.equal(clean.content[0].text, "Go tests passed.");
} finally {
  rmSync(cwd, { recursive: true, force: true });
}

console.log("Dev edit guard checks passed.");
