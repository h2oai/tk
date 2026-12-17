# tk v2 specification

A minimal ticket tracker built around one idea: **tickets form an ordered tree, and `tk ready` returns the highest leaf.** All the user does is create a hierarchy and reorder it.

## Concepts

- **Ticket**: a unit of work with a title, body, status, type, effort and optional blockers. The type (`task|bug|feature|chore`, default `task`) and effort (`easy|normal|hard`, default `normal`, how hard the work is expected to be, e.g. for choosing an agent's model) are pure metadata: they never affect `ready`, status rules, ordering or deps. `epic` is not a type.
- **Tree**: every ticket has at most one parent. Tickets with no parent are *roots*. Roots are ordered, and each ticket's children are ordered.
- **Epic**: not a type. A ticket is an epic if and only if it has children. Any ticket can have children, at any depth.
- **Order**: siblings are ordered by their position in the parent's `children` list (roots by `ROOT.md`). Earlier means picked up first. The global order is DFS preorder over roots.
- **Leaf**: a ticket with no children.

There is no priority, assignee, links or external-ref. Order and hierarchy replace them.

## On-disk layout

```
.tickets/
  ROOT.md        # ordered root ids
  <id>.md        # one file per ticket (archived ones included)
```

`<id>.md`:

```markdown
---
id: fanir7
status: open            # open | in_progress | closed
type: task              # task | bug | feature | chore (pure metadata; missing reads as task)
effort: normal          # easy | normal | hard (pure metadata; missing reads as normal)
archived: true          # optional; written only when true (see Archival)
blocked-by: [lovet2]
children:               # ordered; first is picked up first
  - kamop3
  - ritus9
created: 2026-10-05T12:00:00Z
---
# Title

Body text, notes appended as timestamped sections.
```

- Frontmatter is parsed strictly: unknown keys make a ticket unreadable. A `tk` binary older than a field (such as `effort`) therefore cannot read tickets written by a newer one; upgrade the binary.
- `children` and `ROOT.md`'s `roots` are written as block lists (one `  - id` line each) so a checked-in `.tickets/` diffs and merges line by line; `blocked-by` is written inline (`[a, b]`). Either style parses; a file is rewritten in the current style the next time `tk` saves it.
- The hierarchy is stored **only** in `children` lists and `ROOT.md`. A child does not store its parent; the parent is derived by scanning.
- Archived tickets stay in `.tickets/` and keep their place in the tree; only the `archived: true` key marks them (see [Archival](#archival)).
- IDs are pronounceable five-letter stems followed by a digit 1–9 (e.g. `fanir7`, `igoro8`, `banto3`). The stem is CVCVC (consonant-vowel-consonant-vowel-consonant), VCVCV (vowel-consonant-vowel-consonant-vowel) or CVCCV (consonant-vowel-consonant-consonant-vowel, where the first consonant of the cluster is one of L, M, N, R, S), weighted by size so every id is equally likely (2,355,525 possible ids); Q and X are excluded from consonants, and 0 is excluded from digits to avoid confusion with letters. Partial matching: exact match first, then substring; error on zero or multiple matches.
- Concurrency: every command takes an advisory `flock` on `.tickets/.lock` (exclusive for commands that write, shared for `ls`, `show`, `ready`, `fsck`) for its whole load-modify-save cycle, waiting up to 5 seconds. The lock is released when the process exits, so crashes leave nothing stale. `edit` (and the TUI's `e`) locks only while reading and saving (and refuses to save if the ticket changed meanwhile); `tui` locks and reloads from disk on each reorder; `serve` takes the shared lock per request while it reads the tree. The `.lock` file can be gitignored. This serializes writers but does not claim tickets: two workers asking `tk ready` still get the same ticket.
- Writes are atomic (temp file then rename). `mv` edits up to three files (old parent, new parent, and the moved ticket is untouched).
- `tk` directory defaults to `.tickets`, override with `--dir`.

## Status rules

- Statuses: `open`, `in_progress`, `closed`.
- **Leaves** hold real status.
- **Non-leaves** may be closed manually, but `close` fails while any descendant is not closed (`--force` cascades closing to all descendants).
- Adding a child under a ticket that is `closed` or `in_progress` resets that parent to `open` (it is now an epic and waits for its children).
- A parent whose children are all closed becomes a ready leaf again (a wrap-up task) until closed by hand. Childless placeholder containers surface in `ready` too; this is accepted. Reorder to the bottom or add children first.

## `tk ready`

Definition of "highest leaf":

1. If any leaf is `in_progress`, take the first one in DFS order (resume work).
2. Otherwise take the first leaf in DFS order whose status is not `closed`. A non-leaf whose descendants are all closed counts as a leaf for this purpose, since it is the next actionable item.

`tk ready <epic>` scopes the search to that ticket's subtree.

Blocking: a ticket is blocked if it, or any ancestor, has an unclosed ticket in `blocked-by`. If the selected top leaf is blocked, `ready` **stops** (it does not skip to the next leaf) and prints the blocker and its position, for example:

```
blocked: fanir7 "Add parser" waits on lovet2 "Pick schema" (2.4.1, open)
```

Output on success is `<id> <position> [<type>/<effort>] <title>`, e.g. `fanir7 1.2 [bug/hard] Fix crash`. Exit codes: `0` a ready ticket was printed, `1` nothing left to do, `2` top leaf is blocked.

## Dependencies (`blocked-by`)

- `blocked-by` is a list of ticket ids, on any ticket. A blocker is satisfied only when it is `closed`. Epics may be blockers (satisfied once closed manually).
- Dependencies **may disagree with order**. That is the situation `ready` exit code 2 reports. `tk dep` and the move commands (`mv`, `up`, `down`, `top`, `bottom`) warn on stderr (`warning: <id> "<title>" (<pos>) is above its blocker ...`) when they newly create such a pair involving the changed ticket or its descendants; the change still succeeds. `tk fsck` lists every current pair as a `warn:` line without affecting its exit code. Closed tickets and closed blockers never warn.
- Rejected by `tk dep` and re-checked by `tk mv`:
  - cycles, counting both `blocked-by` edges and parent links
  - a dep between a ticket and its own ancestor or descendant (it could never be satisfied)
- Descendants inherit blocking from ancestors.

## Commands

| Command | Behaviour |
|---|---|
| `tk new "Title" [--type T] [-e\|--effort E] [--under P] [--at N] [-b body \| -b - \| -F file]` | Create a ticket; `--type` is `task` (default), `bug`, `feature` or `chore`; `--effort` is `easy`, `normal` (default) or `hard`. Default: append as last child of `P`, or last root. |
| `tk ls [--watch] [--all] [--archived] [<id>]` | With `--watch`, require an interactive terminal and refresh immediately and every five seconds under a separate shared lock per read. Show a scrollable full-screen outline with truncated lines, colored type, effort and status (respect `NO_COLOR`), and the last successful refresh time. Initial errors exit. Later errors retain the previous view and retry. q or Ctrl+C restores the screen. Render the tree as an outline with positions (e.g. `2.1.3`). Each line shows `[type/effort]` before the title. Closed subtrees hidden unless `--all`; archived tickets hidden unless `--archived` (which implies `--all`), shown with marker `[a]` and `-` for the position. `ls <id>` on an archived id prints nothing without `--archived` and says so on stderr. Positions are display only. Walks from `ROOT.md`, so unreachable tickets (orphans) are not shown; when any exist, a one-line warning goes to stderr pointing at `tk fsck`. |
| `tk show [-p] [<id>]` | Title, body, status, type, effort, `archived: true` when archived, blockers, children, position (`-` when archived). Without an id, shows the ticket `tk ready` would print; when there is none it behaves like `ready`: exit `1` (nothing left to do) or exit `2` with `blocked: ...` on stdout. `--pretty`/`-p` renders the same document as the TUI detail view with glamour instead: styled for the terminal's dark or light background, or glamour's uncoloured layout when stdout is not a terminal. |
| `tk type <id> <type>` | Set the type (case-insensitive, stored lowercase). Works on any status; setting the current type is a silent no-op; no status or ancestor effects. |
| `tk effort <id> <easy\|normal\|hard>` | Set the effort, with the same rules as `tk type`. |
| `tk edit <id>` | Open in `$EDITOR`. Prints `unchanged <id>` and writes nothing if the file was saved as is. Changing `status`, `archived`, `children` or `blocked-by` is refused and nothing is saved; use `start`/`close`/`reopen`, `archive`/`unarchive`, `mv` and `dep`/`undep`, which apply the tree rules. |
| `tk note <id> [text \| - \| -F file]` | Append a timestamped note. |
| `tk start <id>` / `tk close <id>` / `tk reopen <id>` | Status transitions, with the rules above. |
| `tk ready [-p] [<epic>]` | See above. `--pretty`/`-p` prints the ready ticket rendered like `tk show -p` instead of the one-line output; exit codes and the `blocked: ...` line are unchanged. |
| `tk mv <id> --under P --at N` (also `--before/--after <id>`) | Reparent and/or reposition. `--at N` counts only siblings that are not archived. |
| `tk up/down/top/bottom <id>` | Move within siblings, hopping over archived ones. |
| `tk tui` | Interactive reorder: `j/k` move the cursor, `J/K` down/up among siblings, `H/L` outdent/indent, `g/G` top/bottom among siblings, `enter` open the selected ticket in a read-only, scrollable detail view rendered with glamour (`j/k`, `pgup/pgdn`, `g/G` scroll; `J/K` or `→/←` next/previous ticket in list order; `esc` or `q` back), `e` (list or detail view) edit the ticket in `$EDITOR` with `tk edit`'s rules, after which the detail view re-renders from the top, `q` quit. Archived tickets are never listed. Changes apply immediately through the same checks as `tk mv`; errors show in the status line. It changes ticket contents only through `e`. |
| `tk serve [--addr A]` | Serve a read-only web view on `A` (default `127.0.0.1:7777`) until interrupted; prints the URL. `/` is the outline as `ls` shows it (closed subtrees and archived tickets hidden; `/?all` and `/?archived` match the flags) under the line `ready` would print, with that ticket highlighted; status shows as a colored dot (open a hollow ring, in progress amber, closed green, archived gray) and type and effort as colored badges (`feature` and `normal` shortened to `feat` and `norm`). `/t/<id>` shows the ticket's title, status, type and effort, its id, position and created time (`created 3d ago`), then headed sections of outline rows (closed and archived tickets included, long titles truncated, empty sections omitted): `Parent` and `Children`, then `Description` (its body rendered as markdown, notes included (a heading that reads exactly `Note <RFC3339>` shows as `Note · <age>`), with every whole word that is a ticket id (archived ones included) linked to `/t/<id>`, except inside code, links, URLs and HTML), then `Blocked by` (dangling ids marked missing), `Blocks` and `Mentioned by` (tickets whose body has a word that would be linked to it, below), each in outline order; a partial id redirects to the full one. Times show as their age at request time, floored to one unit (`now` under a minute, then `5m ago`, `3h ago`, `2d ago`, `3w ago`, `4mo ago` (30-day months), `2y ago` (365-day years); future times read `now`), in a `<time>` element whose `datetime` is the stored UTC time and whose hover title is the server's local time. Every request re-reads the tickets, so a refresh shows the current state; pages show a banner when `fsck` finds problems. Raw HTML in ticket bodies is dropped. On a loopback address, requests whose `Host` is not `localhost` or a loopback IP are refused (DNS rebinding). Fails at startup without a tickets directory. |
| `tk dep <id> <blocker>` / `tk undep <id> <blocker>` | Manage `blocked-by`. |
| `tk rm <id>` | Refuses if the ticket has children or is anyone's blocker. `--force` deletes the subtree and detaches deps. |
| `tk archive <id> [--force] [-n]` | Mark the closed subtree archived (see [Archival](#archival)). |
| `tk archive --all [-n]` | Mark every fully closed subtree archived (see [Archival](#archival)). |
| `tk unarchive <id> [-n]` | Clear the archived flag on the subtree and its archived ancestors (see [Archival](#archival)). |
| `tk fsck` | Verify integrity: orphans, ticket in two parents, dangling ids, cycles, dep rule violations, archived tickets that are not closed or have descendants that are not archived (exit 1), plus `warn:` lines for tickets above their unclosed blockers (exit unaffected). Orphan lines hint at the repair: `tk mv <id> --root` (or `--under`) re-attaches the ticket with its subtree. |

Addressing is by id only (partial matching). Positional paths are never accepted as arguments, because they shift on reorder.

Free-form text input contract: inline, stdin with `-`, or file with `-F`.

## Non-goals

- Claims or assignees for multiple workers: single worker assumed (concurrent writes are serialized by the lock, but `ready` does not reserve a ticket). Use `tk ready <epic>` to scope parallel streams by hand.
- Priority, assignee, links, jq `query`, `prune`, `clean`.
- Positional addressing and a single outline file.

## Archival

Archiving hides finished work without moving it. An archived ticket keeps its
file in `.tickets/`, its slot in its parent's `children` list (or in `ROOT.md`)
and its own `children` and `blocked-by` lists; the only change is the
frontmatter key `archived: true`. It is written only when true; a missing key
(or `archived: false`) means not archived.

Invariants (checked by `fsck`, exit 1):

- An archived ticket is `closed`.
- Every descendant of an archived ticket is archived. An archived ticket under
  a parent that is not archived is fine (a finished leaf under an open epic).

`tk archive <id> [--force]` sets the flag on every ticket in the subtree rooted
at `<id>`, printing one line per ticket that was not archived yet, in DFS
preorder: `<id> archived "<title>"`.

- Every ticket in the subtree must be `closed`; `--force` first closes the whole
  subtree (as `close --force`).
- `blocked-by` edges between archived and live tickets are allowed in either
  direction. An archived ticket is closed, so it never blocks anything.
- Archiving an already archived subtree prints nothing.

`tk archive --all` archives every subtree whose tickets are all closed, in one
batch, printing the same lines in DFS preorder. It takes no id, and `--force` is
rejected with it. A closed leaf under an open epic is archived and the epic
stays. With nothing to archive it prints nothing and exits 0.

`tk unarchive <id>` clears the flag on `<id>`, its whole subtree and every
archived ancestor (so no archived ticket is left above a live one), printing
`<id> unarchived "<title>"` per changed ticket in DFS preorder. Statuses are not
changed: the tickets stay closed.

`-n` / `--dry-run`, with any form, runs the same checks and prints the same
output with `would archive` / `would unarchive` in place of `archived` /
`unarchived`, but changes nothing (no ticket is closed, even with `--force`).

How the other commands treat archived tickets:

- **Visibility**: `ls`, `serve`'s outline and the TUI hide them; `ls --archived` (and `/?archived`) shows them with
  marker `[a]`. They take no position: positions count only tickets that are not
  archived, so numbering stays dense, and an archived ticket shows `-`.
- **Ids**: they resolve like any ticket (`show`, `edit`, `note`, `dep`, …), so a
  partial id can be ambiguous with an archived one.
- **Ready**: unaffected; archived tickets are closed.
- **Status**: `start` and `reopen` refuse an archived ticket
  (`<id>: is archived (tk unarchive <id> first)`); `close` is a no-op.
- **Structure**: `new --under` and `mv --under` refuse an archived parent unless
  the ticket being moved is archived itself. An archived ticket can be moved with
  `mv --under/--root/--before/--after`, but positional commands (`up`, `down`,
  `top`, `bottom`, `mv --at`) refuse it, since it has no position. `--at N`
  counts only siblings that are not archived, and `up`/`down` hop over archived
  siblings. `--before`/`--after` may name an archived sibling.
- **Metadata**: `note`, `type`, `effort`, `edit`, `dep`, `undep` and `rm` work as
  usual. `edit` refuses changes to `archived`.

## Implementation notes

- Language and libraries: Go, `spf13/cobra`, `gopkg.in/yaml.v3`.
- Packages: `internal/store` (load/save, ID resolution, atomic writes), `internal/tree` (DFS, ready, dep validation, mv), `cmd/` (thin cobra commands).
