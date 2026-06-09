Analyze Step Runner changes, review them against the quality rubric, and produce a finalized review report with user-approved findings.

> **Recommended setup:** This works best with Claude Opus 4.6 and extended thinking enabled.

## Phase 1 — Gather context

1. **The diff** — run `git fetch origin main`, then `git diff --stat origin/main...HEAD` for orientation, then `git diff origin/main...HEAD` for the full diff.
2. **MR description and discussion** — run `glab mr view --comments` to fetch the MR description and existing review thread comments. If more pages exist, fetch them all. Use this to understand intent and avoid re-raising discussed issues.
3. **Project context** — read CLAUDE.md / AGENTS.md in the repo root.
4. **Scope check** — if the diff is >400 lines, flag this and ask whether to scope to specific files or directories.
5. **What to skip** — always skip generated files (proto output in `proto/`, generated mocks). Ask if any additional areas are out of scope.

## Phase 2 — Apply the quality rubric

Invoke the `sr-quality` skill to load the rubric. Run `make go-lint` and incorporate any lint findings from the diff into the review, mapping them to the appropriate lens. Then work through each applicable lens in order. Think carefully about edge cases, cross-cutting concerns, and subtle interactions.

For each finding:

1. Assign a severity (🔴 Critical, 🟠 High, 🟡 Medium, 🟢 Low / 💬 Nit, 🎉 Praise).
2. Determine whether it maps to a specific line in the diff or is a general observation.
3. Draft the **exact comment text** that would be posted to the MR, including:
   - A clear description of the issue and why it matters
   - A `suggestion` block if you have a concrete code fix (see format below)
   - **Style rule:** never use em dashes (—) in comment text. Use commas, semicolons, or restructure sentences instead.
4. For line-level findings, identify the **file path** and **line number** in the diff.

### Suggestion block format

GitLab renders suggestion blocks as one-click apply buttons. The range syntax is `suggestion:-N+M` where `-N` is lines above the anchor included in the replacement, `+M` is lines below. The suggestion body must contain exactly `N + 1 + M` lines.

Common patterns:
- `` ```suggestion:-0+0 `` — replace only the anchor line
- `` ```suggestion:-0+2 `` — replace the anchor line and 2 lines after
- `` ```suggestion:-2+0 `` — replace 2 lines before and the anchor line

## Phase 3 — Approval loop

Process findings **one at a time**, in order of severity (critical first). For each finding:

1. Show the finding details in your text response:
   - **Severity** and **lens**
   - **File and line** (if line-level) or "General comment"
   - **The exact comment text** that would be posted (including any suggestion block)

2. **Immediately after showing the finding**, call the `AskUserQuestion` tool with these options:
   - **Yes** — "Approve this finding"
   - **No** — "Skip this finding"
   - **Edit** — "Suggest changes to the comment text"

   This renders as a selectable list the user can navigate with arrow keys. You MUST call `AskUserQuestion` and wait for the response before showing the next finding. Do NOT present multiple findings in a single response.

3. Based on the user's response:
   - **Yes**: mark the finding as `approved`, then proceed to the next finding
   - **No**: mark the finding as `skipped`, then proceed to the next finding
   - **Edit** (or "Other" with custom text): apply the user's changes, show the updated comment, then call AskUserQuestion again with the same options — the user may approve, skip, or request further edits. Repeat until the user selects Yes or No.

## Phase 4 — Write the review report

After the loop, write the report to `out/reviews/<branch-name>/review.md`, creating the directory if needed. Use the branch name from `git branch --show-current`.

### Review report format

The report must contain everything `/sr-submit-review-report` needs to post without re-analysing the diff.

```markdown
# Code Review: <branch or commit range>

## Summary

<2-3 sentence overview of the changes and overall assessment>

## Findings

### Finding 1
- **Severity:** 🔴 Critical
- **Lens:** Go Code Quality
- **Status:** approved
- **Type:** line
- **File:** pkg/foo/bar.go
- **Line:** 42
- **Comment:**

<exact comment text, including suggestion blocks if any>

---

### Finding 2
- **Severity:** 🟡 Medium
- **Lens:** Architecture & Design
- **Status:** skipped
- **Type:** general
- **Comment:**

<exact comment text>

---

## Lens sign-offs

| Lens | Result |
|------|--------|
| Go quality | PASS / PASS WITH NOTES / NEEDS WORK |
| Security | PASS / PASS WITH NOTES / NEEDS WORK |
| Architecture | PASS / PASS WITH NOTES / NEEDS WORK |
| Testing | PASS / PASS WITH NOTES / NEEDS WORK |
| Concurrency | PASS / PASS WITH NOTES / NEEDS WORK |
| gRPC / API contracts | PASS / PASS WITH NOTES / NEEDS WORK |
| Performance & Resources | PASS / PASS WITH NOTES / NEEDS WORK |
| Makefile | PASS / PASS WITH NOTES / NEEDS WORK / N/A |
| GitLab CI/CD | PASS / PASS WITH NOTES / NEEDS WORK / N/A |
| Docs & Observability | PASS / PASS WITH NOTES / NEEDS WORK |

## Overall recommendation

APPROVE / APPROVE WITH MINOR FIXES / REQUEST CHANGES
```

### Report notes

- Every finding gets a sequential number, a status (`approved` or `skipped`), and a type (`line` or `general`).
- Line-level findings include `File` and `Line` fields.
- The `Comment` field is the exact text to post — `/sr-submit-review-report` uses it verbatim.
- Skipped findings are included for the record but will not be posted.

## Blocker policy

Do not recommend merge with any 🔴 Critical findings open. 🟠 High findings block merge unless the user explicitly accepts them with a reason.

## Completion

Tell the user the review report path and ask whether they want to:
1. Address any findings now
2. Post approved findings to the MR with `/sr-submit-review-report`
3. Treat this as informational
