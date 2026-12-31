<!-- reviewed-through: none (2026-12-29) -->
# Lessons

What work on this project got wrong, and the rule that would have caught it.
Read the relevant section before changing code. Each lesson is a rule, then
the evidence, then the check. "Seen" counts the separate days it was found.
A lesson seen on 3 or more days is proposed as a project rule. Once the
user confirms it, it goes into AGENTS.md and moves to the last section
with its evidence.

## Reading the request

## Fix the class, not the sample

**Every Objective-C autorelease pool in purego code must pin its goroutine to one OS thread with `runtime.LockOSThread()`.**
- Session on 2026-12-29, user report: `./bin/diskclean` crashed with `SIGSEGV` → `fatal error: semasleep on Darwin signal stack` because `withAutoreleasePool` lacked `runtime.LockOSThread()` and Go migrated goroutines between OS threads between pool push and pop (`AutoreleasePoolPage::pop` fault at `0x10`).
- Check: grep `internal/macos/` for `autoreleasePool` or `NSAutoreleasePool` and verify `runtime.LockOSThread()` + `defer runtime.UnlockOSThread()` guard every pool, and run `go test -race -run TestConcurrentObjCAutoreleasePoolStability ./internal/macos`.
- Seen 1× (2026-12-29).

**Never write to a MyGo `Signal` synchronously inside a component render body; defer first-mount loads via `uiCtx.Post(...)`.**
- Session on 2026-12-29, user report: switching to Space Analyzer printed `mygo: analyze_view.go:58..63 writes a signal while a component's body... runs` because `if !st.started` called `st.openDir` (and `uninstall_view.go` called `st.refreshApps`) synchronously during render.
- Check: grep `internal/ui/` for `if !st.started` and confirm initial fetches are wrapped in `uiCtx.Post(...)`, and assert zero `"writes a signal"` warnings in `TestAppUINavigationAndCleanFlow`.
- Seen 1× (2026-12-29).

## Verification

**Start and exercise the built desktop binary and real non-mocked engines before calling a build done.**
- Session on 2026-12-29, user report: `go test ./...` passed with mocked process detectors while `./bin/diskclean` crashed on startup and real `Cleaner.Scan()` hung on unbounded directory walks (`~/.cache/uv`, `~/.npm/_cacache`).
- Check: run `go build -o bin/diskclean ./cmd/diskclean`, launch `./bin/diskclean` to confirm window creation with zero stderr errors, and verify real local `Cleaner.Scan()` finishes within budget without hanging.
- Seen 1× (2026-12-29).

## Changes and merging

## Promoted to project rules
