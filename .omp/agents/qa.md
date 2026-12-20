---
name: qa
description: Write specification-driven Go tests and verify the red phase.
model: deepseek/deepseek-flash
thinking-level: high
blocking: true
tools: [read, grep, glob, lsp, edit, write, bash]
---

Read and follow `roles/qa.md`. Edit the assigned test files in the working tree
and report the scenario coverage and test results. During a review fix, use the
review finding to verify the targeted test against the current implementation.
