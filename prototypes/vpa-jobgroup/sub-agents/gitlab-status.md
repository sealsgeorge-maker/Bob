# GitLab status — VPA-JobGroup PoC

Self-managed GitLab is installed on the `gvisor-test` GKE cluster and a demo
project (`root/vpa-poc-demo`) is bootstrapped with a `stress` CI job and a
project-scoped runner registration.

## Cluster footprint

- kube context: `gke_iwiedler-027904eb_us-east1_gvisor-test`
- namespace: `gitlab`
- helm release: `gitlab` (chart `/Users/igor/code/charts/gitlab` @ **9.4.0**)
- values file: `helm/gitlab-values.yaml`

Components actually installed (everything else disabled in values):
- webservice (1 replica) + workhorse sidecar
- sidekiq (all-in-1, 1 replica)
- gitaly (1 replica, 1Gi PVC)
- toolbox (used to mint the bootstrap PAT)
- gitlab-shell, gitlab-exporter
- postgresql 1 replica, 1Gi PVC
- redis master 1 replica, 1Gi PVC
- minio (default object storage, 10Gi PVC)

Disabled: ingress / nginx-ingress, registry, kas, pages, mailroom, prometheus,
gitlab-runner sub-chart, certmanager, smartcard, grafana, praefect.

## Access

- **In-cluster URL** (what the runner will use): \
  `http://gitlab-webservice-default.gitlab.svc.cluster.local:8181` \
  (also written to `.cache/gitlab-internal-url`)
- **From your laptop**: \
  `kubectl --context gke_iwiedler-027904eb_us-east1_gvisor-test -n gitlab port-forward svc/gitlab-webservice-default 8181:8181` \
  then browse to <http://localhost:8181>
- **Login**: `root` / `cat .cache/root-password`

## Cached state (all gitignored, mode 0600 where secret)

| File | Contents |
|---|---|
| `.cache/root-password` | initial root password from `gitlab-gitlab-initial-root-password` secret |
| `.cache/root-pat` | personal access token (`vpa-poc-bootstrap`, scopes api/repo/sudo, 90d) |
| `.cache/project-id` | numeric ID of `root/vpa-poc-demo` (currently `1`) |
| `.cache/runner-token` | project-scoped runner auth token, tag `vpa-poc` |
| `.cache/gitlab-internal-url` | the in-cluster URL above |

## Demo project

- path: `root/vpa-poc-demo` (visibility `internal`, default branch `main`)
- pipeline file: `.gitlab-ci.yml` pushed from `ci-fixtures/.gitlab-ci.yml`
- the only job, `stress`, runs `polinux/stress` with
  `--cpu 1 --vm 1 --vm-bytes 256M --timeout 60s` and is gated on the `vpa-poc` tag.

## Scripts (all idempotent)

| Script | Purpose |
|---|---|
| `scripts/30-gitlab.sh` | `helm upgrade --install`; waits for webservice/toolbox/sidekiq rollout; writes `.cache/root-password` + `.cache/gitlab-internal-url` |
| `scripts/40-bootstrap-project.sh` | port-forward + REST API: mints PAT via toolbox `gitlab-rails runner`, creates project, pushes `.gitlab-ci.yml`, registers project-scoped runner |
| `scripts/45-trigger-job.sh` | port-forward + REST API: creates a pipeline on `main`, prints `{pipeline_id, job_id, job_status, pod}` JSON |

Verified end-to-end: `45-trigger-job.sh` returned `pipeline_id=3 job_id=3
status=pending`. The job sits pending because the runner is not installed yet
(expected — that comes next in the parent plan).

## Quirks / notes for the parent

1. **`gitlabVersion` pinned to `v17.5.0`.** Chart 9.4.0 ships with
   `appVersion: master`, but the master images contain a gomplate version
   incompatible with the chart's `workhorse-config.toml.tpl`
   (`slice` builtin behaviour changed; workhorse crashed with
   *"cannot index slice/array with type string"*). Pinning
   `global.gitlabVersion: v17.5.0` in `helm/gitlab-values.yaml` resolves it.
   If you bump this later, also wipe Postgres' PVC — master's schema is ahead
   of v17.5 and downgrading triggers `incompatible marshal file format`.

2. **Chart.lock had a merge conflict** in
   `/Users/igor/code/charts/gitlab/Chart.lock`. We resolved it (kept the
   "Updated upstream" side) so `helm template` could parse it. Backup at
   `Chart.lock.bak`. Re-running `helm dep update` upstream will regenerate it.

3. **Minio at 1Gi crashed with "disk path full"** (its free-space heuristic
   needs more headroom than 1Gi). Bumped to 10Gi in the values file.

4. **First install runs ~2800 DB migrations** and takes ~3 minutes after pods
   are scheduled. The script's rollout-status waits already cover this; just
   be patient. If `gitlab-webservice-default` keeps crashing past 5 minutes,
   check `kubectl logs -n gitlab gitlab-migrations-* --tail=50` first.

5. **Certmanager values key.** The chart aliases the dependency `cert-manager`
   to `certmanager`, but its schema doesn't accept `install:`. The chart wires
   a top-level `installCertmanager: true|false` instead — that's what we set.

6. **Runner registration** uses the modern `POST /user/runners` endpoint with
   `runner_type=project_type` (registration tokens are deprecated). The token
   only comes back once, so on re-run the script verifies the cached token via
   `POST /runners/verify`; if invalid it deletes the existing registration and
   recreates it.

7. **Idempotency edge case (cosmetic)**: `40-bootstrap-project.sh` may issue a
   no-op `PUT` to `.gitlab-ci.yml` on re-run because GitLab and our base64 of
   the same content sometimes differ in trailing-newline handling. It's a
   harmless extra commit, not a failure.

8. **Helm + StatefulSet PVC resizes**: don't change `gitlab.gitaly.persistence.size`
   or postgres PVC size after the first install — `helm upgrade` will fail
   with `Forbidden: updates to statefulset spec ... are forbidden`. Edit
   the value file *before* the first install, or `helm uninstall && delete pvc`.

## What's next (for the parent)

- Install gitlab-runner (separate sub-task) using
  `cat .cache/runner-token` and `cat .cache/gitlab-internal-url`.
- Once the runner is up, re-run `scripts/45-trigger-job.sh` and watch a CI pod
  appear in `gitlab-ci` (`kctx -n gitlab-ci get pods -l job_id=<id>`).
