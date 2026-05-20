# Task: install GitLab on `gvisor-test` via Helm and bootstrap a test project

You are a sub-agent working under a parent that is prototyping VPA support in
gitlab-runner. Your job is to write **idempotent scripts** that get a working
self-managed GitLab instance running on the `gvisor-test` GKE cluster, then
bootstrap a test project with a `.gitlab-ci.yml` that we can use to trigger CI
jobs. Do NOT touch any code under `executors/`, `common/`, etc. — only files
under `prototypes/vpa-jobgroup/`.

## Context

- working dir: `/Users/igor/code/gitlab-runner/prototypes/vpa-jobgroup`
- shared helpers: `scripts/lib.sh` (already exists, source it in your scripts)
- kube context: `gke_iwiedler-027904eb_us-east1_gvisor-test` (already current)
- target namespace for GitLab: `gitlab` (env: `$GITLAB_NS`)
- target namespace for CI jobs: `gitlab-ci` (env: `$CI_NS`, already exists)
- target namespace for runner: `gitlab-runner` (env: `$RUNNER_NS`, already exists)
- Helm chart available locally at: `/Users/igor/code/charts/gitlab/` (do `helm dep update`)
- We do NOT want ingress / external TLS. The runner will reach GitLab via
  in-cluster DNS (`gitlab-webservice-default.gitlab.svc.cluster.local:8181`).
  Humans access GitLab via `kubectl port-forward`.
- The chart is heavy. Use a minimal values file: turn off observability,
  smartcard, mailroom, registry, pages, kas, gitlab-shell host keys (let it
  generate). One Postgres replica, one Redis, no HA. Use 1 Gi PVCs. Use `master`
  appVersion (it's the dev chart).

## Deliverables

Three idempotent scripts under `scripts/` and one values file under `helm/`:

1. **`scripts/30-gitlab.sh`** — installs/updates GitLab via Helm. Must:
   - `helm dep update` if needed
   - `helm upgrade --install` with the values file
   - wait for `gitlab-webservice-default` and `gitlab-toolbox` pods to be ready
     (rollout status; this can take 10+ minutes the first time)
   - print the in-cluster URL the runner will use
   - retrieve the `root` password from the secret `gitlab-gitlab-initial-root-password`
     and write it to `.cache/root-password` (gitignored), so subsequent steps can
     re-read without re-fetching

2. **`helm/gitlab-values.yaml`** — minimal values file. Pin the chart version we
   use (`/Users/igor/code/charts/gitlab` Chart.yaml says `9.4.0`). Disable as
   much as possible; we just need: webservice + sidekiq + gitaly + postgres +
   redis + toolbox + minio (default object storage). Set
   `global.hosts.domain: vpa-poc.local` and `global.hosts.https: false`. Set
   `global.ingress.enabled: false`.

3. **`scripts/40-bootstrap-project.sh`** — uses the GitLab REST API (via
   port-forward to the webservice service on a random local port) to:
   - create a personal access token for `root` (use the toolbox `gitlab-rails runner` if direct API doesn't allow it on first boot)
   - create a project named `vpa-poc-demo` in the `root` namespace
   - push a `.gitlab-ci.yml` that runs a job named `stress` which produces
     deterministic CPU+RAM load (use `polinux/stress` image: `stress --cpu 1 --vm 1 --vm-bytes 256M --timeout 60s`).
     The fixture file lives in `ci-fixtures/.gitlab-ci.yml` — create it.
   - register a runner against the project (project-scoped) with tags
     `vpa-poc`, get the registration token, write it to `.cache/runner-token`
   - everything must be re-runnable without errors

4. **`scripts/45-trigger-job.sh`** — trigger a CI pipeline on the demo project
   via the API and wait for it to finish; print the resulting job ID and pod name.

## Constraints

- **Idempotency is critical.** Every script must be safe to re-run. Use `helm
  upgrade --install`, `kubectl apply`, GitLab API GETs before POSTs (or catch
  409 Conflict and continue), and write derived state to `.cache/` so re-runs
  don't have to re-derive.
- **Don't log secrets.** The root password and runner registration token must
  go to `.cache/` files (mode 0600), not stdout.
- **Use `kctx` and `hctx` from `scripts/lib.sh`** so the kube context is
  pinned. Don't depend on the user's current context.
- **Pin versions.** The chart version, runner registration token format,
  GitLab API version. No "latest" anywhere.
- Add a `.gitignore` to `prototypes/vpa-jobgroup/` covering `.cache/`,
  `terraform/.terraform/`, `terraform/*.tfstate*`, `*.log`.

## How you should work

You are running in the `gitlab` window of tmux session `vpa-poc`. The user is
watching this window. Be verbose: print what you're doing, what you're waiting
on, and time-stamp long operations. When something fails, capture the relevant
error to `/tmp/vpa-poc-gitlab-debug.log` and include the path in your failure
message so the parent can read it.

Start by surveying the chart values and writing `helm/gitlab-values.yaml`. Then
write `scripts/30-gitlab.sh`. Run it. Iterate until it works. Then write the
bootstrap script and run it. Then verify with `45-trigger-job.sh` that a
pipeline actually runs (note: the runner is NOT installed yet, so the job will
queue indefinitely — that's expected; just confirm the pipeline + job get
created).

When done, write a short status note to `sub-agents/gitlab-status.md` describing
what's installed, the URL, the location of the secrets, and any quirks.
