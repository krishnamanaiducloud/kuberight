#!/usr/bin/env python3
"""Regression-test composable OpenShift and production Helm profile behavior."""
from __future__ import annotations
import re
import subprocess
from pathlib import Path
ROOT = Path(__file__).resolve().parents[1]
CHART = ROOT / "charts" / "kuberight"
def render(*profiles: str) -> list[str]:
    command = ["helm", "template", "kuberight", str(CHART), "--namespace", "kuberight"]
    for profile in profiles:
        command.extend(["-f", str(CHART / "profiles" / profile)])
    command.extend(["--set", "database.enabled=true", "--set", "database.existingSecret=kuberight-db", "--set", "database.migrate=true"])
    output = subprocess.run(command, check=True, text=True, capture_output=True).stdout
    return [doc for doc in re.split(r"(?m)^---\s*$", output) if doc.strip()]
def by_kind(documents: list[str], kind: str) -> list[str]:
    return [doc for doc in documents if re.search(rf"(?m)^kind: {re.escape(kind)}$", doc)]
def verify_production(*profiles: str) -> None:
    rendered = render(*profiles)
    routes = by_kind(rendered, "Route")
    assert len(routes) == 1 and re.search(r"(?m)^  wildcardPolicy: None$", routes[0]), "Route must specify the non-wildcard default"
    deployments = by_kind(rendered, "Deployment")
    migrations = by_kind(rendered, "Job")
    hpas = by_kind(rendered, "HorizontalPodAutoscaler")
    assert len(deployments) == 1, f"expected one server Deployment, got {len(deployments)}"
    assert len(migrations) == 1, f"expected one migration Job, got {len(migrations)}"
    assert len(hpas) == 1, f"production HPA was lost in OpenShift overlay: {len(hpas)}"
    assert not re.search(r"(?m)^  replicas:", deployments[0]), "HPA-managed Deployment must not hard-code replicas"
    assert re.search(r"(?m)^  minReplicas: 2$", hpas[0]), "production HPA minimum was overridden"
    assert re.search(r"(?m)^  maxReplicas: 6$", hpas[0]), "production HPA maximum was overridden"
    for workload in deployments + migrations:
        assert not re.search(r"(?m)^\s+runAs(User|Group):", workload), "fixed UID/GID leaked into OpenShift container context"
        assert "allowPrivilegeEscalation: false" in workload
        assert "readOnlyRootFilesystem: true" in workload
        assert re.search(r"(?m)^\s+drop:\s*$", workload) and "- ALL" in workload
    assert "whenUnsatisfiable: ScheduleAnyway" in deployments[0], "zone-less scheduling must remain possible"
    assert "automountServiceAccountToken: false" in migrations[0], "migration hook must not receive a Kubernetes token"
    fleet = "cluster-wide.yaml" in profiles
    assert len(by_kind(rendered, "ClusterRole")) == int(fleet), "unexpected cluster-scoped inventory access"
    assert len(by_kind(rendered, "ClusterRoleBinding")) == (2 if fleet else 0), "incorrect inventory or monitoring scope"
    assert len(by_kind(rendered, "Role")) == (0 if fleet else 2), "incorrect namespace-scoped inventory or monitoring"
    assert ("KUBERIGHT_INVENTORY_NAMESPACE" in deployments[0]) == (not fleet), "inventory scope does not match RBAC"
    print(f"{' + '.join(profiles)}: migration, identity, HPA, scheduling and RBAC passed")


def verify_database_ca() -> None:
    command = ["helm", "template", "kuberight", str(CHART)]
    ca = ["--set", "database.caSecret=trust-bundle"]
    db = ["-f", str(CHART / "profiles" / "production.yaml"),
          "--set", "database.migrationJob.existingSecret=ddl-login"]
    assert "database-ca" not in subprocess.check_output(command + db, text=True)
    for profile in ([], ["-f", str(CHART / "profiles" / "openshift.yaml")]):
        output = subprocess.check_output(command + db + ca + profile, text=True)
        docs = re.split(r"(?m)^---\s*$", output)
        server, = by_kind(docs, "Deployment")
        job, = by_kind(docs, "Job")
        for workload in (server, job):
            assert workload.count("name: database-ca") == 2
            assert "mountPath: /etc/kuberight/database-ca\n              readOnly: true" in workload
            assert 'secretName: "trust-bundle"' in workload
            assert workload.count("key: ca.crt") == workload.count("path: ca.crt") == 1
        assert '"kuberight-database"' in server and "ddl-login" not in server
        assert '"ddl-login"' in job and '"kuberight-database"' not in job
    for invalid in (ca, db + ["--set", "database.caSecret=ddl-login"],
                    db + ["--set", "database.caSecret=kuberight-database"],
                    db + ca + ["--set", "extraVolumes[0].name=database-ca,extraVolumes[0].emptyDir.sizeLimit=1Mi"]):
        result = subprocess.run(command + invalid, text=True, capture_output=True)
        assert result.returncode and "database.caSecret" in result.stderr, result.stderr
    print("Dedicated database CA projection and login separation passed")


def verify_opencost_transport() -> None:
    command = ["helm", "template", "kuberight", str(CHART), "--set", "cost.opencost.url=http://opencost.opencost.svc:9003"]
    # An unrelated integration may enable the shared HTTP transport in the
    # server. The chart must still require OpenCost's own explicit opt-in.
    for extra in ([], ["--set", "prometheus.url=http://prometheus.monitoring.svc:9090", "--set", "prometheus.allowHTTP=true"]):
        result = subprocess.run(command + extra, text=True, capture_output=True)
        assert result.returncode != 0 and "cost.opencost.allowHTTP" in result.stderr, result.stderr
    subprocess.run(command + ["--set", "cost.opencost.allowHTTP=true"], check=True, capture_output=True)
    print("OpenCost cleartext HTTP requires independent opt-in")


def main() -> None:
    verify_database_ca()
    verify_production("production.yaml", "openshift.yaml")
    verify_production("production.yaml", "openshift.yaml", "cluster-wide.yaml")
    verify_production("cluster-wide.yaml", "production.yaml", "openshift.yaml")
    verify_opencost_transport()


if __name__ == "__main__":
    main()
