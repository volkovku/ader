import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import devTestGuard from "../extensions/dev-test-guard.js";

const cwd = mkdtempSync(join(tmpdir(), "ader-dev-guard-"));
const ctx = { cwd, agent: { kind: "sub", name: "dev" } };

let onToolCall;
devTestGuard({
  on(_event, handler) {
    onToolCall = handler;
  },
});

function checkEdit(input, metadata = {}) {
  return onToolCall({ toolName: "edit", input: { ...metadata, i: "Editing reader code", input } }, ctx);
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
    assert.equal(onToolCall({ toolName: "write", input: { path } }, ctx)?.block, true, `block a write to ${path}`);
    const mixed = [editFile("reader.go"), editFile(path)].join("\n");
    assert.equal(checkEdit(mixed, { paths: ["reader.go"] })?.block, true, `block the entire mixed edit to ${path}`);
  }

  const literal = `${editFile("reader.go")}\nconst example = \`\n\\@@:open reader_test.go\n\``;
  assert.equal(checkEdit(literal), undefined, "an escaped header is not a target");

  assert.equal(checkEdit(undefined, { path: "reader.go" })?.block, true, "block an edit without a payload");
  const unknown = `${editFile("reader.go")}\n@@:unsupported`;
  assert.equal(checkEdit(unknown, { path: "reader.go" })?.block, true, "block unrecognized directives");
} finally {
  rmSync(cwd, { recursive: true, force: true });
}

console.log("Dev edit guard checks passed.");
