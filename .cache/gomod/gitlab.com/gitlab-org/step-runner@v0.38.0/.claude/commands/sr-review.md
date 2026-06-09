Conduct a full code review of Step Runner changes and post approved findings to the MR.

This is porcelain — it orchestrates two plumbing commands in sequence:

1. Run `/sr-create-review-report` — analyze the diff, apply the quality rubric, walk through the approval loop with the user, and write the finalized review report.
2. Run `/sr-submit-review-report` — read the finalized report and post each approved finding to the GitLab MR.

Run both steps. If the user declines to post after step 1 (e.g. wants to address findings first or treat it as informational), stop after step 1.
