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
* `roles/analyst.md` — Principal Go Systems Analyst (`GPT-6.2-Sol`, `xhigh` reasoning).
* `roles/contract.md` — Go Contract & Type Scaffolding Sub-Agent (`GPT-6.2-Sol`, `medium` reasoning).
* `roles/qa.md` — Automated Go QA Sub-Agent (`GPT-6.2-Sol`, `medium` reasoning).
* `roles/dev.md` — Go Software Implementation Sub-Agent (`GPT-6.2-Sol`, `medium` reasoning).

---

## Code Flow (Strict Multi-Agent TDD Pipeline)

All changes MUST follow this sequential pipeline. Never skip stages or combine isolated roles into one context.

### 1. Specification (`Analyst` — `GPT-6.2-Sol xhigh`)
* **Role Prompt:** `roles/analyst.md`
* **Actions:**
  1. Add or edit `specs/<feature_name>.md` corresponding to the user's requirements, and update the index in `specs/README.md`.
  2. Surface clarifying questions to the user if critical business/TUI behavior is ambiguous.
  3. **Constraint:** Do NOT create or modify any `.go` code or `*_test.go` files.

### 2. Contract Scaffolding (`Contract` — `GPT-6.2-Sol medium`)
* **Role Prompt:** `roles/contract.md`
* **Input:** `specs/<feature_name>.md` (Read-Only).
* **Actions:**
  1. Materialize Section 2 of the spec into compiling Go types, structs, sentinel errors, DI interfaces (e.g., book parsers, view/storage ports), and `panic("not implemented")` entry-point stubs.
  2. **Gate:** Run `go build ./...` to confirm clean compilation before proceeding.

### 3. Red-Phase Tests (`QA` — `GPT-6.2-Sol medium`)
* **Role Prompt:** `roles/qa.md`
* **Input:** `specs/<feature_name>.md` (Read-Only) + contract files.
* **Actions:**
  1. Add, replace, or delete `*_test.go` unit tests corresponding 1:1 to the `TC-XX` scenarios and invariants in `specs/<feature_name>.md`.
  2. Mock external dependencies (file I/O, parsers, `gocui` abstractions) strictly inside `*_test.go` using manual interface stubs.
  3. **Constraint:** Do NOT create or edit non-test `.go` files or modify `specs/`.
  4. **Gate:** Run `go test ./...` — tests must compile cleanly and fail on `"not implemented"` (Red-Phase).

### 4. Green-Phase Implementation (`Dev` — `GPT-6.2-Sol medium`)
* **Role Prompt:** `roles/dev.md`
* **Input:** `specs/<feature_name>.md` (Read-Only) + contract files. *(Do NOT pass `*_test.go` contents into the initial Dev prompt to enforce strict TDD isolation).*
* **Actions:**
  1. Implement the business/TUI logic in the stubbed `.go` files following Section 3 of the spec line-by-line until all tests pass.
  2. **Constraint:** Do NOT modify `specs/`, contract/interface signatures, or `*_test.go` files.
  3. **Gate:** Run `go test -v -race ./...` until green.

### 5. Self-Healing Loop (On Test Failure)
* If `go test -v -race ./...` fails after Stage 4, re-invoke the **Dev Sub-Agent** (`roles/dev.md`, `medium`) with `specs/<feature_name>.md`, the implementation file(s), and the exact test failure output (up to **3 attempts**). Never alter `specs/` or `*_test.go` to force a pass.

---

## File Permissions Matrix

| Path / Pattern | Analyst (`xhigh`) | Contract (`medium`) | QA (`medium`) | Dev (`medium`) |
| :--- | :---: | :---: | :---: | :---: |
| `roles/*.md` | Read-Only | Read-Only | Read-Only | Read-Only |
| `specs/*.md` | **Write** | Read-Only | Read-Only | Read-Only |
| Contracts / Interfaces / Errors | Forbidden | **Write** | Read-Only | Read-Only |
| Implementation `.go` files | Forbidden | **Write (Stubs)** | Forbidden | **Write (Impl)** |
| `*_test.go` | Forbidden | Forbidden | **Write** | Forbidden (Initial) |

## Final Verification
Before finishing any task, run:
```bash
gofmt -l .
go vet ./...
go test -v -race ./...
```

