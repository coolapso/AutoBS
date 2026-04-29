# autobs: Autonomous Agent Instructions & Log

## Project Overview
`autobs` is a Go-based CLI tool that aggregates a developer's daily GitHub commit activity, summarizes it via an LLM, and posts the professional summary as a comment on the relevant Jira tickets. The architecture is decoupled via interfaces to allow future support for different providers (e.g., GitLab, Linear).

This project is fully maintained and developed by AI. This file serves as the core instruction manual for any AI agent working on the codebase, as well as a historical log of autonomous updates.

---

## Core Architecture

### Provider Pattern Interfaces
* **VCSProvider** (`internal/vcs/provider.go`): `GetCommits(since, until time.Time, user string) ([]models.Commit, error)`, `GetOpenPRCommits(user string) ([]models.Commit, error)`
* **Summarizer** (`internal/summarizer/summarizer.go`): `Summarize(commits []string, ticketTitle, ticketDescription string) (string, error)`
* **TrackerProvider** (`internal/tracker/provider.go`): `PostComment(ticketID string, body string) error`, `GetTicket(ticketID string) (*models.TicketInfo, error)`

### Shared Types (`pkg/models/models.go`)
* `Commit { SHA, Message, Repository string; PRNumber int }` — raw commit from VCS; `Repository` is `owner/repo`; `PRNumber` is non-zero only for commits fetched from open PRs
* `Summary { TicketID, Body string }`
* `TicketInfo { Title, Description string }` — ticket metadata fetched from the tracker for LLM context

---

## Implemented Providers

### GitHub VCS (`internal/vcs/github.go`)
* **SDK:** `github.com/google/go-github/v65/github` + `golang.org/x/oauth2`
* **API:** GitHub Search API (`client.Search.Commits`)
* **Query (today):** `author:{GITHUB_USER} author-date:>={today}` — open-ended, matches everything from today onward
* **Query (bounded/yesterday):** `author:{GITHUB_USER} author-date:{since}..{until}` — uses GitHub's inclusive range syntax; two separate `author-date` qualifiers are not reliably AND-ed by the API
* **Note:** `author:` is used (not `committer:`) because commits are often merged via PR/CI
* **`GetOpenPRCommits`:** searches open PRs via `is:pr is:open author:{user}` (Issues Search API), then fetches each PR's commits via `PullRequests.ListCommits`; deduplicates by SHA; populates `Commit.Repository` (`owner/repo`) and `Commit.PRNumber`

### LLM Summarizer (`internal/summarizer/llm.go`)
* Supports `openai`, `gemini`, `bedrock`, `openrouter`, and `ollama` via the `LLM_PROVIDER` setting.
* **`systemPrompt`:** professional, management-friendly status update; action-oriented sentences without a subject (e.g. "Added support for...", "Fixed the null pointer..."); plain text only (no markdown, no bullet symbols), short sentences separated by newlines; never uses "I", "we", or "the team"
* **`standupSystemPrompt`:** informal, technical standup style; same subjectless action-verb style; conversational tone, plain text, short paragraphs separated by newlines
* The provider methods each accept a `sysPrompt` parameter via the shared `summarize()` helper.
* **`Summarize(commits, ticketTitle, ticketDescription)`** — uses `systemPrompt`; prepends Jira ticket context when available
* **`SummarizeStandup(commits)`** — uses `standupSystemPrompt`; accepts all commits regardless of Jira-Ticket footer
* Default Models: `gpt-4o-mini` (OpenAI), `gemini-1.5-flash` (Gemini), `openrouter/auto` (OpenRouter). Bedrock and Ollama require the `LLM_MODEL` override.
* Bedrock uses the **Converse API** (`bedrockruntime.Converse`) — works across all model families.
* AWS credentials for Bedrock use the standard chain (env vars or `~/.aws/credentials`).
* Ollama hits the local endpoint `/api/chat` based on `LLM_BASE_URL` (default `http://localhost:11434`).
* **Concurrency:** each ticket processed in its own goroutine via `sync.WaitGroup`

### Jira Tracker (`internal/tracker/jira.go`)
* **`PostComment`:** `POST /rest/api/3/issue/{ticketID}/comment` — body in Jira ADF
* **`GetTicket`:** `GET /rest/api/3/issue/{ticketID}?fields=summary,description` — fetches ticket title and ADF description; ADF is flattened to plain text via `extractADFText`
* **Auth:** HTTP Basic Auth (email + API token)
* **Failure handling:** if `GetTicket` fails, a warning is logged and summarization proceeds without ticket context

