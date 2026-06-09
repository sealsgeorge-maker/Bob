Post approved findings from a review report to a GitLab MR as a single review using draft notes.

This command is purely mechanical — `/sr-create-review-report` has already done the analysis, drafted comments, and obtained user approval. This command reads the finalized report, creates draft notes for each approved finding, then leaves them unpublished. Draft notes are left unpublished so the user can review them in the GitLab UI and submit the review themselves.

## Setup

### 1. Find the review report

Look for a review report under `out/reviews/` in the repo root. If there is more than one, ask the user which one to use.

### 2. Identify the MR

Derive the MR IID and project path from the review report directory name or by running `glab mr list --state open` to match the current branch. URL-encode the project path (replace `/` with `%2F`).

Get the MR's diff SHAs (needed for line-level comments):

```bash
glab api "projects/<encoded-project>/merge_requests/<iid>" | jq '{base: .diff_refs.base_sha, start: .diff_refs.start_sha, head: .diff_refs.head_sha}'
```

### 2b. Fetch the full diff

Fetch the full diff so you can determine whether each commented line is added, deleted, or unchanged, and calculate old-to-new line offsets from hunk headers:

```bash
git diff origin/main...HEAD
```

Parse and retain the hunk headers (`@@ -old,len +new,len @@`) for each file. These are needed to calculate `old_line` for unchanged/context lines.

### 3. Clear any existing draft notes

Before creating new drafts, check for and delete any stale draft notes left over from a previous run:

```bash
glab api --paginate "projects/<encoded-project>/merge_requests/<iid>/draft_notes" | jq '.[].id'
```

If any exist, delete each one:

```bash
glab api --method DELETE "projects/<encoded-project>/merge_requests/<iid>/draft_notes/<draft_note_id>"
```

---

## Draft note creation loop

Read the review report and iterate through findings in order. Skip any finding with **Status: skipped**. For each **approved** finding:

1. Read the `Comment` field verbatim — this is the exact text to post.
2. Prefix the comment body with `👾 beep boop!\n\n**Severity:** <Severity>\n\n**Lens:** <Lens>\n\n`, using the finding's `Severity` and `Lens` fields. For example: `👾 beep boop!\n\n**Severity:** 🟡 Medium\n\n**Lens:** Go Code Quality\n\n`.
3. Create a draft note based on the finding's `Type` field:
   - **`line`**: create as a line-level draft note using the `File` and `Line` fields
   - **`general`**: create as a general draft note
4. Confirm the draft was created, then move to the next finding.

---

## Draft note commands

Always post using `--input` with a JSON file and an explicit `Content-Type` header. Using `--field` does not reliably encode nested position parameters and causes GitLab to silently drop the line anchor.

### General draft note

```bash
cat > /tmp/mr-draft-note.json << EOF
{
  "note": "👾 beep boop!\n\n**Severity:** <Severity>\n\n**Lens:** <Lens>\n\n<comment text>"
}
EOF

glab api --method POST "projects/<encoded-project>/merge_requests/<iid>/draft_notes" \
  --header "Content-Type: application/json" \
  --input /tmp/mr-draft-note.json
```

### Line-level draft note

Requires the diff SHAs from setup and the full diff from step 2b. Any line in the file is commentable as long as the position fields are correctly specified.

Determine the line's category by checking the diff:

- **Added line** (line starts with `+` in the diff): use `new_path` and `new_line` only. Omit `old_path` and `old_line`.
- **Deleted line** (line starts with `-` in the diff): use `old_path` and `old_line` only. Omit `new_path` and `new_line`.
- **Unchanged/context line** (line exists in both old and new file, including lines outside any visible hunk): use all four fields. Calculate `old_line` by parsing the diff hunk headers (`@@ -old,len +new,len @@`) to determine the cumulative line offset at the target line, then `old_line = new_line - offset`, where `offset = added_lines_before - deleted_lines_before` (positive when the new file has grown relative to the old). For example, if 3 lines were added and 1 deleted before the target, `offset = 2` and `old_line = new_line - 2`.

```bash
cat > /tmp/mr-draft-note.json << EOF
{
  "note": "👾 beep boop!\n\n**Severity:** <Severity>\n\n**Lens:** <Lens>\n\n<comment text>",
  "position": {
    "position_type": "text",
    "base_sha": "<base_sha>",
    "start_sha": "<start_sha>",
    "head_sha": "<head_sha>",
    "old_path": "<file_path>",
    "old_line": <old_line_number>,
    "new_path": "<file_path>",
    "new_line": <new_line_number>
  }
}
EOF

glab api --method POST "projects/<encoded-project>/merge_requests/<iid>/draft_notes" \
  --header "Content-Type: application/json" \
  --input /tmp/mr-draft-note.json
```

The above shows the full position object for unchanged/context lines. For added-only lines, omit `old_path` and `old_line`. For deleted-only lines, omit `new_path` and `new_line`.

Verify the draft anchored correctly:
```bash
... | jq '{id: .id, old_line: .position.old_line, new_line: .position.new_line}'
```

If the response shows `null` for line fields that should be set, the old/new line calculation is wrong. Debug the hunk header offset calculation rather than falling back to a general comment; a misanchored comment is worse than a correctly diagnosed error. If the position still cannot be resolved after two attempts, report the problematic finding to the user and ask how to proceed.

---

## Code suggestion format

If the comment contains a suggestion block, it is already formatted correctly by `/sr-create-review-report`. Post it as-is.

Suggestions are only valid on line-level draft notes, not on general draft notes.

---

## Completion

After all draft notes are created, report how many were created, how many were skipped, and provide the MR URL. Remind the user to review the drafts in the GitLab UI and submit the review when ready.
