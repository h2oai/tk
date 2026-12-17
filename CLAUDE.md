# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

`tk` is a minimal ticket tracker implemented in Go, built around one idea: tickets form an ordered tree, and `tk ready` returns the highest leaf. Tickets are stored as markdown files with YAML frontmatter in the `.tickets/` directory. The full specification is in `docs/spec.md`.

## Build and Development Commands

```bash
make build        # go build -o tk
make test         # go test -race ./...
make check        # fmt, vet, test
go run main.go [command]   # run without building
```

### Common operations
```bash
./tk new "Title" [--type T] [-e E] [--under P] [--at N]   # Create a ticket (prints id)
./tk ls [--watch] [--all] [--archived] [id]       # Outline of the tree with positions
./tk show [-p] [partial-id]             # Show ticket details (default: the ready ticket; -p renders with glamour)
./tk ready [-p] [epic]                  # Highest ready leaf (exit 0/1/2, 3 on error; -p renders it like show -p)
./tk type <id> <task|bug|feature|chore>  # set type
./tk effort <id> <easy|normal|hard>      # set expected effort
./tk start <id> / close <id> [--force] / reopen <id>
./tk mv <id> --under P --at N           # also --before/--after/--root; up/down/top/bottom
./tk dep <id> <blocker> / undep ...     # blocked-by management
./tk rm <id> [--force]
./tk archive <id> [--force] [-n]        # mark closed subtree archived: true (stays in place)
./tk archive --all [-n]                 # archive every fully closed subtree
./tk unarchive <id> [-n]                # clear the flag on subtree + archived ancestors
./tk fsck                               # integrity check
./tk tui                                # interactive reorder + read-only detail view (enter/esc) + $EDITOR (e)
./tk serve [--addr 127.0.0.1:7777]      # read-only web view: outline at /, tickets at /t/<id>
```

## Architecture

### Core Concepts

**On-disk layout**: `.tickets/ROOT.md` holds the ordered root ids (`roots:` block list in frontmatter). Each ticket is `.tickets/<id>.md` with frontmatter `id`, `status` (`open|in_progress|closed`), `type` (`task|bug|feature|chore`, always written; missing reads as `task`; pure metadata, no effect on ready/status/order/deps), `effort` (`easy|normal|hard`, always written; missing reads as `normal`; pure metadata like `type`, meant for routing work to an agent), `archived` (optional, written only when `true`), `blocked-by` (list of ids, written inline `[a, b]`), `children` (ordered list of ids, written as a block list `  - id`; `roots` too, so checked-in `.tickets` merge line by line; inline lists still parse) and `created`, followed by a markdown body (`# Title`, text, timestamped notes). The hierarchy is stored **only** in `children` lists and `ROOT.md`; a child does not store its parent, it is derived by scanning.

**Order**: siblings are ordered by position in the parent's `children` list (roots by `ROOT.md`). Global order is DFS preorder over the roots. A leaf is a ticket with no children; an epic is any ticket that has children (not a type).

**ID Generation**: `internal/store/id.go` generates short pronounceable ids (a CVCVC, VCVCV or CVCCV stem plus a trailing digit, e.g. `fanir7`, `igoro8` or `banto3`; the first consonant of the CVCCV cluster is one of l, m, n, r, s) using crypto/rand. No directory-derived prefix.

**Partial ID Matching**: users pass full or partial ids; `Tree.Resolve()` tries an exact match, then substring match, and errors on zero or multiple matches. Positions like `1.2` are display only and are never accepted as arguments.

**Ready semantics** (`internal/tree/ready.go`): if any leaf is `in_progress`, take the first in DFS order; otherwise the first non-closed leaf in DFS order (a non-leaf whose descendants are all closed counts as a leaf). `ready <epic>` scopes to a subtree. A ticket is blocked if it or any ancestor has an unclosed `blocked-by` entry; if the top leaf is blocked, `ready` stops and prints the blocker. Exit codes: `0` printed `<id> <position> [<type>/<effort>] <title>`, `1` nothing left to do, `2` top leaf blocked (`blocked: ...` on stdout). Any other error exits `3` (`cmd.ExitGeneric`), so 1 never means failure for `ready`; `fsck` exits `1` when it finds problems (`cmd.ExitFsck`).