---

## CLI (`cmd/`)

### Commands
* `autobs` (default) — run the full pipeline
* `autobs configure` — interactive setup that saves to `~/.config/autobs/config.json` (respects `$XDG_CONFIG_HOME`). It asks for global tracker info and allows adding/managing multiple named LLM providers.

### Flags
* `--dry-run` — generates LLM summaries, prints them to terminal, and **saves a cache** (`~/.autobs_cache.json`) for later posting
* `--yesterday` — targets yesterday's date instead of today; uses `author-date:SINCE..UNTIL` range query
* `--standup` — prints an informal standup-style summary of **all** commits (no Jira-Ticket filter, no Jira posting, no caching)
* `--include-prs` — additionally fetches all commits from currently open PRs (drafts included) and merges them (deduplicated by SHA) with the regular commit results
* `--clear-cache` — deletes any existing dry-run cache before proceeding with the command
* `--provider <name>` — select a named LLM provider profile explicitly, overriding the default.

### Configuration Resolution
Settings are resolved in this order (first wins):
1. Environment variables (always override any file-based config)
2. Flag `--provider <name>` matching a provider in the file
3. `default_provider` string stored in the config file
4. First provider object found in the config file's `providers` array
5. Legacy top-level fields in the config file (`llm_provider`, `llm_api_key`, etc.)

The config file is written with `0600` permissions (directory with `0700`). Secrets are masked in the configure prompt.

### Environment Variables
| Variable       | Required for        | Notes |
|----------------|---------------------|-------|
| `GITHUB_TOKEN` | always              | Use `$(gh auth token)` for private org repos |
| `GITHUB_USER`  | always              | Must match git commit author login |
| `JIRA_URL`     | non-standup         |  |
| `JIRA_USER`    | non-standup         | Jira account email |
| `JIRA_TOKEN`   | non-standup         |  |
| `LLM_PROVIDER` | always              | `openai`, `gemini`, `bedrock`, `openrouter`, `ollama` |
| `LLM_API_KEY`  | openai/gemini/openrouter | Not needed for Bedrock or Ollama |
| `LLM_MODEL`    | bedrock/ollama (required), others (optional) | |
| `AWS_REGION`   | bedrock             |  |
| `LLM_BASE_URL` | ollama              | Optional override for local node |

---

## Implementation Logic Flow

1. **Initialize** — load config (env → active provider → fallback), validate required fields per active provider, instantiate providers
2. **Date window** — compute `since`/`until` (local midnight); `--yesterday` shifts the window back one day
3. **Clear cache** — if `--clear-cache`: delete `~/.autobs_cache.json` then continue
4. **Cache check** (normal run only, skipped for `--dry-run` and `--standup`) — load cache; if present and `cache.date == targetDate`: call `postFromCache()` (post cached summaries to Jira, delete cache, return); if present but stale: return error with guidance
5. **Collect** — `VCS.GetCommits(since, until, user)` returns raw commits (SHA + Message + Repository); if `--include-prs`: also call `VCS.GetOpenPRCommits(user)` and merge, deduplicating by SHA (PR commits carry `PRNumber`)
6. **Standup branch** — if `--standup`: pass all commit messages to `Summarizer.SummarizeStandup()`, print result, exit (no Jira interaction, no caching)
7. **Extract** — regex `Jira-Ticket:\s*([A-Z]+-\d+)` applied in `cmd/root.go` (decoupled from VCS layer); group commits by ticket ID
8. **Process** — for each ticket concurrently: `Tracker.GetTicket(ticketID)` (for context) → `Summarizer.Summarize(messages, title, description)` → if not `--dry-run`: `Tracker.PostComment(ticketID, summary)`
9. **Report / Cache** — `--dry-run`: print formatted preview (summary + commit refs with SHA, repo, PR number) then save to `~/.autobs_cache.json`; normal run: print `[UPDATED]` / `[FAILED]` per ticket

### Dry-run Cache (`internal/cache/cache.go`)
* File: `~/.autobs_cache.json` (permissions `0600`)
* Schema: `{ date, generated_at, summaries: { ticketID: { body, commits[] } } }`
* `date` is the `since` date (`YYYY-MM-DD`) so `--yesterday` caches are correctly matched when posting with `--yesterday`
* Cache is **always deleted** after a posting attempt (success or partial failure) to prevent re-posting

