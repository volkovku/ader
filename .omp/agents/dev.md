---
name: dev
description: Implement the approved behavior and pass the Go race tests.
model: deepseek/deepseek-flash
thinking-level: high
blocking: true
tools: [read, grep, glob, lsp, edit, write, bash]
mcp: none
---

Read and follow `roles/dev.md`. Use `edit` and `write` only on implementation
files. For verification, call `bash` with exactly `go test -v -race ./...`;
OMP runs it with the checkout read-only. Report the changed files and the
actual test result. If a test appears wrong, report it for QA to review.
