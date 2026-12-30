# Security review for kuberight 0.1.0-rc.17.1

Automated release evidence review on December 30, 2026. Recheck by January 28, 2027. No human attestation or suppression is implied. Original reports and CycloneDX inventories are retained in local release evidence.

## prod2

Manifest `sha256:2e0ec5b640f20ded8c40c87e21b9e329f7ed6f27f8483392f94e58fbbd199e51`. Trivy 0.77.0 at 2026-12-30T12:38:05.534120935-06:00 with database 2026-12-29T19:07:49.010187878Z found [0, 0, 0] (vulnerability, misconfiguration, secret). Grype 0.124.0 at 2026-12-30T12:38:10.748181522-06:00 with database 2026-12-30T06:20:26Z reported [0, 0, 0] (image, SBOM, all layers). CycloneDX has 1006 components.

## Chart and source checks

Unfiltered Trivy chart findings include KSV-0125. KSV-0125 flags the publisher’s Docker Hub repository. The release procedure requires checking the manifest against the published Cosign key. No trust list or scanner defaults were changed.

Unfiltered history scanning flags two earlier synthetic webhook and forecast test fixtures, identified in the repository’s existing test fixture configuration. The current source scan is clean with default Gitleaks rules. The lockfile updates minimatch and the full npm audit passes.
