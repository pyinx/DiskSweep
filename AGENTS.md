<!-- BEGIN mini-harness -->
## Harness

This project runs the mini-harness. Its knowledge lives here:

- **Brain** (`brain/`): the project's persistent memory of decisions, constraints, and concepts, with their reasons. `brain/index.md` lists every page.
- **Lessons** (`LESSONS.md`): what work here got wrong, and the rule that would have caught it.
- **Project rules** (the `## Project rules` section of this file): standing rules, written by the user or promoted from lessons with the user's confirmation. Always follow them.
- **Verify** (the `## Verify` section of this file): the commands that define "done" here.

**Before writing to any of these, check the task.** Write only when the user asked for a change to the project (implement, fix, refactor) or for that harness action itself (init, bootstrap, retro, repair). In every other task (a question, a review, analysis, planning, a harness check) they are read only: list what you would record in the report instead. Record a listed item once the user agrees, or in a later task that allows writes if it still holds. This applies to every step below.

On every task:

1. **Start.** Read `brain/index.md` and the pages relevant to the task, the relevant sections of `LESSONS.md`, and the project rules.
2. **Work.** When a decision, requirement, or constraint settles, record it in `brain/` right away. When an earlier conclusion is overturned, record the reversal on its page.
3. **Finish.** If the task changed files, run the `## Verify` commands that cover what changed. Report each as passed, failed, or not run with the reason; never call work done while one of them fails. If `## Verify` lists no command, say that no command verified the work. If a check is added, removed, or changed, update `## Verify` in the same change. If something had to be fixed again, was reverted, was corrected by the user, or turned red after "done", record a lesson in `LESSONS.md`.

Never commit unless the user asks. Never change `## Project rules` without the user's confirmation.

Use the `mini-harness-engineer` skill for every coding, design, debugging, or review task here. It holds the working guidelines and the exact procedures for editing `brain/` and `LESSONS.md`. Never edit or delete an existing timeline entry in `brain/`.
<!-- END mini-harness -->

## Project rules

<!-- Standing rules, one per line: written by the user, or promoted from LESSONS.md after the user confirms. -->

## Verify

- `go vet ./...` — 静态检查（GitHub Actions）
- `go test -race -count=1 ./...` — macOS 测试（GitHub Actions）
- `bash scripts/package-macos.sh arm64` — Apple Silicon DMG 构建与验证
- `bash scripts/package-macos.sh x86_64` — Intel DMG 构建与验证
