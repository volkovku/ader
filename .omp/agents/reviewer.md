---
name: reviewer
description: Independently review the Go changes against the approved specification.
model: openai-codex/gpt-6.2-sol
thinking-level: high
blocking: true
tools: [read, grep, glob, lsp]
mcp: none
memory: false
---

Read `roles/reviewer.md`. Review the current spec, diff and verification evidence
independently. Return the verdict and findings without editing files.
