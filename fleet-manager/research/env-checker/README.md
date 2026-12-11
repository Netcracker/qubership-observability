# Fleet Manager and Qubership Environment Checker

This study compares Fleet Manager, as the [PRD](../../docs/PRD.md) and the [architecture](../../docs/Architecture.md)
describe it, with [Qubership Environment Checker](https://github.com/Netcracker/qubership-env-checker) (env-checker).
The question is whether Fleet Manager should be built on env-checker instead of as a binary of its own. Both tools read
a Kubernetes cluster and produce a report, so the overlap had to be measured rather than assumed. The decision based on
this study is [ADR-0006](../../docs/adr/0006-standalone-binary-not-env-checker.md).

The study ran on December 1, 2026, with [env-checker at `05ed051`][env-checker-revision]
(`v1.0.3-209-g05ed051`) and the image
`ghcr.io/netcracker/qubership-env-checker@sha256:879351ace07fcb0394b2b0296915d29e0ff6d722f12920976ec7835969224876`. The
experiments used Docker and a throwaway kind cluster on a Linux host.

It assumes two facts that the public repository does not show: env-checker is installed in the clusters Fleet Manager
targets, and some notebooks that check observability components already exist for it.

## 1. Positioning

env-checker is a runner for checks that its users write. It ships JupyterLab in an image, and a Helm chart that installs
the image in a cluster; the installer binds the `view` ClusterRole to its service account by hand. A check is a Python
notebook: `run.sh` fetches it from Git, runs it with papermill, and turns its output into reports. The public repository
contains test notebooks only; the checks a team runs come from the Git repository that the team configures.

Fleet Manager is a set of checks for one domain, with the code that runs them. Its content is the
[check catalog](../telemetry-checks/2026-11-13/catalog.md) of about 90 checks of Monitoring, Logging, Tracing, and
Profiling configuration, the discovery of installed components, the separation of a disabled setting from a read that
failed, and a report that compares clusters.

| | env-checker | Fleet Manager |
| --- | --- | --- |
| What it provides | Running, scheduling, and storing the results of any check | Observability checks, discovery, and the report |
| Checks it ships | None in the public repository | The catalog |
| What a team adds | The checks | Nothing; extra rules from files come later |

The overlap is in running checks and storing results. The catalog, discovery, and the report have to be written on
either platform. The existing observability notebooks are input for the catalog on either platform.

## 2. Deployment and user experience

### 2.1 A colleague runs a check from a laptop

This is the MVP scenario: someone with access to a cluster runs the check and sends back an HTML file.

env-checker has no documented local mode, but nothing in its code needs a cluster. Cluster access goes through
`kubectl`, which reads `KUBECONFIG` when it is set. Run from a laptop with Docker, the image did the following:

| Run | Result |
| --- | --- |
| `run.sh` on the test notebook, no cluster | PDF, HTML, JSON, and `result.yaml` written |
| A notebook that calls `kubectl get ns`, with a kubeconfig mounted and `KUBECONFIG` set, against kind | `result: "True"`, rows in the HTML report |
| The same read through the Python `kubernetes` client | Works; the client is in the image |
| JupyterLab started locally with the chart's settings (UID 1000, an empty volume on `/home/jovyan`) | Starts; `403` without the token, `200` with it; the terminal reaches the cluster |
| JupyterLab started with the image's defaults | Fails: `cp: cannot stat '/home/jovyan/./.jupyter/jupyter_notebook_config.py': Permission denied` |

What the colleague needs:

| | env-checker | Fleet Manager |
| --- | --- | --- |
| Software | Docker, and a 3.54 GB image (amd64 and arm64) | One executable |
| Command | `docker run` with the kubeconfig and an output folder mounted, then `run.sh` | `fleet-manager collect`, then `render` |
| A kubeconfig that names certificate files by path | Fails inside the container: `unable to read certificate-authority /Users/...`. A wrapper script can flatten it with `kubectl config view --minify --flatten` | Works |
| A kubeconfig that signs in through an exec plugin (kubelogin, OIDC, cloud CLIs) | Fails: `exec: executable kubelogin not found`. A wrapper can get a token on the host and pass it in; a browser sign-in inside the container does not work | Works: the plugin runs on the host |
| A cluster on `127.0.0.1` (kind, minikube) | Needs `--network host`, which behaves differently on macOS | Works |
| Output files on a Linux host | Owned by UID 1000 | Owned by the user |

In CI, the two are equal: the image is the job's container, the kubeconfig comes from a CI secret, and the report is a
job artifact. The image is pulled once per runner and cached.

### 2.2 An agent in each cluster

With env-checker installed in each cluster, its production mode already runs a Job or a CronJob with
`ENVIRONMENT_CHECKER_JOB_COMMAND`, fetches notebooks from Git (`--git`), uploads results to S3 (`-r s3`), and pushes
three gauges to Prometheus through remote write (`envchecker_solution_correctness_status`, `_last_run`,
`_last_duration`). This is Fleet Manager's
[deployment variant 7.3](../../docs/Architecture.md#73-collect-runs-as-a-job-in-each-cluster), already rolled out.
Fleet Manager on its own would need a chart and a rollout for the same result.

A notebook updated in Git reaches every cluster at the next run, with no redeployment.

### 2.3 Checking many clusters from outside

| | env-checker | Fleet Manager |
| --- | --- | --- |
| How | One instance with a kubeconfig per cluster; a composite YAML runs the same notebook once per context | An orchestrator starts one `collect` per cluster ([ADR-0003](../../docs/adr/0003-one-cluster-per-process.md)) |
| Parallel runs | None: `run.sh` runs the composite file in order | One process per cluster, as many as the orchestrator allows |
| Failure of one cluster | Recorded in `result.yaml`; the run goes on | Isolated in its own process |
| Resume | None | Clusters without a result file |
| Credentials | All kubeconfigs in one pod, visible to every user of its UI (section 3) | One cluster's credentials per process |

## 3. Authentication and authorization

### Access to the cluster

| Method | env-checker | Fleet Manager |
| --- | --- | --- |
| The service account of its own Pod | Yes, the default in the chart | Yes, in-cluster mode |
| A kubeconfig with a token or embedded certificates | Yes, mounted into the Pod or container | Yes |
| A kubeconfig with an exec plugin or OIDC sign-in | No (section 2.1) | Yes |
| Impersonation | Only by writing it into the notebook | `--as`, `--as-group` |

env-checker's installation guide has the installer bind the `view` ClusterRole to the service account `env-checker-sa`;
the chart itself creates no role or binding. `view` grants no access to `nodes`, and it covers a custom resource
only when the operator ships a ClusterRole labeled for aggregation into `view`. The MVP checks read `nodes`,
`platformmonitorings`, `loggingservices`, `prometheuses`, `vmagents`, `vmsingles`, and `podmonitors`
([design, section 7](../../docs/Design.md#7-first-checks)). Whatever runs the checks under env-checker's service account
needs a ClusterRole for these reads bound to that account in every cluster; `fleet-manager rbac` prints one. This does
not depend on the language the checks are written in.

### Access to the tool and to the reports

env-checker runs one Jupyter Server; the image has no JupyterHub. Behind its OAuth2 proxy, which admits any user of
the Keycloak realm (`--email-domain=*`), every user shares one file system and one terminal, both running with the
service account's rights. A kubeconfig uploaded by one user can be read by every other. Without Keycloak, a single
token protects the UI. In production mode there is no UI, and the reports are in S3, readable with the bucket's
credentials.

Fleet Manager has no service: the report is a file, and whoever holds the file can read it. Access to the clusters
stays with the person or the job that runs `collect`.

## 4. Reports

### One cluster

env-checker produces, for each notebook:

- a PDF of the executed notebook, on by default;
- an HTML table built from the rows a notebook records, with a cell colored by its first word (`ok`, `good`,
  `passed`, `error`, `failed`, `NONE`); for the test notebook the file is 725 bytes;
- a JSON file with the same rows;
- with `jupyter nbconvert --no-input`, which the image has, a self-contained HTML of the executed notebook without code
  (277 KB for the test notebook).

A notebook can write any file to its output folder, and Jinja2 is in the image, so a notebook can render Fleet
Manager's report template as well. The platform does not limit the report. The report's content does not come with
the platform either: evidence per check, limitations shown apart from states, and the check card are written in both
cases.

The study compared env-checker with the prototype that became Fleet Manager's
[report template](../../web/report.html). For each check, it showed the state, the
Kubernetes object and field behind it, the rule, a `kubectl` command, and what could not be read.

### A fleet of clusters

env-checker uploads one ZIP per notebook run to S3 under
`{cloud_name}/{initiator}/{date}/{scope}{env}{report_name}_{timestamp}.zip`. The `cloud_name` prefix is not the chart's
`CLOUD_NAME` value: `get_cloud_name()` takes the chart value `CLOUD_PUBLIC_HOST`, drops a leading `apps.`, and keeps the
first DNS label. Two clusters whose public hosts share that label write under one prefix. A notebook adds its own files
to the ZIP by listing them in a `custom_reports` scrap. The Prometheus gauges give a pass or fail per cluster and
notebook, which a Grafana panel can show. No component builds one report from the zips of many clusters; the HTML and
JSON generators merge rows only within one run.

Fleet Manager's `render` builds one report from many result files, grouped by cluster
([PRD, US-3](../../docs/PRD.md#us-3-compare-installations-in-the-report)). Something has to collect those files first:
an orchestrator, or a job that reads them from S3.

Neither tool knows which clusters should have reported. A report that shows a missing cluster needs a list of expected
clusters from outside both.

## 5. Rule engine: Rego or Python

Building on env-checker means writing the checks in Python, because a notebook runs Python. To measure what that
changes, the Rego rules for LOG-001, MON-050, and TRC-009 from [T001](../../docs/tasks/T001-rego-feasibility.md) and
their libraries were ported to Python. Section 8 describes the measurements.

Both versions ran over 625 snapshots: 46 from the repository (37 rendered-chart fixtures, four captured snapshots, two
TRC-009 variants, and three where every read is denied, unsupported, or failed) and 579 made by removing fields,
setting them to `null` or empty, breaking selectors, and writing unusual YAML.

### Size and speed

Non-blank lines without comments and docstrings, counted before the T001 fixes.

| | Rego | Python |
| --- | --- | --- |
| LOG-001 | 49 | 38 |
| MON-050 | 112 | 105 |
| TRC-009 | 119 | 151 |
| Shared libraries | 222 | 193 |
| Tests | 157, including checks outside the three | 178 |

TRC-009 is longer in Python by an 11-line YAML 1.2 loader and a 9-line helper that reports conflicting values. The
tests took 0.27 s with `opa test` and 0.35 s with `unittest`. One evaluation of the three checks on the `vm-backend`
snapshot took 16.6 ms in OPA (`opa bench`) and 11.9 ms in Python, each from a single run.

The line counts, the timings, and the 15 and 53 wrong results below were measured on the rules as T001's result left
them.

### Results

On the 46 snapshots from the repository, the two versions agree on every field. On the edited snapshots:

- The first Python draft was wrong in 15 results, all fixed: a `KeyError` on `spec: null`; `.get("items") or []`,
  which turned a malformed read into a definite result; two different `--config` values, of which the first was taken
  silently where Rego reports a conflict; PyYAML reading `on:` as a boolean and refusing a file with several
  documents; and an empty port name taken as a missing one.
- The Rego rules were wrong in 53 results. They are listed as defects D1 to D13 in
  [T001](../../docs/tasks/T001-rego-feasibility.md#defects-found-after-the-result), which also records their fixes;
  after the fixes, both versions agree on all 625 snapshots. The worst: MON-050 returned `ok` when the backend object
  had no `spec`, and a ServiceMonitor without a selector disappeared from the result.
- A review of the pull request found D16 to D23. Their fixes added 21 edited snapshots, and the two
  versions agree on all 646.

### What each language gives

| | Rego | Python |
| --- | --- | --- |
| A missing or `null` field | Makes the expression undefined; no code needed, but an undefined helper can skip a check silently (D1, D3, D9) | Every access handles it in code; the first draft missed 15 cases |
| YAML | `yaml.unmarshal` parses as the collector does | PyYAML differs (YAML 1.1 booleans, one document); a loader is needed |
| Conflicting values | Reported by the engine | Code in each rule |
| Purity: no network, clock, or randomness | Enforced at compile time ([ADR-0002](../../docs/adr/0002-opa-rule-engine.md), R5) | Only by a lint on imports, an audit hook, or a sandboxed process; inside a notebook, by convention |
| Output order | Deterministic | Sets change order between processes; every rule has to sort |
| Branching logic | Several mutually exclusive rule bodies: the worst-entry logic of MON-050 is 14 lines | `if` and `return`: the same logic is 2 lines |
| Debugging | Print statements and `opa eval` | Tracebacks and a debugger |

The two languages take about the same effort for checks of this kind. Neither is safer by default: each fails on
missing data in its own way, and the differential test over edited snapshots found defects on both sides. That test is
worth keeping whatever the language.

## 6. Resources

| | env-checker | Fleet Manager |
| --- | --- | --- |
| In a cluster | A Pod with 100m CPU and 1 Gi memory requested, 1000m and 2 Gi limits, as a Deployment (UI), a Job, or a CronJob; three `emptyDir` volumes up to 512 Mi, 100 Mi, and 100 Mi ([env-checker sizing](https://github.com/Netcracker/qubership-env-checker/blob/05ed051a4baeeea7dcfccc8ee4aa1fe6beda99be/docs/HardwareEstimationAndSizing.md)). With env-checker already installed, a check adds no Pod | A process that holds one snapshot: 2.2 MB for all reads of the test cluster ([T001](../../docs/tasks/T001-rego-feasibility.md#result)). Memory and CPU are not measured yet |
| Outside a cluster | Docker and a 3.54 GB image | One executable; its size is not known yet |

## 7. Using both

With env-checker installed, Fleet Manager can run inside it without a change to either:

1. A notebook in the Git repository that env-checker fetches downloads the `fleet-manager` executable for the Pod's
   architecture, checks its SHA-256 sum, and runs `collect --cluster-name <name> -o cluster.json`, with a name unique to
   the cluster. A static Go executable copied into `/home/jovyan` ran in the image under a read-only root file system as
   UID 1000; the root file system itself cannot be written.
2. The notebook lists `cluster.json` in `custom_reports`, and env-checker uploads it to S3 with `-r s3`.
3. A job outside the clusters takes the newest `cluster.json` of each cluster name from S3, runs
   `fleet-manager render`, and publishes `fleet.html`.

The executable can come from a release URL or from the same Git repository as the notebooks. The env-checker chart has
no init containers or extra volumes, so the executable cannot be mounted without a chart change.

This needs, in each cluster: a cluster name unique across the fleet, a `CLOUD_PUBLIC_HOST` whose first label is unique
too, so that S3 prefixes do not mix, the ClusterRole from section 3, a shared S3 bucket, and network
access to wherever the executable comes from. Every cluster then holds write credentials to the shared bucket. A
person who wants a fresh result now still runs the executable from a laptop or CI.

## 8. How it was measured

The port used Python 3 and PyYAML. The Rego runs used OPA v1.23.0. A script counted nonblank lines, excluding comments
and docstrings. The speed comparison used `opa bench` and timed the same evaluation in Python.

The comparison evaluated both implementations on each of the 46 input snapshots and on 579 edits that removed fields,
set them to `null` or empty values, broke selectors, or included unusual YAML. The final run included 600 edits. The
script compared results field by field, and a second script grouped the differences by cause. Each comparison took
about 75 seconds, mostly in `opa eval`.

[env-checker-revision]: https://github.com/Netcracker/qubership-env-checker/tree/05ed051a4baeeea7dcfccc8ee4aa1fe6beda99be