---

## Terminal Output Conventions

All terminal output lives in `cmd/root.go`. Colors use `github.com/fatih/color` and are automatically disabled for non-TTY outputs and when `NO_COLOR` is set.

### Color Palette

| Variable   | Colors                        | Used for |
|------------|-------------------------------|----------|
| `cHeader`  | Bold                          | Section headers (`=== ... ===`) |
| `cBanner`  | Yellow + Bold                 | `--- DRY RUN ---` banner |
| `cSuccess` | Green + Bold                  | `[UPDATED]` |
| `cError`   | Red + Bold                    | `[FAILED]`, `[ERROR]` |
| `cBox`     | Cyan                          | Box-drawing characters (`┌─`, `│`, `└─`) |
| `cTicketID`| Cyan + Bold                   | Ticket IDs (e.g. `PROJ-123`) |
| `cMeta`    | HiBlack (dim)                 | Repo names, dates, `(not posted)`, metadata labels, hint messages |
| `cSHA`     | Yellow                        | Short commit SHAs |
| `cPR`      | Magenta                       | PR numbers (e.g. `(PR #42)`) |
| `cTip`     | Yellow                        | Tips, warnings, no-commit messages |

**Rule:** LLM-generated summary text always uses the **default terminal color** — never apply a color to the summary body.

### Dry-run Box Format

```
┌─ TICKET-ID          ← cBox + cTicketID
│  Summary line...    ← cBox + default text
│
│  Commits:           ← cBox + cMeta
│    abc1234  owner/repo            ← cBox + cSHA + cMeta
│    def5678  owner/repo  (PR #42)  ← cBox + cSHA + cMeta + cPR
└─ (not posted)       ← cBox + cMeta
```

---

## Coding Guidelines
* **Formatting:** All Go code must be formatted with `go fmt` before committing.
* **Linting:** All `golangci-lint` checks must be addressed before committing. Run `golangci-lint run` and resolve any reported issues.
* **Documentation:** After every change, update `README.md` and `AGENTS.md` if the change affects user-facing behaviour, flags, architecture, or logic flow.
* **Commits:** Commits must follow the [Conventional Commits](https://www.conventionalcommits.org/) standard (`feat:`, `fix:`, `chore:`, `docs:`, etc.).
* **Language:** Go 1.21+
* **CLI:** `github.com/spf13/cobra`
* **GitHub SDK:** `github.com/google/go-github/v65/github` + `golang.org/x/oauth2`
* **AWS SDK:** `github.com/aws/aws-sdk-go-v2` + `bedrockruntime`
* **Color output:** `github.com/fatih/color`
* **Error handling:** per-ticket errors are logged but do not stop processing of other tickets

---

# Agent Log

## April 2026

* **Added OpenRouter Integration:** Integrated `openrouter` as a supported LLM provider. This included injecting the new provider endpoint, implementing headers `HTTP-Referer` and `X-Title` specifically required by OpenRouter, and updating the CLI help and configuration flow. Default model set to `openrouter/auto`.
* **Multi-Provider Architecture:** Reworked the underlying configuration store (`~/.config/autobs/config.json`) to support saving multiple "named" providers instead of a single global LLM setting. 
  * Refactored `autobs configure` to guide users through adding multiple profiles (e.g. `work-openai`, `personal-gemini`) and designating a default.
  * Added the `--provider <name>` flag to select a provider profile dynamically at runtime.
  * Implemented an automatic backwards-compatible migration for existing configuration files, porting legacy flat config fields into a `default` profile.
* **Added Ollama Support:** Introduced `ollama` as a provider to enable local LLM usage. 
  * Integrated a new API call to hit the local Ollama `/api/chat` endpoint.
  * Extended configurations to capture `LLM_BASE_URL` (defaulting to `http://localhost:11434`) so users can override local addresses.
  * Handled validation to require `LLM_MODEL` without requiring an `LLM_API_KEY`.
* **Enabled LM Studio & Local OpenAI endpoints:** Updated the `openai` provider to also consume `LLM_BASE_URL`.
  * If a custom URL is provided, it replaces `https://api.openai.com/v1`.
  * Updated `autobs configure` to prompt for `LLM_BASE_URL` when `openai` is selected, explicitly mentioning LM Studio.
* **Migrated Instructions:** Merged legacy `.github/copilot-instructions.md` into this `AGENTS.md` file, updating its contents to correctly reflect the new multi-provider and OpenRouter/Ollama states.
