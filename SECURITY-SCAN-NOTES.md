# 0.1.0-rc.20.1 local candidate

The stress candidate is under local evaluation. No public certification is claimed. The KSV-0125 registry warning remains visible. Rescan the final immutable release image and verify both signatures before promotion. Installation examples target the candidate. Verify registry availability and the exact version on Artifact Hub before use.

# 0.1.0-rc.19.1 release checks

Keep KSV-0125 visible for the Docker Hub publisher. It is a registry policy finding. Check the actual repository, both immutable digests and the pinned public key independently before trusting the release. No scanner suppression was added. Verify the timestamped release evidence for image and source results.

# 0.1.0-rc.18.1 registry policy

Trivy KSV-0125 (Medium) identifies the Docker Hub publisher as outside its built-in registry trust list. It remains unsuppressed. A mutable tag or compromised publisher could deliver a different executable. Verify the exact runtime digest with the independent Cosign public key and pin it under image.digest. Follow your admission policy. A clean CVE report alone does not establish registry trust.

# Security review for kuberight 0.1.0-rc.17.1

Automated release evidence review on December 30, 2026. Recheck by January 28, 2027. No human attestation or suppression is implied. Original reports and CycloneDX inventories are retained in local release evidence.

## prod2

Manifest `sha256:2e0ec5b640f20ded8c40c87e21b9e329f7ed6f27f8483392f94e58fbbd199e51`. Trivy 0.77.0 at 2026-12-30T12:38:05.534120935-06:00 with database 2026-12-29T19:07:49.010187878Z found [0, 0, 0] (vulnerability, misconfiguration, secret). Grype 0.124.0 at 2026-12-30T12:38:10.748181522-06:00 with database 2026-12-30T06:20:26Z reported [0, 0, 0] (image, SBOM, all layers). CycloneDX has 1006 components.

## Chart and source checks

Unfiltered Trivy chart findings include KSV-0125. KSV-0125 flags the publisher’s Docker Hub repository. The release procedure requires checking the manifest against the published Cosign key. No trust list or scanner defaults were changed.

Unfiltered history scanning flags two earlier synthetic webhook and forecast test fixtures, identified in the repository’s existing test fixture configuration. The current source scan is clean with default Gitleaks rules. The lockfile updates minimatch and the full npm audit passes.
