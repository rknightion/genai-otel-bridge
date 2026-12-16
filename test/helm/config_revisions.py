# SPDX-License-Identifier: Apache-2.0
"""Render the chart and check that the Deployment mounts the revision named by its exact bytes."""

import base64
import gzip
import hashlib
import json
import os
import shutil
import subprocess
import tempfile
import threading
import unittest
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import yaml


def render(*args):
    result = subprocess.run(
        [
            os.getenv("HELM", "helm"),
            "template",
            "test-release",
            "deploy/helm",
            "--namespace",
            "default",
            *args,
        ],
        check=False,
        text=True,
        capture_output=True,
        timeout=10,
    )
    if result.returncode:
        raise ValueError(result.stderr)
    return [obj for obj in yaml.safe_load_all(result.stdout) if obj]


def revision(objects):
    (deployment,) = (obj for obj in objects if obj["kind"] == "Deployment")
    template = deployment["spec"]["template"]
    (name,) = (
        vol["configMap"]["name"] for vol in template["spec"]["volumes"] if vol["name"] == "config"
    )
    (configmap,) = (
        obj for obj in objects if obj["kind"] == "ConfigMap" and obj["metadata"]["name"] == name
    )
    if "config.yaml" in configmap.get("binaryData", {}):
        payload = base64.b64decode(configmap["binaryData"]["config.yaml"], validate=True)
    else:
        payload = configmap["data"]["config.yaml"].encode()
    return name, payload, configmap, template


@contextmanager
def api_fixture(tmp, maps, reads=None, forbidden=()):
    """Serve the Kubernetes reads Helm and kubectl make at the local HTTP boundary."""
    path = "/api/v1/namespaces/default/configmaps"
    groups = {
        "v1": {
            "configmaps": "ConfigMap",
            "serviceaccounts": "ServiceAccount",
            "services": "Service",
            "pods": "Pod",
        },
        "apps/v1": {"deployments": "Deployment", "replicasets": "ReplicaSet"},
        "batch/v1": {"jobs": "Job"},
        "networking.k8s.io/v1": {"networkpolicies": "NetworkPolicy"},
        "policy/v1": {"poddisruptionbudgets": "PodDisruptionBudget"},
        "rbac.authorization.k8s.io/v1": {"roles": "Role", "rolebindings": "RoleBinding"},
    }
    responses = {
        "/version": {"gitVersion": "v1.32.0", "major": "1", "minor": "32"},
        "/api": {"kind": "APIVersions", "versions": ["v1"]},
        "/apis": {
            "kind": "APIGroupList",
            "groups": [
                {
                    "name": group.split("/")[0],
                    "versions": [{"version": "v1", "groupVersion": group}],
                    "preferredVersion": {"version": "v1", "groupVersion": group},
                }
                for group in groups
                if group != "v1"
            ],
        },
        path: {"apiVersion": "v1", "kind": "ConfigMapList", "items": maps},
        **{f"{path}/{obj['metadata']['name']}": obj for obj in maps},
        **(reads or {}),
    }
    for group, resources in groups.items():
        prefix = "/api" if group == "v1" else "/apis"
        responses[f"{prefix}/{group}"] = {
            "kind": "APIResourceList",
            "groupVersion": group,
            "resources": [
                {"name": plural, "kind": kind, "namespaced": True}
                for plural, kind in resources.items()
            ],
        }

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            target = self.path.split("?", 1)[0]
            result = None if target in forbidden else responses.get(target)
            code = 200 if result else 403 if target in forbidden else 404
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            reason = {403: "Forbidden", 404: "NotFound"}.get(code)
            self.wfile.write(
                json.dumps(
                    result
                    or {
                        "apiVersion": "v1",
                        "kind": "Status",
                        "status": "Failure",
                        "reason": reason,
                        "code": code,
                    }
                ).encode()
            )

        def log_message(self, format, *args):
            pass

    with HTTPServer(("127.0.0.1", 0), Handler) as server:
        config = Path(tmp, "kubeconfig")
        config.write_text(
            yaml.safe_dump(
                {
                    "apiVersion": "v1",
                    "kind": "Config",
                    "current-context": "test",
                    "clusters": [
                        {
                            "name": "test",
                            "cluster": {"server": f"http://127.0.0.1:{server.server_port}"},
                        }
                    ],
                    "contexts": [{"name": "test", "context": {"cluster": "test"}}],
                }
            )
        )
        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        try:
            yield config
        finally:
            server.shutdown()
            thread.join()