**Status rules** (`internal/tree/status.go`): leaves hold real status. `start` fails on a non-leaf with unclosed descendants. `close` on a non-leaf fails while any descendant is unclosed; `--force` closes all descendants. Adding a child under a `closed` or `in_progress` ticket resets that parent to `open`; start/reopen/add/move of unclosed work also resets closed and `in_progress` ancestors (`fsck` flags an `in_progress` or `closed` ticket with unclosed descendants). Mutations (`Tree.apply`) refuse with `ErrCorrupt` while any ticket or `ROOT.md` failed to load; ticket frontmatter is parsed strictly, so unknown keys make the ticket unreadable instead of being dropped on save. `undep` fails unless the blocker is currently listed (an exact dangling id is allowed). `rm` refuses if the ticket has children or is anyone's blocker; `--force` deletes the subtree and detaches deps.

**Archival** (`internal/tree/archive.go`): `archive` sets `archived: true` on every ticket of a closed subtree (`--force` closes first); files and `children`/`ROOT.md` entries stay put, and deps to live tickets are fine. Invariants (`fsck`, kind `archived`): archived implies closed, and an archived ticket's descendants are all archived. `archive --all` (`Tree.ArchiveClosed`) flags every all-closed subtree; `unarchive` (`Tree.Unarchive`) clears the subtree plus archived ancestors; `-n` writes nothing. Archived tickets resolve like any other but get no position (`reindex` stores a nil `pos`, `Position` prints `-`), so `Place.Index` and `up/down/top/bottom` count only shown siblings (`Tree.shown`) and refuse an archived ticket (`ErrArchived`). `start`/`reopen` refuse archived tickets; `Add`/`Move` refuse putting a non-archived ticket under an archived parent. `ls` hides them unless `--archived` (implies `--all`, marker `[a]`), the TUI always hides them.

**Dependencies** (`internal/tree/dep.go`): rejected when they form a cycle (counting `blocked-by` edges and parent links), or link a ticket with its own ancestor or descendant. `mv` re-checks these. Tickets above an unclosed blocker are not errors: `internal/tree/order.go` (`Misorders`, `MisordersSince`) feeds stderr warnings from `dep`/`mv`/`up`/`down`/`top`/`bottom` and `warn:` lines in `fsck` (which keeps exit 0 for them).

### Package Structure

**`main.go`**: calls `cmd.Execute()`.

**`cmd/`**: thin Cobra commands, one file per concern; each registers itself via `register()` in `init()`.
- `root.go`: root command, `--dir` flag, exit-code handling (`ExitError`)
- `helpers.go`: `App` helpers (`LoadTree`, `LoadResolved`), status markers
- `new.go`, `ls.go`, `show.go`, `edit.go`, `note.go`: create, view, edit, annotate
- `status.go`: `start`, `close`, `reopen`
- `type.go`: `type` (calls `Tree.SetType`)
- `effort.go`: `effort` (calls `Tree.SetEffort`)
- `ready.go`: `ready` with exit codes 0/1/2 (generic errors exit 3)
- `move.go`: `mv`, `up`, `down`, `top`, `bottom`
- `dep.go`: `dep`, `undep`
- `rm.go`, fsck command
- `archive.go`: `archive`, `unarchive`
- `tui.go`: `tui` (loads the tree and starts `internal/tui`)
- `serve.go`: `serve` (listens and serves `internal/web`, wrapped in `web.LocalOnly` on a loopback address)
- `textinput.go`: free-form text contract (inline, `-` for stdin, `-F` file)

**`internal/store/`**: file persistence only.
- `ticket.go`: `Ticket` struct and `Status` enum
- `parser.go`: markdown + frontmatter read/write
- `store.go`: load/save/delete tickets and `ROOT.md`, atomic writes (temp file then rename), id listing
- `id.go`: id generation

**`internal/tree/`**: domain logic over an in-memory `Tree` loaded from the store.
- `tree.go`: ordering, positions, ancestors/descendants, id resolution, `apply`/`commit`
- `ready.go`: ready selection and block description
- `status.go`: start/close/reopen rules
- `mutate.go`: add, move, up/down/top/bottom, indent/outdent, remove
- `dep.go`: dependency validation, add/remove, and `Blocks` (reverse lookup)
- `archive.go`: archive/unarchive (set the `archived` flag on subtrees)
- `fsck.go`: integrity checks (orphans, ticket in two parents, dangling ids, cycles, dep rule violations, archived invariants)

