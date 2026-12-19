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

## Run the Pipeline in OMP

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
Linux, Bubblewrap, and Go dependencies cached by the earlier stages. Only
`qa` may change the tests.

---

## Code Flow (Strict Multi-Agent TDD Pipeline)

All changes MUST follow this sequential pipeline. Never skip stages or combine isolated roles into one context.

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

## File Permissions Matrix

| Path / Pattern | Analyst | Contract | QA | Dev | Reviewer |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `roles/*.md` | Read-Only | Read-Only | Read-Only | Read-Only | Read-Only |
| `specs/*.md` | **Write** | Read-Only | Read-Only | Read-Only | Read-Only |
| Contracts / Interfaces / Errors | Forbidden | **Write** | Read-Only | Read-Only | Read-Only |
| Implementation `.go` files | Forbidden | **Write (Stubs)** | Forbidden | **Write (Impl)** | Read-Only |
| `*_test.go` | Forbidden | Forbidden | **Write** | Forbidden (Initial) | Read-Only |

## Final Verification
Before finishing any task, run:
```bash
gofmt -l .
go vet ./...
go test -v -race ./...
```

