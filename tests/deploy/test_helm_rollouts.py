"""Render actual Helm manifests, including fail-closed HA configuration."""
import subprocess
import unittest
from pathlib import Path

import yaml

CHART = Path(__file__).resolve().parents[2] / "deploy/helm/eye"
BASE = ["--set", "server.existingAuthSecret=auth"]
HA = [
    "--set", "server.replicas=2",
    "--set", "server.existingDatabaseSecret=database",
    "--set", "server.databaseMigrationMode=external",
    "--set", "server.enablePostgresRLS=true",
]


def render(*args, ok=True):
    result = subprocess.run(
        ["helm", "template", "fixture", str(CHART), *BASE, *args],
        capture_output=True, text=True, timeout=30,
    )
    if not ok:
        if result.returncode == 0:
            raise AssertionError("invalid deployment rendered successfully")
        return result.stderr
    if result.returncode:
        raise AssertionError(result.stderr)
    return [doc for doc in yaml.safe_load_all(result.stdout) if doc]


def resource(docs, kind, name="fixture-eye-server"):
    return next(d for d in docs if d["kind"] == kind and d["metadata"]["name"] == name)


class HelmRolloutTests(unittest.TestCase):
    def test_external_replicas_require_scoped_credentials_and_safe_rollout(self):
        docs = render(*HA)
        spec = resource(docs, "Deployment")["spec"]
        self.assertEqual(spec["replicas"], 2)
        self.assertEqual(spec["strategy"], {
            "type": "RollingUpdate",
            "rollingUpdate": {"maxUnavailable": 0, "maxSurge": 1},
        })
        pod = spec["template"]["spec"]
        self.assertGreaterEqual(pod["terminationGracePeriodSeconds"], 30)
        self.assertFalse(pod["automountServiceAccountToken"])
        server = pod["containers"][0]
        self.assertEqual(server["startupProbe"]["httpGet"], {"path": "/healthz", "port": "http"})
        self.assertEqual(server["readinessProbe"]["httpGet"], {"path": "/readyz", "port": "http"})
        env = {entry["name"]: entry for entry in server["env"]}
        self.assertEqual(env["EYE_ENV"]["value"], "production")
        self.assertEqual(env["REQUIRE_SCOPED_INGEST"]["value"], "true")
        self.assertFalse(env["INGEST_DATABASE_URL"]["valueFrom"]["secretKeyRef"]["optional"])
        self.assertEqual(env["DATABASE_URL"]["valueFrom"]["secretKeyRef"]["name"], "database")
        self.assertEqual(env["INGEST_DATABASE_URL"]["valueFrom"]["secretKeyRef"]["name"], "database")
        pdb = resource(docs, "PodDisruptionBudget")["spec"]
        self.assertEqual(pdb["maxUnavailable"], 1)
        self.assertEqual(pdb["selector"]["matchLabels"], spec["selector"]["matchLabels"])
        self.assertEqual(pod["topologySpreadConstraints"][0]["topologyKey"], "kubernetes.io/hostname")
        self.assertIn({"name": "grpc", "port": 50052, "targetPort": "grpc"}, resource(docs, "Service")["spec"]["ports"])
        self.assertFalse(any(d["kind"] == "Secret" for d in docs))

    def test_reject_unsafe_replica_configurations(self):
        for args in [
            ["--set", "server.replicas=2"],
            [*HA, "--set", "server.databaseMigrationMode=startup"],
            [*HA, "--set", "server.enablePostgresRLS=false"],
            ["--set", "server.replicas=2", "--set", "dependencies.postgres.enabled=true",
             "--set", "dependencies.postgres.password=fixture", "--set", "server.databaseMigrationMode=external",
             "--set", "server.enablePostgresRLS=true"],
            ["--set", "server.replicas=2", "--set", "server.databaseURL=postgres://runtime@db/eye",
             "--set", "server.databaseMigrationMode=external", "--set", "server.enablePostgresRLS=true"],
            ["--set", "server.databaseMigrationMode=only"],
            [*HA, "--set", "server.terminationGracePeriodSeconds=5"],
        ]:
            with self.subTest(args=args):
                render(*args, ok=False)

    def test_schema_mode_and_receipt_retention_values(self):
        for args, mode, hours in (
            ([], "off", "720"),
            (["--set", "server.schemaMode=reject_versioned",
              "--set", "server.ingestReceiptRetentionHours=48"], "reject_versioned", "48"),
            (["--set", "server.ingestReceiptRetentionHours=0"], "off", "0"),
        ):
            docs = render(*args)
            env = {entry["name"]: entry["value"] for entry in
                   resource(docs, "Deployment")["spec"]["template"]["spec"]["containers"][0]["env"]
                   if "value" in entry}
            self.assertEqual(env["SCHEMA_MODE"], mode)
            self.assertEqual(env["INGEST_RECEIPT_RETENTION_HOURS"], hours)
        for setting in ("server.schemaMode=reject-versioned", "server.ingestReceiptRetentionHours=-1",
                        "server.ingestReceiptRetentionHours=87601", "server.ingestReceiptRetentionHours=1.5"):
            with self.subTest(setting=setting):
                render("--set", setting, ok=False)

    def test_raw_and_compose_schema_mode_defaults(self):
        root = CHART.parents[2]
        compose = yaml.safe_load((root / "docker-compose.yml").read_text())
        self.assertEqual(compose["services"]["server"]["environment"]["SCHEMA_MODE"], "${SCHEMA_MODE:-off}")
        raw = list(yaml.safe_load_all((root / "deploy/k8s/server.yaml").read_text()))
        server = resource(raw, "Deployment", "eye-server")
        env = {entry["name"]: entry["value"] for entry in server["spec"]["template"]["spec"]["containers"][0]["env"] if "value" in entry}
        self.assertEqual(env["SCHEMA_MODE"], "off")

    def test_privacy_policy_is_rendered_without_changing_defaults(self):
        for args, fields, enabled in (
            ([], "", "false"),
            (["--set-string", r"server.piiFields=user_id\,email", "--set", "server.piiDetection=true",
              "--set", "server.sessionDisableIP=true"], "user_id,email", "true"),
        ):
            docs = render(*args)
            spec = resource(docs, "Deployment")["spec"]
            env = {entry["name"]: entry["value"] for entry in spec["template"]["spec"]["containers"][0]["env"] if "value" in entry}
            self.assertEqual(env["PII_FIELDS"], fields)
            self.assertEqual(env["PII_DETECTION"], enabled)
            self.assertEqual(env["SESSION_DISABLE_IP"], enabled)

    def test_ingress_tls_references_existing_secret_for_both_hosts(self):
        docs = render("--set", "ingress.enabled=true",
                      "--set", "ingress.requireTLS=true",
                      "--set", "ingress.tlsSecretName=existing-tls")
        ingress = resource(docs, "Ingress", "fixture-eye")["spec"]
        self.assertEqual(ingress["tls"], [{
            "hosts": ["eye.example.com", "eye-api.example.com"],
            "secretName": "existing-tls",
        }])
        self.assertEqual([rule["host"] for rule in ingress["rules"]],
                         ingress["tls"][0]["hosts"])
        self.assertFalse(any(d["kind"] == "Secret" and (d.get("type") == "kubernetes.io/tls" or d["metadata"]["name"] == "existing-tls") for d in docs))

    def test_ingress_accepts_dotted_tls_secret_name(self):
        docs = render("--set", "ingress.enabled=true", "--set", "ingress.tlsSecretName=cert.example")
        self.assertEqual(resource(docs, "Ingress", "fixture-eye")["spec"]["tls"][0]["secretName"], "cert.example")

    def test_ingress_requires_tls_secret_when_requested(self):
        for args in (
            ["--set", "ingress.enabled=true", "--set", "ingress.requireTLS=true"],
            ["--set", "ingress.enabled=true", "--set", "ingress.tlsSecretName=invalid/name"],
            ["--set", "ingress.enabled=true", "--set", "ingress.apiHost=eye.example.com"],
        ):
            with self.subTest(args=args):
                render(*args, ok=False)
        docs = render("--set", "ingress.enabled=true")
        self.assertNotIn("tls", resource(docs, "Ingress", "fixture-eye")["spec"])
        self.assertFalse(any(d["kind"] == "Ingress" for d in render()))

    def test_queue_autoscaling_is_opt_in_and_preserves_ha_controls(self):
        default_docs = render(*HA)
        self.assertEqual(resource(default_docs, "Deployment")["spec"]["replicas"], 2)
        self.assertFalse(any(d["kind"] == "HorizontalPodAutoscaler" for d in default_docs))
        args = [
            *HA, "--set", "server.autoscaling.enabled=true",
            "--set", "server.autoscaling.maxReplicas=4",
            "--set", "server.autoscaling.externalMetricName=fixture_queue_depth",
            "--set", "server.autoscaling.targetQueuePerReplica=500",
            "--set-string", "server.resources.requests.cpu=250m",
            "--set-string", "server.resources.requests.memory=256Mi",
            "--set-string", "server.resources.limits.cpu=1",
            "--set-string", "server.resources.limits.memory=1Gi",
        ]
        docs = render(*args)
        deployment = resource(docs, "Deployment")["spec"]
        self.assertNotIn("replicas", deployment)
        hpa = resource(docs, "HorizontalPodAutoscaler")
        self.assertEqual(hpa["apiVersion"], "autoscaling/v2")
        spec = hpa["spec"]
        self.assertEqual(spec["scaleTargetRef"], {
            "apiVersion": "apps/v1", "kind": "Deployment", "name": "fixture-eye-server",
        })
        self.assertEqual(spec["minReplicas"], 2)
        self.assertEqual(spec["maxReplicas"], 4)
        self.assertEqual(spec["metrics"], [{
            "type": "External", "external": {
                "metric": {"name": "fixture_queue_depth"},
                "target": {"type": "AverageValue", "averageValue": "500"},
            },
        }])
        self.assertEqual(spec["behavior"]["scaleDown"]["stabilizationWindowSeconds"], 300)
        self.assertEqual(spec["behavior"]["scaleDown"]["policies"], [
            {"type": "Pods", "value": 1, "periodSeconds": 300},
        ])
        self.assertEqual(spec["behavior"]["scaleUp"]["policies"], [
            {"type": "Pods", "value": 1, "periodSeconds": 60},
        ])
        pod = deployment["template"]["spec"]
        self.assertGreaterEqual(pod["terminationGracePeriodSeconds"], 30)
        self.assertTrue(pod["topologySpreadConstraints"])
        self.assertEqual(resource(docs, "PodDisruptionBudget")["spec"]["maxUnavailable"], 1)
        env = {entry["name"]: entry for entry in pod["containers"][0]["env"]}
        self.assertEqual(env["REQUIRE_SCOPED_INGEST"]["value"], "true")
        self.assertFalse(env["INGEST_DATABASE_URL"]["valueFrom"]["secretKeyRef"]["optional"])

    def test_queue_autoscaling_rejects_unsafe_or_incomplete_config(self):
        args = [
            *HA, "--set", "server.autoscaling.enabled=true",
            "--set", "server.autoscaling.maxReplicas=4",
            "--set", "server.autoscaling.externalMetricName=fixture_queue_depth",
            "--set", "server.autoscaling.targetQueuePerReplica=500",
            "--set-string", "server.resources.requests.cpu=250m",
            "--set-string", "server.resources.requests.memory=256Mi",
            "--set-string", "server.resources.limits.cpu=1",
            "--set-string", "server.resources.limits.memory=1Gi",
        ]
        for setting in (
            "server.replicas=1", "server.replicas=2.5",
            "server.autoscaling.maxReplicas=1", "server.autoscaling.maxReplicas=2", "server.autoscaling.maxReplicas=11",
            "server.autoscaling.maxReplicas=2.5", "server.autoscaling.targetQueuePerReplica=0",
            "server.autoscaling.targetQueuePerReplica=1000001",
            "server.autoscaling.targetQueuePerReplica=1.5",
            "server.autoscaling.externalMetricName=", "server.autoscaling.externalMetricName=invalid/name",
            "server.databaseMigrationMode=startup", "server.enablePostgresRLS=false",
            "server.resources.requests.cpu=", "server.resources.requests.memory=0Mi",
            "server.resources.limits.cpu=0", "server.resources.limits.memory=",
        ):
            with self.subTest(setting=setting):
                # Helm processes --set-string after --set regardless of CLI order.
                # Override resource fixtures with the same flag so invalid values reach the chart.
                flag = "--set-string" if setting.startswith("server.resources.") else "--set"
                error = render(*args, flag, setting, ok=False)
                if flag == "--set-string":
                    self.assertIn("queue autoscaling requires positive CPU", error)
        render(*HA, "--set", "server.autoscaling.enabled=true", ok=False)
        render(*args, "--set-string", "server.autoscaling.enabled=true", ok=False)

    def test_single_replica_legacy_mode_remains_available(self):
        docs = render()
        spec = resource(docs, "Deployment")["spec"]
        env = {entry["name"]: entry for entry in spec["template"]["spec"]["containers"][0]["env"]}
        self.assertEqual(env["DB_DRIVER"]["value"], "sqlite")
        self.assertEqual(env["REQUIRE_SCOPED_INGEST"]["value"], "false")
        self.assertTrue(env["INGEST_DATABASE_URL"]["valueFrom"]["secretKeyRef"]["optional"])
        self.assertFalse(any(d["kind"] == "PodDisruptionBudget" for d in docs))


if __name__ == "__main__":
    unittest.main()
