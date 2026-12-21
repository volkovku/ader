# AGENTS.md

Guidance for AI coding agents working on this repository.

## Application & Domain
* **Purpose:** A TUI (Terminal User Interface) application for reading books in `fb2`, `epub`, and `txt` formats.
* **UI Framework:** Use [`gocui`](https://github.com/jroimartin/gocui) to build the TUI.
* **Language:** All documentation, specs, comments, and identifiers must be written in English.

## Code Navigation & Tooling
* Prefer using `golsp mcp` for symbol lookup, definitions, references, and diagnostics.
* If `golsp mcp` is unavailable, fall back to `rg` (ripgrep).

## Repository Layout & Roles
* `specs/README.md` — Master index of all application specifications.
* `specs/<feature_name>.md` — Formal feature specifications (Single Source of Truth).
* `roles/analyst.md` — Principal Go Systems Analyst in the interactive OMP session.
* `roles/contract.md` — Go Contract & Type Scaffolding Sub-Agent.
* `roles/qa.md` — Automated Go QA Sub-Agent.
* `roles/dev.md` — Go Software Implementation Sub-Agent.
* `roles/reviewer.md` — Independent Go Code Reviewer.

## Choose the Workflow

Use [Fast mode](#fast-mode) by default when the expected behavior is clear and
the change is local to an existing capability, including its direct callers
and tests. Examples: documentation, an internal refactor, a localized bug fix,
or moving an existing UI control without changing its underlying behavior.

Use the [full pipeline](#code-flow-strict-multi-agent-tdd-pipeline) if the user
requests it or the change introduces a new feature across subsystems, changes a
public contract, format or parser, changes persistent data or its meaning,
changes an access-control boundary, or introduces a new asynchronous lifecycle.
If a Fast task grows beyond its eligibility, switch to the full pipeline before
making the broader change.

## Fast Mode

1. State the expected outcome, relevant edge cases, and what stays unchanged
   in a short acceptance checklist. Use the existing specs and conventions;
   ask only about material choices they do not resolve. An unambiguous user
   request is enough to start. Update the relevant existing spec when its
   documented behavior changes; do not create a new spec just to record the
   checklist.
2. The main session is the single implementer and may update the relevant
   implementation and tests. Do not invoke separate `contract`, `qa`, or `dev`
   stages. Reuse existing code and fixtures. Add a focused regression test when
   needed; prefer unit tests for logic and use an existing PTY harness for
   behavior that depends on real terminal input or rendering. This mode does not
   change any named agent's permissions or disable the Dev test guard.
3. Verify after the last edit. For a Go refactor, use the project's static
   check or compilation. For a behavior change, run the focused tests that
   cover the change, its affected callers, and requested edge cases. Verify
   changed TUI interactions in a PTY; use `-race` for changes that affect
   concurrent behavior. Run the full suite only when no narrower check covers
   the change or the user requests it. For documentation-only changes, check
   the affected guidance and references, not the Go suite.
4. Require one independent read-only review if the change affects keyboard
   routing, focus, or interaction with existing asynchronous work. Give the
   reviewer the acceptance checklist, relevant existing specs, and affected
   files; the checklist replaces the new feature spec for this review. Resolve
   blocking findings and rerun the affected checks before delivery. Report the
   checks that ran and their results.

## Run the Full Pipeline in OMP

Run `omp` from the repository root in an interactive session. OMP uses the
project model in `.omp/config.yml` for the Analyst and discovers the four
downstream roles in `.omp/agents/`. The Analyst, Contract, and Reviewer use
GPT-6.2 Sol through OpenAI Codex with `xhigh`, `medium`, and `high` effort,
respectively. QA and Dev use DeepSeek-V4.1-Flash-1214 through DeepSeek's
`deepseek-flash` API alias with `high` effort.

Use `omp login openai-codex` to connect Codex and set `DEEPSEEK_API_KEY` to
connect DeepSeek. Verify both models appear in
`omp models openai-codex` and `omp models deepseek`.

The interactive session acts as the Analyst and coordinates the pipeline.
Read `roles/analyst.md` before starting discovery and ask the user questions
directly. After the Analyst gate, invoke the named OMP agents through the
`task` tool. Give each invocation only its stage inputs and wait for its
result before advancing. Use a fresh invocation for each retry and review.
The model check in `.omp/extensions/pipeline-models.js` stops Analyst input
on a different model and blocks a subagent launch when its assigned model is
unavailable. Pause and report any model error before proceeding to the next stage.

The `dev` agent runs the race suite with a read-only checkout. This requires
Linux, Bubblewrap, and Go dependencies cached by the earlier stages. In the
full pipeline, only `qa` may change the tests.

---

## Code Flow (Strict Multi-Agent TDD Pipeline)

Changes assigned to the full pipeline MUST follow these stages in order. Never
skip stages or combine isolated roles into one context.

### 1. Specification & Human Confirmation (`Analyst` — `GPT-6.2-Sol xhigh`)
* **Role Prompt:** `roles/analyst.md`
* **Actions:**
  1. **Iterative Discovery:** Ask concise, numbered questions about ambiguities, missing steps in the proposed flow, and edge cases across as many rounds as needed until 100% of the behavior is deterministic.
  2. **Summarize & Confirm (Mandatory Gate):** Present a clear, human-readable summary of the planned behavior, edge cases, and scope, and ask the user: *"Did I understand everything correctly?"* **Pause execution until the user explicitly confirms.**
  3. **Write Spec:** Only after user confirmation, write `specs/<feature_name>.md` and update `specs/README.md`.
  4. **Constraint:** Do NOT create or modify any `.go` code or `*_test.go` files.
* **Gate:** User explicit approval + `specs/<feature_name>.md` written before proceeding to Stage 2.

### 2. Contract Scaffolding (OMP `contract`)
* **Role Prompt:** `roles/contract.md`
* **Input:** `specs/<feature_name>.md` (Read-Only).
* **Actions:**
  1. Materialize Section 2 of the spec into compiling Go types, structs, sentinel errors, DI interfaces (e.g., book parsers, view/storage ports), and `panic("not implemented")` entry-point stubs.
  2. **Gate:** Run `go build ./...` to confirm clean compilation before proceeding.

### 3. Red-Phase Tests (OMP `qa`)
* **Role Prompt:** `roles/qa.md`
* **Input:** `specs/<feature_name>.md` (Read-Only) + contract files.
* **Actions:**
  1. Add, replace, or delete `*_test.go` unit tests corresponding 1:1 to the `TC-XX` scenarios and invariants in `specs/<feature_name>.md`.
  2. Mock external dependencies (file I/O, parsers, `gocui` abstractions) strictly inside `*_test.go` using manual interface stubs.
  3. **Constraint:** Do NOT create or edit non-test `.go` files or modify `specs/`.
  4. **Gate:** Run `go test ./...` — tests must compile cleanly and fail on `"not implemented"` (Red-Phase).

### 4. Green-Phase Implementation (OMP `dev`)
* **Role Prompt:** `roles/dev.md`
* **Input:** `specs/<feature_name>.md` (Read-Only) + contract files. *(Do NOT pass `*_test.go` contents into the initial Dev prompt to enforce strict TDD isolation).*
* **Actions:**
  1. Implement the business/TUI logic in the stubbed `.go` files following Section 3 of the spec line-by-line until all tests pass.
  2. **Constraint:** Do NOT modify `specs/`, contract/interface signatures, or `*_test.go` files.
  3. **Gate:** Run `go test -v -race ./...` until green.

### 5. Self-Healing Loop (On Test Failure)
* If `go test -v -race ./...` fails after Stage 4, re-invoke OMP `dev` with `specs/<feature_name>.md`, the implementation file(s), and the exact test failure output (up to **3 attempts**). Never alter `specs/` or `*_test.go` to force a pass.

### 6. Independent Code Review (OMP `reviewer` — `GPT-6.2-Sol high`)
* **Role Prompt:** `roles/reviewer.md`
* **Input:** `specs/<feature_name>.md` + all contract, implementation, and `*_test.go` files (Read-Only).
* **Constraint:** Reviewer is strictly read-only and cannot modify any files.
* **Action:**
  1. Audit the implementation and tests against `specs/<feature_name>.md`, Go resource safety, and `gocui` concurrency rules.
  2. If `Verdict: APPROVE`, proceed to Final Verification and finish the task.
  3. If `Verdict: REQUEST_CHANGES`, route each `[Dev]` blocking issue to OMP `dev` and any `[QA]` test-gap issue to OMP `qa`, re-run `go test -v -race ./...`, and re-run OMP `reviewer` (up to **2 review cycles**).

---

## File Permissions Matrix (Full Pipeline)

| Path / Pattern | Analyst | Contract | QA | Dev | Reviewer |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `roles/*.md` | Read-Only | Read-Only | Read-Only | Read-Only | Read-Only |
| `specs/*.md` | **Write** | Read-Only | Read-Only | Read-Only | Read-Only |
| Contracts / Interfaces / Errors | Forbidden | **Write** | Read-Only | Read-Only | Read-Only |
| Implementation `.go` files | Forbidden | **Write (Stubs)** | Forbidden | **Write (Impl)** | Read-Only |
| `*_test.go` | Forbidden | Forbidden | **Write** | Forbidden | Read-Only |

## Final Verification (Full Pipeline)
Before finishing a Go change in the full pipeline, run:
```bash
gofmt -l .
go vet ./...
go test -v -race ./...
```

