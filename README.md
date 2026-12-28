# Qubership observability

This repository holds the work that spans the Qubership observability components (Monitoring, Logging, Tracing, and
Profiling) rather than belonging to one of them: architecture decisions, research, and tools. Each component lives in a
repository of its own, such as
[qubership-monitoring-operator](https://github.com/Netcracker/qubership-monitoring-operator) and
[qubership-logging-operator](https://github.com/Netcracker/qubership-logging-operator).

## Contents

| Path | What it holds |
| --- | --- |
| [docs/adr/](docs/adr/) | Architecture decisions that apply across the observability components: OpenTelemetry as the telemetry format, data volume, log deduplication, trace sampling, and others |
| [researches/](researches/) | Studies and proofs of concept, such as [frontend real-user monitoring](researches/frontend-rum/README.md) |
| [tools/release-radar/](tools/release-radar/README.md) | A scheduled report of what is ready to release across the components, kept as one tracking issue per application |
| [fleet-manager/](fleet-manager/README.md) | Fleet Manager: checks how observability is configured across Kubernetes clusters and shows the result in one HTML report |

## Modules

A module is one directory that holds everything its build needs: sources, tests, documentation, and its own
`README.md`. Nothing outside the directory is required to build it, so modules in different languages sit side by side.

- Its workflows are in `.github/workflows/`, named after the module, and run only when files under its directory or the
  workflow itself change.
- Its release tags carry the directory as a prefix, such as `fleet-manager/v0.1.0`, so each module is released on its
  own. A Go module in a subdirectory requires this form.

## Contributing

Read the [contribution guide](CONTRIBUTING.md) and the [code of conduct](CODE-OF-CONDUCT.md). Commit messages and pull
request titles follow [Conventional Commits](https://www.conventionalcommits.org/).

## License

[Apache License 2.0](LICENSE).
