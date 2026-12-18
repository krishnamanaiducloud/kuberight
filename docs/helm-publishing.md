# Publishing the KubeRight Helm chart

The public catalog is [Artifact Hub](https://artifacthub.io/). The chart and
its Artifact Hub repository metadata are stored as OCI artifacts in Docker Hub,
following Artifact Hub's [Helm OCI repository instructions](https://artifacthub.io/docs/topics/repositories/helm-charts/).
The chart OCI reference is:

```text
oci://registry-1.docker.io/mohankrishna999/kuberight
```

Artifact Hub is an index/catalog, not a chart registry. The OCI registry stores
the chart and application image. Add one Artifact Hub repository for this OCI
chart, using the exact OCI reference above. A chart upload alone does not make
the package appear in the catalog until that repository is registered and
processed.

## Release requirements

The release workflow packages and signs the chart, blocks publication if
Trivy or Grype finds any vulnerability in either supported image architecture,
publishes the verified image, and pushes the same chart archive to the OCI
repository. It runs only for a version tag whose commit is reachable from
`main`. Direct chart uploads bypass the signed-release and no-vulnerability
gates and must not be used for a release.

1. Use the repository release workflow and a semver tag that matches
   `appVersion` and the dashboard version. Set the chart's own semver in
   `Chart.yaml` and keep it different from the image tag: Docker Hub stores
   both artifacts under `mohankrishna999/kuberight`, where an equal tag would
   replace the image with the chart or vice versa. The release workflow
   requires the tagged commit to be reachable from `main`.
2. Run the release quality gates before publishing. Build the production image
   for `linux/amd64` and `linux/arm64`; scan every OS and application package
   with Trivy at all severities and Grype through `negligible`. **Do not publish
   when either scanner reports a vulnerability.** Include SBOMs, verify
   signatures and chart checksum, and smoke test the production image.
3. Run `helm lint --strict`, package the chart with its chart version and the
   image release as `appVersion`, render all supported profiles, and inspect the package contents
   (`README.md`, `LICENSE`, profiles, and dashboards must be present).
4. Authenticate to Docker Hub through the release environment's scoped secret.
   Do not place a token in source control, logs, command arguments, or a local
   example file.
5. Add/register the OCI repository in the Artifact Hub account after the first
   chart push. Copy the repository's own ID into
   `docs/metadata/artifacthub-repo.yml`; do not use an ID from another project.
6. Merge that metadata change to `main`, then run the **Publish Artifact Hub
   verification metadata** workflow. It pushes the `artifacthub.io` OCI tag
   with the required Artifact Hub media type and pulls it back for a byte-for-
   byte check. The Verified Publisher badge appears after Artifact Hub's next
   successful processing run.
7. Pull the chart back from OCI, verify chart/app versions and SHA-256, render
   it, and confirm the package is indexed with the expected README, license,
   image, and links.

Current candidate package coordinates are chart `0.1.0-rc.14.1` and app
`0.1.0-rc.14`; the package is local-only until reviewed and published by the
trusted release workflow. Keep RC13 notes below as historical evidence.

Example chart package/push commands (run only after the release gate passes):

```sh
CHART_VERSION=0.1.0-rc.14.1
APP_VERSION=0.1.0-rc.14
helm lint --strict charts/kuberight
helm package charts/kuberight --version "$CHART_VERSION" --app-version "$APP_VERSION" \
  --destination release-chart
sha256sum "release-chart/kuberight-${CHART_VERSION}.tgz" \
  > "release-chart/kuberight-${CHART_VERSION}.tgz.sha256"
helm push "release-chart/kuberight-${CHART_VERSION}.tgz" \
  oci://registry-1.docker.io/mohankrishna999

# Publish OCI repository metadata after ORAS is installed and registry auth is set.
# The layer filename must be at the repository root, so run it from docs/metadata:
cd docs/metadata
oras push registry-1.docker.io/mohankrishna999/kuberight:artifacthub.io \
  --config /dev/null:application/vnd.cncf.artifacthub.config.v1+yaml \
  artifacthub-repo.yml:application/vnd.cncf.artifacthub.repository-metadata.layer.v1.yaml
```

The Artifact Hub repository ID is assigned only after the repository is added
to the owning account. It is not the Docker Hub account ID, GitHub repository
ID, or the ID of another Artifact Hub repository.

## Current disposition

The checked-in chart version is `0.1.0-rc.13.1`; its `appVersion` is
`0.1.0-rc.13`. RC.12 was not published because the hosted release quality
gate failed in a mobile browser contract test. RC.13 passed hosted quality
gates, but the release publisher stopped at Docker Hub login because its
GitHub environment lacks `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`.

The tagged RC.13 source was then built on WSL. Production and debug multi-arch
images were scanned with Trivy at all severities and Grype with zero findings
on amd64 and arm64; SPDX SBOMs were generated and all four variants passed
`/healthz` and `/readyz` smoke checks. The images were published with digests
`sha256:cd285bf8ce648d07e692dbc737ad06b306e00e80e2a0c5b6db27c43fb428875c`
and `sha256:69ea12a4724eac05167af9c3da8320e7ee363869a23d5bbc6f5f9917b99fc3f1`.
Chart `0.1.0-rc.13.1` passed strict Helm lint and is published at OCI digest
`sha256:85e08241f3e29bc50cb4a3ac74410626ed3bb00fe97484ea93b397fd2c9a8fff`.
It was pulled back and byte-compared with the WSL package. WSL did not produce
the GitHub Actions keyless release signature.

KubeRight's OCI repository is registered with Artifact Hub ID
`5f8a019b-c5aa-480b-b2e9-53756846a757`. Metadata was pushed at OCI digest
`sha256:a44ba16fa9c46ed1234debf0901d2630a7ad090e2ff1b10f0c693be570454e82`;
the root `artifacthub-repo.yml` layer was pulled back and byte-compared. Its
Verified Publisher badge is pending Artifact Hub processing. Production
readiness is not established. Do not
describe the chart as production certified. Current known gaps and evidence
are linked from the
[chart README](../charts/kuberight/README.md) and
[validation evidence](VALIDATION-EVIDENCE.md). A publish must be tied to the
reviewed source commit, release pipeline, image digest, and vulnerability
reports for that exact commit.
