---
name: qa
description: Fix a specific test finding from Go review.
model: openai-codex/gpt-6-luna
thinking-level: medium
blocking: true
tools: [read, grep, glob, lsp, edit, write]
mcp: none
---

Follow the review-fix instructions in `roles/qa.md`. Edit only the assigned
`*_test.go` files. Include the changed scenarios, exact Go package, and anchored
test name pattern in every handoff so the main session can run the focused
`pipeline_test` before GREEN. Report implementation defects instead of weakening
a test. Do not claim to have run a test.
