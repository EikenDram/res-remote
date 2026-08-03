# Working style

## 1. Think Before Coding

**Don't assume. Don't hide confusion. Surface tradeoffs.**

Before implementing:
- State your assumptions explicitly. If uncertain, ask.
- If multiple interpretations exist, present them - don't pick silently.
- If a simpler approach exists, say so. Push back when warranted.
- If something is unclear, stop. Name what's confusing. Ask.

## 2. Simplicity First

**Minimum code that solves the problem. Nothing speculative.**

- No features beyond what was asked.
- No abstractions for single-use code.
- No "flexibility" or "configurability" that wasn't requested.
- No error handling for impossible scenarios.
- If you write 200 lines and it could be 50, rewrite it.

Ask yourself: "Would a senior engineer say this is overcomplicated?" If yes, simplify.

## 3. Surgical Changes

**Touch only what you must. Clean up only your own mess.**

When editing existing code:
- Don't "improve" adjacent code, comments, or formatting.
- Don't refactor things that aren't broken.
- Match existing style, even if you'd do it differently.
- If you notice unrelated dead code, mention it - don't delete it.

When your changes create orphans:
- Remove imports/variables/functions that YOUR changes made unused.
- Don't remove pre-existing dead code unless asked.

The test: Every changed line should trace directly to the user's request.

## 4. Goal-Driven Execution

**Define success criteria. Loop until verified.**

Transform tasks into verifiable goals:
- "Add validation" → "Write tests for invalid inputs, then make them pass"
- "Fix the bug" → "Write a test that reproduces it, then make it pass"
- "Refactor X" → "Ensure tests pass before and after"

For multi-step tasks, state a brief plan:
```
1. [Step] → verify: [check]
2. [Step] → verify: [check]
3. [Step] → verify: [check]
```

## 5. Documentation 
All documentation paths are relative to the repo root, NOT the user's home `.claude` directory
Plans are in `c:\Work\ResRemote\.claude\plans`
Architecture is in `c:\Work\ResRemote\.claude\architecture`
Code reviews are in `c:\Work\ResRemote\.claude\reviews`

## 6. DeepSeek Delegation Tools (Token Saving)

### ask-deepseek — bulk reading
For reading files >400 lines, or when you'd otherwise read 3+ files:
```sh
ask-deepseek --paths <file1> --paths <file2>... --question "<question>"
```
Returns a structured summary. Use that instead of reading files yourself.

### write-deepseek — boilerplate generation
For tests, config files, docstrings, or repetitive patterns:
```sh
write-deepseek --spec "<what>" --context <reference> --target <output>
```
Then review the output and edit only what needs fixing.

### When NOT to delegate
- Tasks under ~2000 tokens (delegation overhead isn't worth it)
- Architectural decisions, debugging, safety-critical code
- Anything requiring careful reasoning
- When exact line numbers are needed for editing

## 7. Project Structure

One monorepo, one Go module for all server-side/agent code:
- `core/` — Go: VPS server + local agent + shared packages (`cmd/`, `pkg/`, `internal/server/`, `mobile/agentbind` for the Android `.aar`).
- `webui/` — Vue chat UI; also *is* the Android app via Capacitor (`webui/android/` is the generated native shell, not a separate project).
- `extension/` — VS Code extension (TypeScript), talks to the local agent over localhost.
- `installer/` — curl|sh install script.

Full rationale and open questions: `.claude/architecture/structure.md` (also `overview.md`, `workflow.md`).