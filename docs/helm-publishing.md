# Publishing the KubeRight Helm chart

[Artifact Hub](https://artifacthub.io/packages/helm/kuberight/kuberight) indexes
the existing Docker Hub repository `oci://registry-1.docker.io/mohankrishna999/kuberight`.
Keep the repository URL and its assigned ID together. A second registration
would create a different identity.

## Choose the correct version

| Artifact | Example tag | Purpose |
| --- | --- | --- |
| Application | `0.1.0-rc.13` | Container image used by workloads |
| Helm chart | `0.1.0-rc.13.1` | Package installed by Helm |
| Debug or rebuild image | `0.1.0-rc.13-debug`, `0.1.0-rc.13-build.60d1e67` | Container images only |
| Repository metadata | `artifacthub.io` | Ownership and indexing rules |
| Metadata snapshot | `0.0.0-artifacthub.1` | Versioned copy of the same metadata manifest |

Helm and Docker use the same tag namespace. Keep the release tag aligned
with the application and dashboard. Append a positive revision to the RC
number for the chart version. Never reuse a published tag for another
artifact. A stable release requires a separately reviewed version scheme
and catalog filter before publication.

Tag releases require the reviewed source on `main` and the existing release
workflow. Retain its image scans, SBOMs, signatures, tests and checksum checks.
Require zero findings from Trivy and Grype on both Linux architectures.
Publish the exact signed chart bytes. A rebuild can change the archive
checksum. Do not overwrite an existing release to repair catalog metadata.

## Verify the published package

Use Helm 3.8 or newer and a clean temporary directory. No cluster is required.

```bash
set -euo pipefail
repo=registry-1.docker.io/mohankrishna999/kuberight
work=$(mktemp -d)
helm pull "oci://$repo" --version 0.1.0-rc.13.1 --destination "$work"
chart="$work/kuberight-0.1.0-rc.13.1.tgz"
echo "bda8400c3c02639effdd3b8da04cf83c36ddcd39e061442cb44222e6c465c33f  $chart" | sha256sum -c -
helm show chart "$chart"
helm template kuberight "$chart" --kube-version 1.37.0 > "$work/rendered.yaml"
grep -F 'docker.io/mohankrishna999/kuberight:0.1.0-rc.13"' "$work/rendered.yaml"
```

These hashes apply only to the published RC13 chart. Its OCI manifest digest
is `sha256:85e08241f3e29bc50cb4a3ac74410626ed3bb00fe97484ea93b397fd2c9a8fff`.

## Prevent tracking errors

Artifact Hub treats semantic version tags in a Helm OCI repository as chart
candidates. Image indexes contain no Helm chart layer, so an unfiltered
image produces `layer not found`. The [metadata rules](metadata/artifacthub-repo.yml)
match the package name and anchored version expressions. A broad match can
remove real chart versions from the catalog. Only exclude confirmed
non-chart tags. Inspect unexpected tags with `oras manifest fetch` before
changing the rules. Investigate any real broken chart separately.

Run these checks before updating metadata. The tests check the repository ID,
the historical image tags, the current app and chart, and retained revisions.

```bash
go test -mod=readonly -count=1 ./scripts/artifacthub
helm lint --strict charts/kuberight
bash scripts/render-manifests.sh --check
```

The manual metadata workflow publishes from `docs/metadata` so the layer's
title is exactly `artifacthub-repo.yml`. Authenticate through scoped registry
credentials. Preserve the repository ID. Do not add credentials to this file.
Pull it back with ORAS and compare against the reviewed source.

```bash
repo=registry-1.docker.io/mohankrishna999/kuberight
work=$(mktemp -d)
oras pull "$repo:artifacthub.io" --output "$work"
cmp docs/metadata/artifacthub-repo.yml "$work/artifacthub-repo.yml"
```

[Artifact Hub's tracker](https://github.com/artifacthub/hub/blob/v1.26.0/internal/repo/manager.go#L639-L645)
hashes the semantic version list before reading metadata. Replacing the
`artifacthub.io` tag alone can leave the previous log visible. For a standalone
metadata correction, first verify the current metadata by digest and byte
comparison. A new, unused `0.0.0-artifacthub.N` snapshot of that same manifest
allows the tracker to detect the change. Verify the rule excludes the new
snapshot before tagging it. Never create a fake chart or change an image tag.
For rollback, restore the prior reviewed metadata by digest, check its rules
against all live tags including any snapshots, and verify the next scan.

## Verify the catalog

After the next tracking cycle, check the public record and the package separately.

```bash
curl -fsS 'https://artifacthub.io/api/v1/repositories/search?name=kuberight' |
  jq -e '.[] | select(.repository_id == "5f8a019b-c5aa-480b-b2e9-53756846a757") |
    {verified_publisher, last_tracking_ts, last_tracking_errors, digest}'
curl -fsS 'https://artifacthub.io/api/v1/packages/helm/kuberight/kuberight' |
  jq '{version, app_version, verified: .repository.verified_publisher, security_report_summary}'
```

Require a fresh tracking timestamp, no tracking errors, the expected chart and
app versions, and Verified Publisher. Review security results independently.
The badge verifies control of the repository. It does not certify image safety.
See the [OCI instructions](https://artifacthub.io/docs/topics/repositories/helm-charts/#oci-support)
and [ignore rule format](https://github.com/artifacthub/hub/blob/v1.26.0/docs/metadata/artifacthub-repo.yml#L29-L47).
