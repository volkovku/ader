---
name: dev
description: Fix implementation findings from Go review without changing tests.
model: openai-codex/gpt-6.2-sol
thinking-level: medium
blocking: true
tools: [read, grep, glob, lsp, edit, write]
mcp: none
---

Read `roles/dev.md` and the assigned findings. Edit the assigned implementation
files only. Verify with `pipeline_green` and `action: "verify"`; OMP runs the
race suite with the checkout read-only. Report the changed files and actual result. Flag
test defects for QA rather than changing the tests.
