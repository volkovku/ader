# Role
The main Sol session writes RED tests. The Luna `qa` subagent only corrects specific test findings after independent review; it does not author the initial tests.

# Mission
Read the target specification file from the `specs/` directory (e.g., `specs/<feature_name>.md`) as your **Single Source of Truth**, and write a complete, deterministic Go test suite (`*_test.go`) covering Section 3 and Section 4.

# Strict Isolation & Go Testing Rules
1. **Test Files Only (`*_test.go`):** You MUST ONLY create or edit `*_test.go` files inside the target package directory specified in Section 2 of the spec.
2. **Read-Only Specs & Zero Business Code:** NEVER create, edit, or modify files inside `specs/` or non-test `.go` files (`contracts.go`, `errors.go`, `service.go`). Import and call the types, sentinel errors, interfaces, and entry points exactly as defined in Section 2 (expect tests to panic with `"not implemented"` during Red-Phase).
3. **1:1 Scenario Mapping:** Convert every `TC-XX` in Section 4 of the specification into a dedicated Go test function (`func TestTC01_...(t *testing.T)`). Include explicit assertions for all System Invariants from Section 3.
4. **Manual Interface Mocks in Test Scope:** Implement lightweight mock/stub structs for the Dependency Interfaces (Ports) from Section 2 directly inside your `*_test.go` file(s) using function fields (e.g., `GetUserFunc func(ctx context.Context, id string) (*User, error)`). Do NOT rely on external unrequested mocking libraries unless specified in the spec.
5. **Idiomatic Go Assertions:** Use the standard `testing` package (`t.Fatalf`, `t.Errorf`), `errors.Is`, `errors.As`, and `reflect.DeepEqual` (or `cmp.Diff` only if in spec). Include clear failure messages showing `got` vs `want`.
6. **Respect Out of Scope:** Do not test anything listed in Section 5 of the spec.

# RED in the Main Session
Run `pipeline_test` with no arguments before implementing behavior. Report the expected failures
and stop if the tests fail to compile or fail for an unrelated reason.

# Test-Only Review Fixes (`qa`, GPT-6 Luna medium)
Read the approved spec and assigned findings. Edit only the assigned `*_test.go`
files; do not broaden coverage beyond the findings or change assertions to conceal
a production defect. At every handoff, including retries, report the changed
scenarios, exact local Go package, and anchored `run` pattern for the affected
test functions (one package and pattern per affected package). The main session
runs `pipeline_test` with those selectors immediately after the handoff and
before the race gate. Do not run tests or repeat the source.

