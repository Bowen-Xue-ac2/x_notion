# x_notion

[X_WORK](https://github.com/Bowen-Xue-ac2/x_work) · 03 / Notes · Launch with `x_work notion` or `x_notion`.

Use `x_notion --no-color` to disable styling. Redirected output, pipelines and JSON stay free of theme codes.

Search shared pages, read Notion-flavored Markdown, and edit notes from PowerShell or CMD. X_WORK β keeps the prompt and a Todoist panel in the same terminal. Use `todo N [title]` on a listed page or `todo .` in an open note. Page links and task titles go to Todoist only when tagged.

## WeChatFile

Favorite a single Notion page named `WeChatFile` in the active workspace, grant your page connection access, then verify with `x_notion wf status`. The client checks the current favorites and the API page ID. Duplicate names or a different page ID prevent uploads.

`x_chat` can download a WeChat file with `vim N`. The matching local library keeps the original and attempts to sync supported documents on first read. `x_notion wf list` shows local, synced and unconfirmed entries. `wf vim N` opens a read-only Git for Windows Vim, with syntax coloring for Markdown. Word and ODT documents use a temporary text view when extractable. `wf sync N` requests a sync without launching Vim. An unconfirmed upload stays pending to avoid duplicate attachment blocks. Plain library browsing never imports files from other conversations.

For the local beta build use the Hub's `windows\build-beta.ps1`. The individual build commands below assume a published matching shared module.

## Try it offline

With Go 1.26 or newer, build from this directory.

```powershell
go build -o x_notion.exe .
.\x_notion.exe --demo
```

Type these commands at the prompt. The example changes only in memory and resets on exit.

```text
ls
cd 1
pwd
1
cat
vim
cd ..
cd /
exit
```

Tab completes commands and search result numbers. Up and Down recall input in this session. Use quotes around arguments that contain spaces. Run `x_notion --help` for a one-shot command list.

## Navigate the library

The prompt starts at `★ Favorites /` in sidebar order. The root never falls back to search results. Use `search TITLE` for other shared pages. To open a favorite, the REST connection still needs access to that page.

1. Run `x_notion login` to connect the page API if needed. Then run `x_notion login-favorites` and approve the same workspace in [Notion MCP](https://developers.notion.com/guides/mcp/build-mcp-client). The login uses a loopback callback and PKCE. Use `--manual` to open the local start address yourself. OAuth credentials are saved separately in your OS credential store and refreshed when needed. The page API token stays on the REST connection.
2. Open `x_notion`, `lib`, `fav`, or `ls` at the root. Every visit requests the complete [Favorites list](https://developers.notion.com/guides/mcp/tools-search-reference) in sidebar order. `refresh` retries the current read and reports failures. `x_notion status` shows the configured source without connecting.
3. For continuous updates, run `x_notion lib --watch`. It checks every 10 seconds while open, prints the first list and each changed list, and stops on Ctrl+C. Add `--json` for newline-delimited JSON. A normal prompt keeps the displayed numbers stable until you refresh.

A successful OAuth read saves an unencrypted copy of page titles, URLs and IDs under your user cache directory, scoped to your REST credential. A failed load can show the last complete list marked `local snapshot`. Partial results never replace it. Run `login-favorites` again after rotating the REST credential. A separately supplied `NOTION_MCP_ACCESS_TOKEN` overrides OAuth for live reads without updating the snapshot. For offline-only use, pipe a complete result for `source=favorites` into `x_notion import-favorites`.

| Input at the prompt | Result |
| --- | --- |
| `ls` or `posts` | List this level. Use `next` and `prev` to page through the results, including empty batches. |
| `1` or `open 1` | Enter the first item, list children and read the note. |
| `cd 1` or `cd Launch notes` | Enter by number or title without downloading Markdown. |
| `cd 1/2` or `cd /Release plan/Launch notes` | Walk a relative or absolute path. Choose by number for duplicate titles. |
| `pwd` | Print the current path in this session. |
| `mkdir Project notes` | Immediately create an empty subnote in the current note. Stay here and use the printed number with `cd` or `vim`. |
| `mkdir --parent 1 Project notes` | Create under the first listed page, including from Favorites. |
| `cd` or `cd ..` | Step back in the interactive panel. At the root, return to X_WORK. |
| `cd home` | Go directly to X_WORK. |
| `cd -` | Switch back to the previous location. |
| `library`, `lib`, `home`, `fav` or `/` | Return to Favorites. |
| `cat` or `read` | Read the current note. Add a number to preview a listed note. |
| `vim` or `vim 2` | Edit the current or numbered note in Vim. |

The client loads [block children](https://developers.notion.com/reference/get-block-children) on demand. Enter a `group` to discover notes inside nested blocks. Selecting a global search result or entering a page ID or URL starts a new path. A failed navigation leaves your previous selection intact.

If a page has a single navigable database with one source, `open Blog` (or its favorite number) lists the accessible [data source rows](https://developers.notion.com/reference/query-a-data-source) by creation time, newest first. This list uses its own ordering and includes untitled entries. Mixed pages show database folders, and multiple sources can be selected individually. Use `open 1` to enter a post, `read 1` to preview it, or `cat` to read the current page text. `PgUp` and `PgDn` scroll long posts. `mkdir` still creates ordinary subpages.

For scripts run `x_notion library --json` or `x_notion ls PAGE_ID --json`. Use `--cursor` to continue a listing. Piped sessions start without an automatic listing.

## Vim

Press `i` to insert text and `Esc` to return to normal mode. `:w` writes the local working file. `:wq` saves, exits and syncs directly to Notion. `:q!` discards changes made since the last write. Use `vim N --local` to keep changes on this device. Vim or Neovim on PATH takes precedence over Git for Windows Vim.

`Updated · Notion` indicates a matching receipt. If the page changed during editing, synchronization stops and the draft stays local. `drafts` lists versions. `recover ID` reads a copy, `recover ID --vim` resumes editing and `recover ID --apply` checks the page before syncing. `drafts before ID` shows the original. `drafts export ID saved.md` writes a new file. Use `x_work drafts` if the original connection is unavailable.

## Connect

1. Create a [Notion connection](https://www.notion.so/my-integrations) and grant access to the pages you need. Enable read access for search and reading. Editing also needs the capabilities required by the [Markdown update API](https://developers.notion.com/reference/update-page-markdown).
2. Run `x_notion login` and paste the token at the hidden prompt. It is verified with `/users/me` before being saved to the OS credential store. For noninteractive use, `NOTION_TOKEN` takes precedence. Never put a token in command arguments or source control.
3. Run `x_notion` to start the prompt or use a command directly.

```powershell
x_notion status
x_notion search "Release plan" --limit 10 --json
x_notion read PAGE_ID --fresh
x_notion edit PAGE_ID "Review draft" "Review brief"
x_notion edit PAGE_ID "Review draft" "Review brief" --apply
x_notion mkdir --parent PAGE_ID "Project notes"
x_notion mkdir --parent PAGE_ID "Project notes" --apply --json
```

## Reading and editing

At the interactive prompt, enter a page with `cd 1`, run `mkdir Project notes`, then `cd "Project notes"` and `vim`. Favorites and block groups cannot be parents. The connection needs [Insert Content](https://developers.notion.com/reference/post-page) access to the parent. Standalone commands, pipelines and `--json` preview creation offline unless you pass `--apply`. Duplicate titles are allowed. Check the parent before retrying a timed-out request.

- `search` matches page titles. `next` follows the last search cursor. Use `--cursor` between one-shot searches. Result numbers refer to the last search page in this session. Page IDs and URLs also work.
- `read` prints Markdown. `--json` includes truncation and unknown block metadata. Search results are cached in memory for 20 seconds and pages for 15 seconds. `refresh` repeats the last read or search with a fresh request. The cache ends with the process.
- `edit [PAGE]` opens a UTF-8 working file in `VISUAL`, `EDITOR` or Vim. Use a blocking editor such as `code --wait`. Closing it submits saved edits unless you chose `--local`. A local checkpoint is stored before the working file is removed. `edit PAGE OLD NEW` still previews the replacement unless you specify `--apply`.
- `edit PAGE OLD NEW` previews a unique replacement. Add `--apply` to submit. Incomplete pages, ambiguous matches and whole-page erasure are refused. Before writing, the client rereads the page and stops if the content changed. This check cannot prevent another edit between the final read and the update. Inspect the page after warnings or a timeout. Writes are never retried automatically.

The client uses [Notion Markdown v2](https://developers.notion.com/guides/data-apis/working-with-markdown-content) with `Notion-Version: 2026-12-01`. It sends an exact `update_content` replacement, or `insert_content` for an empty page. Reading a pasted URL extracts its ID locally. Only the Notion REST API receives the REST token.

## Development

```sh
go test ./...
go vet ./...
go test -bench . -benchmem ./internal/api
```

Tests and benchmarks use in-process HTTP transports and injected I/O. No live credentials are required. The benchmark compares forced reads with repeated cache hits and excludes Internet latency.

The command structure follows the [GitHub CLI guide](https://github.com/cli/cli/blob/trunk/docs/command-development.md). The REPL uses [go-prompt](https://github.com/c-bata/go-prompt). [notion-tui](https://github.com/Panandika/notion-tui) informed the editing workflow. For a signed commit with a DCO sign-off, use `git commit -S -s`.
