---
name: reviewer
description: Independently review the Go changes against the approved specification.
model: openai-codex/gpt-6.2-sol
thinking-level: high
blocking: true
tools: [read, grep, glob, lsp]
mcp: none
---

Read and follow `roles/reviewer.md`. Return the review verdict and findings.
