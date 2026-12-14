# Security policy

KubeRight is a release candidate and has no production-supported release line. A version is supported only when a signed release explicitly says so.

## Reporting a vulnerability

Do not open a public issue for a suspected vulnerability. Use the repository's private [GitHub security advisory form](https://github.com/krishnamanaiducloud/kuberight/security/advisories/new). Include the affected commit or tag, deployment mode, reproduction steps, impact, and a proposed mitigation if available. Do not include credentials, cluster data, or personal data. No response-time SLA is offered.

## Security model and trust boundary

- KubeRight has **no in-app sign-in or API authorization**. Its API and dashboard are unauthenticated. The application does not validate bearer tokens, OIDC sessions, forwarded identity headers, Kubernetes `TokenReview`, or `SubjectAccessReview`; credentials supplied by a caller do not establish identity.
- Treat every reachable instance as publicly accessible to callers on its network path. Do not expose the Service directly to an untrusted network. Restrict ingress at a trusted gateway, firewall, or equivalent network boundary, and use TLS there. A gateway that authenticates users must strip untrusted identity headers; KubeRight does not consume those headers or enforce per-user authorization.
- The chart's default ingress NetworkPolicy denies pod ingress peers. This is a network control, not application authentication. Review the rendered policy and any Service, Route, Ingress, gateway, or cluster-specific policy before deployment. The OpenShift profile's Route has not been validated on a live OpenShift cluster as of 2026-12-13.
- `/healthz`, `/readyz`, `/metrics`, dashboard assets, and API routes are unauthenticated. Keep metrics on a trusted network; optional recommendation metrics can expose workload labels and resource values.
- The Kubernetes ServiceAccount is intended for read-only inventory and discovery. `operationMode` supports `observe` and `recommend`, both read-only. Workload mutation/apply mode was removed. Review the chart RBAC for the selected scope; namespace scope is preferable when sufficient. Do not add write permissions to make recommendations work.
- The chart applies container hardening defaults including non-root execution, dropped capabilities, `RuntimeDefault` seccomp, a read-only root filesystem, and resource limits. Validate these against the selected cluster and profile.
- The release workflow contains tests, vulnerability checks, secret scanning, image scans, SBOM generation, architecture checks, signing, and attestations. These are evidence only when a successful workflow run exists for the exact reviewed revision and published artifacts.

## Operator responsibilities

- Use image digests from a verified release; a mutable or locally built tag is not release evidence.
- Place the application behind a trusted access boundary before exposing it beyond an isolated development network. Confirm unauthenticated routes cannot be reached around the gateway, including from other namespaces and through alternate Services or Routes.
- Grant only the Kubernetes read permissions required by the chosen chart scope. Verify with `kubectl auth can-i` that the ServiceAccount cannot patch, update, or delete workloads, evict pods, or read Secrets.
- Restrict `/metrics`, since optional recommendation metrics may carry workload labels and sizing data. Review Prometheus scrape reachability and NetworkPolicy changes.
- Configure and test egress for the Kubernetes API, Prometheus, PostgreSQL, DNS, and any enabled integrations. Do not assume the default ingress policy restricts egress.
- Store database, Git-provider, webhook, and registry credentials in Kubernetes Secrets or an external secret manager. Never commit credentials to values files or incident reports.
- Use separate PostgreSQL migration and serving credentials where possible. Rehearse backup and restore; Helm rollback does not reverse database schema migrations.
- Review [known limitations](docs/known-limitations.md), particularly lack of in-app access control, external TLS/access-control responsibility, single-cluster scope, audit-storage boundaries, and unverified platform environments.

## Release security status

The Dec 13, 2026 local candidate validation recorded zero HIGH/CRITICAL Trivy findings for locally built images and no Grype findings; `govulncheck`, `pip-audit`, `npm audit`, and repository-history Gitleaks checks also passed. Those are local checks, not a reviewed hosted CI run or an independent security assessment. External penetration testing, live verification of gateway/network restrictions, and a live OpenShift deployment remain outstanding. See [production readiness](docs/PRODUCTION-READINESS.md), [validation evidence](docs/VALIDATION-EVIDENCE.md), and [release status](docs/RELEASE-STATUS.md) for dated scope and limitations.