**`internal/render/`**: `Markdown` builds a ticket's markdown document and `Render` renders it with glamour; shared by `tk show --pretty`, `tk ready --pretty` (`glamour.WithAutoStyle()`, glamour's default wrap) and the TUI detail view. `Linkify` (`link.go`) turns whole-word ids into markdown links, skipping code, links, URLs and HTML; the web view uses it with `/t/<id>` targets, and `Mentions` collects the ids it would link, for the web view's "Mentioned by" section. `TerminalStyle` picks dark or light from the terminal background; the TUI calls it once in `Run`, before Bubble Tea reads input.

**`internal/edit/`**: `$EDITOR` round trip shared by `tk edit` and the TUI. `Start` reads the ticket's raw file (`Tree.Raw`) under a shared lock into a temp file; `Finish` validates it, writes nothing if it is byte-identical (`unchanged`), refuses if the file changed on disk meanwhile, and saves via `Tree.Replace` under an exclusive lock. `Replace` refuses any change to `status`, `archived`, `children` or `blocked-by` (pointing at `start/close/reopen`, `archive/unarchive`, `mv`, `dep/undep`), so edits never bypass the tree rules; title, body, type, effort and `created` are free.

**`internal/tui/`**: Bubble Tea reorder UI. Holds no ordering rules: every key calls a `Tree` method (Up/Down/Top/Bottom/Indent/Outdent/Move) and the view is rebuilt from the tree. `enter` opens a read-only detail view (`J`/`K` or `→`/`←` step to the next/previous ticket in list order; `detail.go`: `internal/render`'s document wrapped to the window width, reloaded from disk under a shared lock on open); `esc`/`q` return to the list. `e` (list or detail view, `edit.go`) is the only way it changes ticket contents: it hands the file to `$EDITOR` through `internal/edit`, the same code as `tk edit`, via `tea.ExecProcess` (tests swap the unexported `Model.exec`). There are no create, delete, status, type, archive or dep keys; archived tickets are never listed. Tests drive `Model.Update` in-process.

**`internal/web/`**: `tk serve`'s read-only `net/http` handler. `/` is the outline (`tree.Filter`, the same rule as `ls`, from `?all`/`?archived`) with the ready line; `/t/{id}` resolves partial ids (redirect); `page.html` lays out the metadata (status dot, type/effort badges), `Parent` and `Children` sections, the body under `Description`, then `Blocked by`, `Blocks` (`Tree.Blocks`) and `Mentioned by` (`render.Mentions`) sections, each an h2 over the outline's `row` template, omitted when empty, and only the body goes `render.Linkify` → goldmark (GFM, raw HTML dropped) (embedded template and CSS, no JavaScript; a CSP forbids scripts). Each request takes the shared lock only while it loads a fresh tree; nothing is cached. `LocalOnly` refuses non-loopback `Host` headers. Tests use `httptest`.

### Key Design Patterns

**Locking**: `internal/store/lock.go` provides `Store.Lock(exclusive)`, an advisory `flock` on `.tickets/.lock` (unix; no-op on Windows) that waits 5s. `cmd/helpers.go` `lockCommand` wraps every command's `RunE` so the lock spans load to save: exclusive by default, shared for commands annotated `lockShared` (`ls`, `show`, `ready`, `fsck`), none for `lockNone` (`edit`, `tui` and `serve` lock themselves). The TUI takes the lock per reorder and calls `Tree.Reload()` first so it never writes from a stale tree. New commands are exclusive by default.

**Atomic updates**: mutating `Tree` methods run via `apply()`, which changes the in-memory state, persists only dirty tickets and `ROOT.md` through the store (each write is temp file + rename), and reloads from disk on any failure to roll back.

**Thin commands**: `cmd/` only parses flags, resolves ids and prints; all rules live in `internal/tree`.

**Testing**: unit tests in `internal/store` and `internal/tree`; `cmd/*_test.go` run commands in-process; `integration_test.go` at the repo root builds the binary and runs an end-to-end scenario.

## Implementation Notes

- `AGENT_INSTRUCTIONS.md` is the guide agents read to use `tk`. When a command, flag or output format is added, changed or removed, update it alongside `docs/spec.md` and `README.md`.

- Go modules (`go 1.26.0` in `go.mod`)
- Dependencies: `spf13/cobra` (CLI), `gopkg.in/yaml.v3` (YAML), `yuin/goldmark` (web view markdown)
- Tickets directory defaults to `.tickets`, override with `--dir`
- Errors use `fmt.Errorf()` with `%w`