def cleanup_block(text, opening, closing):
    start = text.index(opening) + len(opening)
    return text[start : text.index(closing, start)].strip("\n")


def upgrade(config, *args):
    return render(
        "--is-upgrade",
        "--dry-run=server",
        "--disable-openapi-validation",
        "--kubeconfig",
        str(config),
        "--kube-context",
        "test",
        *args,
    )


def configmap(name, owner="test-release", component="config-revision"):
    return {
        "apiVersion": "v1",
        "kind": "ConfigMap",
        "data": {"config.yaml": "log: {}\n"},
        "metadata": {
            "name": name,
            "namespace": "default",
            "labels": {"app.kubernetes.io/component": component},
            "annotations": {
                "helm.sh/resource-policy": "keep",
                "meta.helm.sh/release-name": owner,
                "meta.helm.sh/release-namespace": "default",
            },
        },
    }


class ConfigRevisions(unittest.TestCase):
    def assert_revision(self, *args):
        name, payload, configmap, template = revision(render(*args))
        digest = hashlib.sha256(payload).hexdigest()
        self.assertEqual(name, "genai-otel-bridge-config-" + digest)
        self.assertIs(configmap.get("immutable"), True)
        retention = configmap["metadata"]["annotations"]
        self.assertEqual(retention["helm.sh/resource-policy"], "keep")
        self.assertEqual(
            set(retention.get("argocd.argoproj.io/sync-options", "").split(",")),
            {"Prune=false", "Delete=false"},
        )
        annotations = template["metadata"].get("annotations", {})
        if "rolloutOnConfigChange=false" in args:
            self.assertNotIn("checksum/config", annotations)
        else:
            self.assertEqual(annotations["checksum/config"], digest)
        return name, payload, template

    def test_generated_config_change_changes_the_deployment_mount(self):
        args = ("--set", "rolloutOnConfigChange=false")
        name, _, _, _ = revision(render(*args))
        changed, _, _, _ = revision(render(*args, "--set", "config.log.format=json"))
        self.assertNotEqual(
            name, changed, "a config change must change the Deployment volume reference"
        )
        self.assertEqual(name, self.assert_revision()[0])
        self.assertEqual(name, self.assert_revision(*args, "--set", "replicas=1")[0])
        self.assertEqual(changed, self.assert_revision(*args, "--set", "config.log.format=json")[0])

    def test_override_hashes_and_mounts_exact_bytes(self):
        payload = b"# caf\xc3\xa9\xc2\x85tenants: {team-a: {}}\r\nlog: {format: logfmt}\r\n\r\n"
        args = ("--set", "rollingUpdate.maxUnavailable=0")
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp, "config.yaml")
            path.write_bytes(payload)
            name, data, pod = self.assert_revision(*args, "--set-file", f"configOverride={path}")
            self.assertEqual(data, payload)
            self.assertIn(
                "genai-otel-bridge-tenant-team-a",
                [v.get("secret", {}).get("secretName") for v in pod["spec"]["volumes"]],
            )
            changed = payload.replace(b"caf\xc3\xa9", b"different comment")
            path.write_bytes(changed)
            new_name, data, _ = self.assert_revision(*args, "--set-file", f"configOverride={path}")
            self.assertEqual(data, changed)
            self.assertNotEqual(name, new_name)

    def test_generated_tenant_config_excludes_legacy_keys(self):
        _, payload, _ = self.assert_revision("-f", "deploy/helm/examples/tenants-values.yaml")
        config = yaml.safe_load(payload)
        self.assertTrue(config["tenants"])
        self.assertNotIn("sources", config)
        self.assertNotIn("telemetry", config["emit"])

    def test_portkey_v2_examples(self):
        # Build once and inspect what the binary assembles from the exact mounted bytes.
        # Use only synthetic settings, even when the caller has live credentials set.
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp, "bridge")
            config = Path(tmp, "config.yaml")
            subprocess.run(
                [os.getenv("GO", "go"), "build", "-o", str(binary), "./cmd/genai-otel-bridge"],
                check=True,
                timeout=300,
            )

            def run(command, *args):
                result = subprocess.run(
                    [str(binary), "config", command, str(config), *args],
                    check=False,
                    env=runtime_env,
                    text=True,
                    capture_output=True,
                    timeout=10,
                )
                self.assertEqual(result.returncode, 0, result.stderr)
                return result.stdout

            cases = {
                "minimal": (["analytics"], []),
                "metrics": (
                    ["analytics", "groups"],
                    ['expected_workspace="example-workspace"', 'metadata_keys=["team"]'],
                ),
                "logs": (
                    ["logs_export"],
                    ["metadata.mode=named", 'metadata.trace_id_field="correlation_id"'],
                ),
                "full": (
                    ["analytics", "groups", "logs_export"],
                    [
                        'expected_workspace="example-workspace"',
                        'metadata_keys=["feature"]',
                        "metadata.mode=all",
                        'metadata.index=["team"]',
                    ],
                ),
                "multitenant": (
                    ["analytics", "groups", "logs_export"],
                    ['metadata_keys=["feature"]', "metadata.mode=named", 'metadata.index=["team"]'],
                ),
            }
            for example, (enabled, expected) in cases.items():
                with self.subTest(example=example):
                    overlay = Path(f"deploy/helm/examples/portkey-{example}.yaml")
                    if example == "full":
                        lines = overlay.read_text().splitlines()
                        self.assertLess(
                            sum(bool(line.partition("#")[0].strip()) for line in lines), 30
                        )
                    _, payload, pod = self.assert_revision("-f", str(overlay))
                    self.assertEqual(
                        yaml.safe_load(payload), yaml.safe_load(overlay.read_text())["configV2"]
                    )
                    runtime_env = {"ENV": "test"}
                    for var in pod["spec"]["containers"][0]["env"]:
                        if "value" in var:
                            runtime_env[var["name"]] = var["value"]
                    config.write_bytes(payload)
                    run("validate")
                    if example == "multitenant":
                        self.assert_tenant_mounts(pod, ["team-a", "team-b"])
                        other = run("explain", "--tenant", "team-b")
                        self.assertIn("metadata_keys=[]", other)
                        self.assertIn("logs_export disabled", other)
                        report = run("explain", "--tenant", "team-a")
                    else:
                        self.assert_tenant_mounts(pod, [])
                        report = run("explain")
                        self.assertIn('source_instance="portkey-test"', report)
                    for loop in ("analytics", "groups", "logs_export"):
                        state = "enabled" if loop in enabled else "disabled"
                        self.assertIn(f"{loop} {state}", report)
                    for selection in expected:
                        self.assertIn(selection, report)

    def assert_tenant_mounts(self, pod, tenants):
        volumes = pod["spec"]["volumes"]
        mounts = pod["spec"]["containers"][0]["volumeMounts"]
        self.assertEqual(
            {v["name"]: v["secret"]["secretName"] for v in volumes if "secret" in v},
            {f"tenant-{t}": f"genai-otel-bridge-tenant-{t}" for t in tenants},
        )
        self.assertEqual(
            {
                m["name"]: (m["mountPath"], m["readOnly"])
                for m in mounts
                if m["name"].startswith("tenant-")
            },
            {
                f"tenant-{t}": (f"/var/run/secrets/genai-otel-bridge/tenants/{t}", True)
                for t in tenants
            },
        )

    def test_v2_guards_apply_to_the_mounted_config(self):
        single = ("-f", "deploy/helm/examples/portkey-minimal.yaml")
        multi = ("-f", "deploy/helm/examples/portkey-multitenant.yaml")
        with self.assertRaisesRegex(ValueError, "configOverride"):
            render(*single, "--set-string", "configOverride=another")
        with self.assertRaisesRegex(ValueError, "coordinator=none"):
            render(*single, "--set", "configV2.ha.coordinator=none")
        with self.assertRaisesRegex(ValueError, "maxUnavailable"):
            render(*multi, "--set", "rollingUpdate.maxUnavailable=1")
        with self.assertRaisesRegex(ValueError, "intervall"):
            render(*single, "--set", "configV2.sources.gateway.analytics.intervall=1m")

    def test_v2_document_must_be_under_config_v2(self):
        overlay = Path("deploy/helm/examples/portkey-minimal.yaml")
        document = yaml.safe_load(overlay.read_text())["configV2"]
        with tempfile.TemporaryDirectory() as tmp:
            values = Path(tmp, "values.yaml")
            for location, misplaced in [("root", document), ("config", {"config": document})]:
                with self.subTest(location=location):
                    values.write_text(yaml.safe_dump(misplaced))
                    with self.assertRaisesRegex(ValueError, "schema"):
                        render("-f", str(values))

    def test_every_config_byte_is_hashed_and_mounted(self):
        # A name that ignores any byte of config.yaml (trimmed whitespace, a line ending, one
        # character), or a Deployment that mounts another name, would let an edited config
        # reuse a revision a running Pod already mounts.
        base = b"log: {format: logfmt}\n# a\n"
        variants = [
            base,
            base[:-1],
            base + b"\n",
            base.replace(b"\n", b"\r\n"),
            base.replace(b"# a", b"# b"),
            b" " + base,
        ]
        names = set()
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp, "config.yaml")
            for payload in variants:
                path.write_bytes(payload)
                name, data, _ = self.assert_revision("--set-file", f"configOverride={path}")
                self.assertEqual(data, payload)
                names.add(name)
        self.assertEqual(len(names), len(variants), "two different configs share a revision name")

    def test_documented_cleanup_keeps_every_referenced_revision_and_stops_on_a_partial_read(self):
        docs = cleanup_block(
            Path("docs/installation.md").read_text(),
            "```bash\nns=<namespace>; release=<release name>\n",
            "```",
        )
        e2e = cleanup_block(
            Path("test/helm/config-revisions-e2e.sh").read_text(),
            "# >>> docs clean-up block\n",
            "# <<< docs clean-up block",
        )
        self.assertEqual(docs, e2e, "the e2e no longer runs the documented clean-up")
        current, undo, unused = (self.hash_name(n) for n in "123")
        maps = [configmap(name) for name in (current, undo, unused)]
        deployment = {
            "apiVersion": "apps/v1",
            "kind": "Deployment",
            "metadata": {"name": "genai-otel-bridge"},
            "spec": {
                "template": {
                    "spec": {"volumes": [{"name": "config", "configMap": {"name": current}}]}
                }
            },
        }
        apps = "/apis/apps/v1/namespaces/default"
        reads = {
            f"{apps}/deployments/genai-otel-bridge": deployment,
            f"{apps}/deployments": {
                "apiVersion": "apps/v1",
                "kind": "DeploymentList",
                "items": [deployment],
            },
            # A scaled-down ReplicaSet keeps the revision `kubectl rollout undo` needs.
            f"{apps}/replicasets": {
                "apiVersion": "apps/v1",
                "kind": "ReplicaSetList",
                "items": [
                    {
                        "metadata": {"name": "old"},
                        "spec": {
                            "replicas": 0,
                            "template": {
                                "spec": {
                                    "volumes": [{"name": "config", "configMap": {"name": undo}}]
                                }
                            },
                        },
                    }
                ],
            },
            # Every Pod mounts kube-root-ca.crt, so a non-empty in-use list proves nothing.
            "/api/v1/namespaces/default/pods": {
                "apiVersion": "v1",
                "kind": "PodList",
                "items": [
                    {
                        "metadata": {"name": "p"},
                        "spec": {
                            "volumes": [
                                {"name": "config", "configMap": {"name": current}},
                                {
                                    "name": "ca",
                                    "projected": {
                                        "sources": [{"configMap": {"name": "kube-root-ca.crt"}}]
                                    },
                                },
                            ]
                        },
                    }
                ],
            },
        }
        kubectl_path = shutil.which(os.getenv("KUBECTL", "kubectl"))
        if kubectl_path is None:
            self.fail("kubectl not found; run 'just helm-lint' to use the pinned tool")
        kubectl = os.path.abspath(kubectl_path)
        cases = {
            "all reads succeed": ((), [unused]),
            "replicasets forbidden": ((f"{apps}/replicasets",), None),
            "deployment unreadable": ((f"{apps}/deployments/genai-otel-bridge",), None),
        }
        for case, (forbidden, expected) in cases.items():
            with (
                self.subTest(case),
                tempfile.TemporaryDirectory() as tmp,
                api_fixture(tmp, maps, reads, forbidden) as config,
            ):
                Path(tmp, "bin").mkdir()
                Path(tmp, "bin", "kubectl").symlink_to(kubectl)
                env = {
                    **os.environ,
                    "KUBECONFIG": str(config),
                    "PATH": f"{tmp}/bin:{os.environ['PATH']}",
                    "ns": "default",
                    "release": "test-release",
                }
                result = subprocess.run(
                    ["bash", "-c", docs],
                    check=False,
                    cwd=tmp,
                    env=env,
                    text=True,
                    capture_output=True,
                    timeout=30,
                )
                listed = Path(tmp, "unused.txt")
                if expected is None:
                    self.assertNotEqual(result.returncode, 0, result.stdout)
                    self.assertFalse(listed.exists(), "a failed read still wrote unused.txt")
                else:
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(listed.read_text().split(), expected)

    @staticmethod
    def hash_name(digit):
        return "genai-otel-bridge-config-" + digit * 64

    def test_migration_keeps_the_fixed_name_map_without_rewriting_its_config(self):
        legacy = configmap("genai-otel-bridge-config", component="legacy")
        del legacy["metadata"]["annotations"]["helm.sh/resource-policy"]
        legacy["data"]["config.yaml"] = "# legacy\u0085log: {}\r\n\n"
        with tempfile.TemporaryDirectory() as tmp, api_fixture(tmp, [legacy]) as config:
            objects = upgrade(config)
        (saved,) = (obj for obj in objects if obj["metadata"]["name"] == legacy["metadata"]["name"])
        self.assertEqual(saved["data"], legacy["data"])
        self.assertEqual(saved["metadata"]["annotations"]["helm.sh/resource-policy"], "keep")
        self.assertNotEqual(revision(objects)[0], saved["metadata"]["name"])

    def test_first_upgrade_with_reused_legacy_values_keeps_the_fixed_name_map(self):
        # A deployed Helm revision from before config revisions, upgraded through Helm's real
        # upgrade path (not `template --is-upgrade`) with the stored values reused.
        chart = Path("deploy/helm")
        values = yaml.safe_load((chart / "values.yaml").read_text())
        legacy = configmap("genai-otel-bridge-config", component="legacy")
        del legacy["metadata"]["annotations"]["helm.sh/resource-policy"]
        release = {
            "name": "test-release",
            "namespace": "default",
            "version": 1,
            "info": {"status": "deployed"},
            "config": {},
            "manifest": yaml.safe_dump(legacy),
            "chart": {
                "metadata": yaml.safe_load((chart / "Chart.yaml").read_text()),
                "values": values,
            },
        }
        history = {
            "apiVersion": "v1",
            "kind": "Secret",
            "type": "helm.sh/release.v1",
            "metadata": {
                "name": "sh.helm.release.v1.test-release.v1",
                "namespace": "default",
                "labels": {
                    "name": "test-release",
                    "owner": "helm",
                    "status": "deployed",
                    "version": "1",
                },
            },
            "data": {
                "release": base64.b64encode(
                    base64.b64encode(gzip.compress(json.dumps(release).encode()))
                ).decode()
            },
        }
        reads = {
            "/api/v1/namespaces/default/secrets": {
                "apiVersion": "v1",
                "kind": "SecretList",
                "items": [history],
            }
        }
        with tempfile.TemporaryDirectory() as tmp, api_fixture(tmp, [legacy], reads) as config:
            command = [
                os.getenv("HELM", "helm"),
                "upgrade",
                "test-release",
                str(chart),
                "--namespace",
                "default",
                "--kubeconfig",
                str(config),
                "--dry-run=server",
                "--disable-openapi-validation",
                "--output",
                "json",
                "--reuse-values",
            ]
            result = subprocess.run(
                command, check=False, text=True, capture_output=True, timeout=10
            )
        self.assertEqual(result.returncode, 0, result.stderr)
        upgraded = json.loads(result.stdout)
        objects = [obj for obj in yaml.safe_load_all(upgraded["manifest"]) if obj]
        (saved,) = (
            obj
            for obj in objects
            if obj["kind"] == "ConfigMap" and obj["metadata"]["name"] == legacy["metadata"]["name"]
        )
        self.assertEqual(saved["data"], legacy["data"])
        self.assertEqual(saved["metadata"]["annotations"]["helm.sh/resource-policy"], "keep")
        self.assertNotEqual(revision(objects)[0], saved["metadata"]["name"])


if __name__ == "__main__":
    unittest.main()
