import copy
import datetime as dt
import importlib.util
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location("manifest", Path(__file__).with_name("manifest.py"))
manifest = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(manifest)


def release(release_version="v0.1.0", sha="a" * 40):
    return {
        "manifestVersion": 1,
        "version": release_version,
        "source": {"repository": "zzqDeco/teamie", "sha": sha, "mainSha": sha,
                   "ref": "refs/heads/release/" + release_version},
        "createdAt": dt.datetime.now(dt.timezone.utc).isoformat(),
        "schema": {"identity": 1, "chat": 1},
        "storage": {"postgresMajor": 17},
        "featureFlags": {"revision": "im-v1", "sha256": "f" * 64},
        "images": {service: "ghcr.io/zzqdeco/teamie-" + service + "@sha256:" + "0" * 64
                   for service in manifest.LEGACY_SERVICES},
    }


class ManifestTest(unittest.TestCase):
    def test_accepts_exact_release_and_only_digest_environment(self):
        data = release()
        manifest.check_transition(data)
        rendered = manifest.image_env(data)
        self.assertEqual(len(rendered.splitlines()), 7)
        self.assertIn("IDENTITY_IMAGE=ghcr.io/zzqdeco/teamie-identity@sha256:", rendered)

    def test_rejects_mutable_tags_foreign_registry_and_missing_services(self):
        for image in ("ghcr.io/zzqdeco/teamie-chat:latest", "docker.io/evil/chat@sha256:" + "0" * 64,
                      "ghcr.io/zzqdeco/teamie-chat@sha256:" + "0" * 63):
            with self.subTest(image=image), self.assertRaises(ValueError):
                data = release(); data["images"]["chat"] = image
                manifest.validate(data)
        data = release(); del data["images"]["redis"]
        with self.assertRaises(ValueError): manifest.validate(data)

    def test_source_and_version_must_match_checked_main_and_archive(self):
        for field, value in (("mainSha", "b" * 40), ("ref", "refs/heads/main")):
            data = release(); data["source"][field] = value
            with self.assertRaises(ValueError): manifest.validate(data)
        for value in ("v01.0.0", "1.0.0", "v1.0.0\nanything", "v1.0.0-rc1"):
            with self.assertRaises(ValueError): manifest.version(value)

    def test_stale_and_future_manifests_cannot_deploy(self):
        for offset in (-90000, 600):
            data = release()
            data["createdAt"] = (dt.datetime.now(dt.timezone.utc) + dt.timedelta(seconds=offset)).isoformat()
            with self.assertRaises(ValueError): manifest.check_transition(data)

    def test_highwater_blocks_older_releases_even_after_a_rollback(self):
        with self.assertRaises(ValueError):
            manifest.check_transition(release("v0.2.0"), release("v0.1.0"), release("v0.3.0"))
        manifest.check_transition(release("v0.4.0"), release("v0.1.0"), release("v0.3.0"))

    def test_same_version_cannot_change_source_or_images(self):
        old = release()
        manifest.check_transition(copy.deepcopy(old), old, old)
        changed = copy.deepcopy(old)
        changed["images"]["chat"] = changed["images"]["chat"].replace("0" * 64, "1" * 64)
        with self.assertRaises(ValueError): manifest.check_transition(changed, old, old)

    def test_image_rollback_requires_schema_storage_and_flags_compatibility(self):
        current = release("v0.2.0")
        target = release("v0.1.0")
        manifest.check_transition(target, current, rollback=True)
        for key, changed in (("schema", {"identity": 1, "chat": 2}),
                             ("storage", {"postgresMajor": 18}),
                             ("featureFlags", {"revision": "im-v2", "sha256": "b" * 64})):
            candidate = copy.deepcopy(target); candidate[key] = changed
            with self.assertRaises(ValueError): manifest.check_transition(candidate, current, rollback=True)

    def test_rollout_stops_at_first_failed_migration_or_health_gate(self):
        with tempfile.TemporaryDirectory() as directory:
            common = str(Path(__file__).with_name("common.sh"))
            counter = str(Path(directory) / "calls")
            result = subprocess.run(["bash", "-c", 'source "$COMMON"; COMPOSE=(bash -c \'printf x >> "$COUNTER"; exit 1\'); rollout'],
                                    env={**os.environ, "COMMON": common, "COUNTER": counter}, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(Path(counter).read_text(), "x")

    def test_agent_writer_quiesces_before_dependency_migrations(self):
        for stop_fails in (False, True):
            with self.subTest(stop_fails=stop_fails), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                sql = root / "deploy/postgres/01-databases.sh"
                sql.parent.mkdir(parents=True)
                sql.touch()
                probe = root / "probe.sh"
                probe.write_text('''#!/usr/bin/env bash
printf '%s\\n' "$*" >> "$CALLS"
if [[ $* == 'config --services' ]]; then echo llm-gateway; fi
if [[ $* == 'stop --timeout 30 agent-runtime' && $STOP_FAILS == 1 ]]; then exit 1; fi
''')
                calls = root / "calls"
                result = subprocess.run(["bash", "-c", 'source "$COMMON"; COMPOSE=(bash "$PROBE"); COMPOSE_RECIPE=$RECIPE; rollout'],
                                        env={**os.environ, "COMMON": str(Path(__file__).with_name("common.sh")),
                                             "PROBE": str(probe), "RECIPE": str(root), "CALLS": str(calls),
                                             "STOP_FAILS": str(int(stop_fails))}, capture_output=True)
                operations = calls.read_text().splitlines()
                stop = operations.index("stop --timeout 30 agent-runtime")
                identity = "up -d --no-deps --wait --wait-timeout 180 identity"
                if stop_fails:
                    self.assertNotEqual(result.returncode, 0)
                    self.assertNotIn(identity, operations)
                else:
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertLess(stop, operations.index(identity))

    def test_marketplace_rollout_transfers_legacy_chat_tables_before_chat_upgrade(self):
        repo_root = Path(__file__).resolve().parent.parent
        script_text = (repo_root / "deploy/postgres/02-migrate-chat-marketplace.sh").read_text()
        start_marker = "-- BEGIN_MARKETPLACE_SCHEMA_V1\n"
        end_marker = "\n-- END_MARKETPLACE_SCHEMA_V1"
        self.assertIn(start_marker, script_text)
        self.assertIn(end_marker, script_text)
        embedded_sql = script_text.split(start_marker, 1)[1].split(end_marker, 1)[0].strip()
        canonical_sql = (repo_root / "services/marketplace/internal/infra/pg/migrations/001_marketplace.sql").read_text().strip()
        self.assertEqual(embedded_sql, canonical_sql)

        for legacy_state, transfer_fails in (("t", False), ("t", True), ("f", False)):
            with self.subTest(legacy=legacy_state, transfer_fails=transfer_fails), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / "deploy/postgres").mkdir(parents=True)
                (root / "deploy/postgres/01-databases.sh").write_text("#!/usr/bin/env bash\n")
                (root / "deploy/postgres/02-migrate-chat-marketplace.sh").write_text("#!/usr/bin/env bash\nTRANSFER_MARKER\n")
                probe = root / "probe.sh"
                probe.write_text('''#!/usr/bin/env bash
if [[ $1 == exec && $* == *"to_regclass"* ]]; then
  echo "check_legacy_marketplace" >> "$CALLS"
  echo "$LEGACY"
  exit 0
fi
if [[ $* == "exec -T postgres bash -s" ]]; then
  body=$(cat)
  if [[ $body == *TRANSFER_MARKER* ]]; then
    echo "transfer_marketplace_data" >> "$CALLS"
    [[ $TRANSFER_FAILS == 1 ]] && exit 1
    exit 0
  fi
fi
printf '%s\\n' "$*" >> "$CALLS"
if [[ $* == 'config --services' ]]; then printf 'chat\\nmarketplace\\nllm-gateway\\n'; fi
''')
                calls = root / "calls"
                result = subprocess.run(
                    ["bash", "-c", 'source "$COMMON"; COMPOSE=(bash "$PROBE"); COMPOSE_RECIPE=$RECIPE; rollout'],
                    env={**os.environ, "COMMON": str(Path(__file__).with_name("common.sh")),
                         "PROBE": str(probe), "RECIPE": str(root), "CALLS": str(calls),
                         "LEGACY": legacy_state, "TRANSFER_FAILS": str(int(transfer_fails))},
                    capture_output=True, text=True,
                )
                operations = calls.read_text().splitlines()
                chat_up = "up -d --no-deps --wait --wait-timeout 180 chat"
                marketplace_up = "up -d --no-deps --wait --wait-timeout 180 marketplace"
                if legacy_state == "f":
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertNotIn("stop --timeout 30 chat", operations)
                    self.assertNotIn("stop --timeout 30 marketplace", operations)
                    self.assertNotIn("transfer_marketplace_data", operations)
                    self.assertLess(operations.index(chat_up), operations.index(marketplace_up))
                elif transfer_fails:
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn("stop --timeout 30 chat", operations)
                    self.assertIn("stop --timeout 30 marketplace", operations)
                    self.assertIn("transfer_marketplace_data", operations)
                    self.assertNotIn(chat_up, operations)
                else:
                    self.assertEqual(result.returncode, 0, result.stderr)
                    stop_idx = operations.index("stop --timeout 30 chat")
                    stop_mkt_idx = operations.index("stop --timeout 30 marketplace")
                    transfer_idx = operations.index("transfer_marketplace_data")
                    chat_idx = operations.index(chat_up)
                    mkt_idx = operations.index(marketplace_up)
                    self.assertLess(stop_idx, transfer_idx)
                    self.assertLess(stop_mkt_idx, transfer_idx)
                    self.assertLess(transfer_idx, chat_idx)
                    self.assertLess(chat_idx, mkt_idx)


class AgentManifestTest(unittest.TestCase):
    def modern(self):
        data = release("v0.2.0")
        data.update(manifestVersion=2, schema=dict(manifest.SCHEMA_V2))
        data["images"].update({s: "ghcr.io/zzqdeco/teamie-"+s+"@sha256:"+"1"*64 for s in manifest.SERVICES if s not in manifest.LEGACY_SERVICES})
        return data

    def test_v1_archive_and_v2_forward_compatibility(self):
        old, modern = release(), self.modern()
        manifest.validate(old)
        manifest.check_transition(modern, old, old)
        self.assertEqual(len(manifest.image_env(modern).splitlines()), 12)
        self.assertIn("SANDBOX_RUNNER_IMAGE=", manifest.image_env(modern))
        self.assertIn("LLM_GATEWAY_IMAGE=", manifest.image_env(modern))
        with self.assertRaises(ValueError): manifest.check_transition(old, modern, rollback=True)
        with self.assertRaises(ValueError): manifest.check_transition(old, modern)

    def test_vector_cannot_omit_runner_or_add_unknown_database(self):
        data = self.modern(); del data["images"]["sandbox-runner"]
        with self.assertRaises(ValueError): manifest.validate(data)
        data = self.modern(); data["schema"]["shared"] = 1
        with self.assertRaises(ValueError): manifest.validate(data)

    def test_password_recovery_schema_preserves_archives_and_rejects_image_rollback(self):
        previous=self.modern()
        previous["version"]="v0.3.6"
        previous["source"]["ref"]="refs/heads/release/v0.3.6"
        previous["schema"]={"identity":2,"chat":3,"agent_control":1,"agent_runtime":2,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.7"
        current["source"]["ref"]="refs/heads/release/v0.3.7"
        current["schema"]={"identity":3,"chat":3,"agent_control":1,"agent_runtime":2,"gateway":2}
        self.assertEqual(current["schema"]["identity"],3)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_context_schema_preserves_v037_archive_and_rejects_image_rollback(self):
        previous=self.modern()
        previous["version"]="v0.3.7"
        previous["source"]["ref"]="refs/heads/release/v0.3.7"
        previous["schema"]={"identity":3,"chat":3,"agent_control":1,"agent_runtime":2,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.8"
        current["source"]["ref"]="refs/heads/release/v0.3.8"
        current["schema"]={"identity":3,"chat":3,"agent_control":1,"agent_runtime":3,"gateway":2}
        self.assertEqual(current["schema"]["agent_runtime"],3)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_upload_receipt_schema_preserves_context_archive_and_rejects_image_rollback(self):
        previous=self.modern()
        previous["schema"]={"identity":3,"chat":3,"agent_control":1,"agent_runtime":3,"gateway":2}
        current=copy.deepcopy(previous)
        current["schema"]={"identity":3,"chat":4,"agent_control":1,"agent_runtime":3,"gateway":2}
        self.assertEqual(current["schema"]["chat"],4)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_mentions_schema_preserves_file_archive_and_rejects_image_rollback(self):
        previous=self.modern()
        previous["schema"]={"identity":3,"chat":4,"agent_control":1,"agent_runtime":3,"gateway":2}
        current=copy.deepcopy(previous)
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":3,"gateway":2}
        self.assertEqual(current["schema"]["chat"],5)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_output_recovery_schema_preserves_v039_and_rejects_old_runtime(self):
        previous=self.modern()
        previous["version"]="v0.3.9"
        previous["source"]["ref"]="refs/heads/release/v0.3.9"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":3,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.10"
        current["source"]["ref"]="refs/heads/release/v0.3.10"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":4,"gateway":2}
        self.assertEqual(current["schema"]["agent_runtime"],4)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_current_input_schema_preserves_v0310_and_rejects_old_runtime(self):
        previous=self.modern()
        previous["version"]="v0.3.10"
        previous["source"]["ref"]="refs/heads/release/v0.3.10"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":4,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.11"
        current["source"]["ref"]="refs/heads/release/v0.3.11"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":5,"gateway":2}
        self.assertEqual(current["schema"]["agent_runtime"],5)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_history_coalescing_schema_preserves_v0311_and_rejects_old_runtime(self):
        previous=self.modern()
        previous["version"]="v0.3.11"
        previous["source"]["ref"]="refs/heads/release/v0.3.11"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":5,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.12"
        current["source"]["ref"]="refs/heads/release/v0.3.12"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":6,"gateway":2}
        self.assertEqual(current["schema"]["agent_runtime"],6)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_notification_batch_schema_preserves_v0313_and_rejects_old_runtime(self):
        previous=self.modern()
        previous["version"]="v0.3.13"
        previous["source"]["ref"]="refs/heads/release/v0.3.13"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":6,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.14"
        current["source"]["ref"]="refs/heads/release/v0.3.14"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":8,"gateway":2}
        self.assertEqual(current["schema"]["agent_runtime"],8)
        manifest.check_transition(current,previous,previous)
        with self.assertRaises(ValueError):
            manifest.check_transition(previous,current,rollback=True)

    def test_event_driven_schema_rejects_explicit_and_automatic_old_writer_rollback(self):
        previous=self.modern()
        previous["version"]="v0.3.15"
        previous["source"]["ref"]="refs/heads/release/v0.3.15"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":8,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.16"
        current["source"]["ref"]="refs/heads/release/v0.3.16"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":9,"gateway":2}
        self.assertEqual(current["schema"]["agent_runtime"],9)
        self.assertEqual(current["featureFlags"],previous["featureFlags"])
        self.assertEqual(current["storage"],previous["storage"])
        manifest.check_transition(current,previous,previous)
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.check_transition(previous,current,rollback=True)
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.compatible(current,previous)

    def test_calibrated_context_schema_rejects_old_writer_rollback(self):
        previous=self.modern()
        previous["version"]="v0.3.20"
        previous["source"]["ref"]="refs/heads/release/v0.3.20"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":9,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.22"
        current["source"]["ref"]="refs/heads/release/v0.3.22"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":10,"gateway":2}
        self.assertEqual(current["schema"]["agent_runtime"],10)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.check_transition(previous,current,rollback=True)
        # deploy.sh restore_previous uses this same compatibility entry point.
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.compatible(current,previous)

    def test_web_search_schema_rejects_old_writer_and_gateway_rollback(self):
        previous=self.modern()
        previous["version"]="v0.3.22"
        previous["source"]["ref"]="refs/heads/release/v0.3.22"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":10,"gateway":2}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.23"
        current["source"]["ref"]="refs/heads/release/v0.3.23"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":11,"gateway":3}
        self.assertEqual(current["schema"]["agent_runtime"],11)
        self.assertEqual(current["schema"]["gateway"],3)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.check_transition(previous,current,rollback=True)
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.compatible(current,previous)

    def test_schedule_schema_rejects_old_writer_rollback(self):
        previous=self.modern()
        previous["version"]="v0.3.23"
        previous["source"]["ref"]="refs/heads/release/v0.3.23"
        previous["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":11,"gateway":3}
        current=copy.deepcopy(previous)
        current["version"]="v0.3.24"
        current["source"]["ref"]="refs/heads/release/v0.3.24"
        current["schema"]={"identity":3,"chat":5,"agent_control":1,"agent_runtime":13,"gateway":3}
        self.assertEqual(current["schema"]["agent_runtime"],13)
        self.assertEqual(current["schema"]["gateway"],3)
        manifest.validate(previous)
        manifest.check_transition(current,previous,previous)
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.check_transition(previous,current,rollback=True)
        with self.assertRaisesRegex(ValueError,"identical schema versions"):
            manifest.compatible(current,previous)

    def test_multi_model_gateway_and_control_schema_rejects_image_only_rollback(self):
        previous = self.modern()
        previous["version"] = "v0.3.30"
        previous["source"]["ref"] = "refs/heads/release/v0.3.30"
        previous["schema"] = {"identity": 3, "chat": 6, "agent_control": 1, "agent_runtime": 13, "gateway": 3}
        current = self.modern()
        current["version"] = "v0.3.31"
        current["source"]["ref"] = "refs/heads/release/v0.3.31"
        current["schema"]["agent_control"] = 2
        current["schema"]["gateway"] = 5
        self.assertEqual(current["schema"]["agent_control"], 2)
        self.assertEqual(current["schema"]["gateway"], 5)
        manifest.validate(previous)
        manifest.check_transition(current, previous, previous)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(previous, current, rollback=True)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)

    def test_agent_creation_hash_schema_rejects_image_only_rollback(self):
        previous = self.modern()
        previous["schema"]["agent_control"] = 2
        current = self.modern()
        self.assertEqual(current["schema"]["agent_control"], 3)
        manifest.check_transition(current, previous, previous)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(previous, current, rollback=True)

    def test_direct_message_schema_fences_previous_writer_and_allows_same_schema_rollback(self):
        previous = self.modern()
        previous["schema"]["agent_runtime"] = 12
        current = self.modern()
        current["schema"]["agent_runtime"] = 13
        self.assertEqual(current["schema"]["agent_runtime"], 13)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_conversational_style_schema_fences_previous_writer_and_allows_same_schema_rollback(self):
        previous = self.modern()
        previous["schema"]["agent_runtime"] = 13
        current = self.modern()
        current["schema"]["agent_runtime"] = 14
        self.assertEqual(current["schema"]["agent_runtime"], 14)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_human_presence_v2_schema_fences_previous_writer_and_allows_same_schema_rollback(self):
        previous = self.modern()
        previous["schema"]["agent_runtime"] = 14
        current = self.modern()
        self.assertEqual(current["schema"]["agent_runtime"], 15)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_conversation_mutation_schema_rejects_image_only_rollback(self):
        previous = self.modern()
        previous["schema"]["chat"] = 5
        current = self.modern()
        current["schema"]["chat"] = 6
        self.assertEqual(current["schema"]["chat"], 6)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_reactions_and_notifications_schema_rejects_image_only_rollback(self):
        previous = self.modern()
        previous["schema"]["chat"] = 6
        current = self.modern()
        current["schema"]["chat"] = 7
        self.assertEqual(current["schema"]["chat"], 7)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_provider_multi_model_gateway_schema_rejects_image_only_rollback(self):
        previous = self.modern()
        previous["schema"]["gateway"] = 5
        current = self.modern()
        self.assertEqual(current["schema"]["gateway"], 6)
        manifest.check_transition(current, previous, previous)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(previous, current, rollback=True)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_marketplace_schema_rejects_image_only_rollback(self):
        previous = self.modern()
        previous["schema"]["chat"] = 7
        current = self.modern()
        current["schema"]["chat"] = 8
        self.assertEqual(current["schema"]["chat"], 8)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_developer_marketplace_schema_rejects_image_only_rollback(self):
        previous = self.modern()
        previous["schema"]["chat"] = 8
        current = self.modern()
        self.assertEqual(current["schema"]["chat"], 9)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.compatible(current, previous)
        manifest.compatible(current, copy.deepcopy(current))

    def test_v3_marketplace_service_forward_upgrade_and_rollback_guard(self):
        v2 = self.modern()
        v2["version"] = "v0.4.9"
        v2["source"]["ref"] = "refs/heads/release/v0.4.9"
        v3 = copy.deepcopy(v2)
        v3["manifestVersion"] = 3
        v3["version"] = "v0.5.0"
        v3["source"]["ref"] = "refs/heads/release/v0.5.0"
        v3["schema"] = dict(manifest.SCHEMA_V3)
        v3["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        manifest.validate(v2)
        manifest.validate(v3)
        self.assertEqual(len(manifest.image_env(v3).splitlines()), 13)
        self.assertIn("MARKETPLACE_IMAGE=", manifest.image_env(v3))
        manifest.check_transition(v3, v2, v2)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(v2, v3, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(v2, v3)

    def test_v3_platform_announcements_schema_11_forward_upgrade_and_rollback_guard(self):
        prev = self.modern()
        prev["manifestVersion"] = 3
        prev["version"] = "v0.4.5"
        prev["source"]["ref"] = "refs/heads/release/v0.4.5"
        prev["schema"] = {"identity": 3, "chat": 10, "marketplace": 1, "agent_control": 3, "agent_runtime": 15, "gateway": 6}
        prev["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        curr = copy.deepcopy(prev)
        curr["version"] = "v0.4.6"
        curr["source"]["ref"] = "refs/heads/release/v0.4.6"
        curr["schema"] = {"identity": 3, "chat": 11, "marketplace": 1, "agent_control": 3, "agent_runtime": 15, "gateway": 6}
        self.assertEqual(curr["schema"]["chat"], 11)
        manifest.validate(prev)
        manifest.validate(curr)
        manifest.check_transition(curr, prev, prev)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(prev, curr, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(prev, curr)

    def test_v3_collaboration_chat_12_and_gateway_7_forward_upgrade_and_rollback_guard(self):
        prev = self.modern()
        prev["manifestVersion"] = 3
        prev["version"] = "v0.4.6"
        prev["source"]["ref"] = "refs/heads/release/v0.4.6"
        prev["schema"] = {"identity": 3, "chat": 11, "marketplace": 1, "agent_control": 3, "agent_runtime": 15, "gateway": 6}
        prev["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        curr = copy.deepcopy(prev)
        curr["version"] = "v0.4.7"
        curr["source"]["ref"] = "refs/heads/release/v0.4.7"
        curr["schema"] = {"identity": 3, "chat": 12, "marketplace": 1, "agent_control": 3, "agent_runtime": 15, "gateway": 7}
        manifest.validate(prev)
        manifest.validate(curr)
        manifest.check_transition(curr, prev, prev)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(prev, curr, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(prev, curr)

    def test_v3_human_presence_v3_runtime_16_forward_upgrade_and_rollback_guard(self):
        prev = self.modern()
        prev["manifestVersion"] = 3
        prev["version"] = "v0.4.7"
        prev["source"]["ref"] = "refs/heads/release/v0.4.7"
        prev["schema"] = {"identity": 3, "chat": 12, "marketplace": 1, "agent_control": 3, "agent_runtime": 15, "gateway": 7}
        prev["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        curr = copy.deepcopy(prev)
        curr["version"] = "v0.4.8"
        curr["source"]["ref"] = "refs/heads/release/v0.4.8"
        curr["schema"] = {"identity": 3, "chat": 12, "marketplace": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 7}
        manifest.validate(prev)
        manifest.validate(curr)
        manifest.check_transition(curr, prev, prev)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(prev, curr, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(prev, curr)

    def test_v3_group_deletion_chat_13_forward_upgrade_and_rollback_guard(self):
        prev = self.modern()
        prev["manifestVersion"] = 3
        prev["version"] = "v0.4.8"
        prev["source"]["ref"] = "refs/heads/release/v0.4.8"
        prev["schema"] = {"identity": 3, "chat": 12, "marketplace": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 7}
        prev["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        curr = copy.deepcopy(prev)
        curr["version"] = "v0.4.9"
        curr["source"]["ref"] = "refs/heads/release/v0.4.9"
        curr["schema"] = {"identity": 3, "chat": 13, "marketplace": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 7}
        manifest.validate(prev)
        manifest.validate(curr)
        manifest.check_transition(curr, prev, prev)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(prev, curr, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(prev, curr)

    def test_v3_search_gallery_chat_14_forward_upgrade_and_rollback_guard(self):
        prev = self.modern()
        prev["manifestVersion"] = 3
        prev["version"] = "v0.4.11"
        prev["source"]["ref"] = "refs/heads/release/v0.4.11"
        prev["schema"] = {"identity": 3, "chat": 13, "marketplace": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 7}
        prev["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        curr = copy.deepcopy(prev)
        curr["version"] = "v0.4.12"
        curr["source"]["ref"] = "refs/heads/release/v0.4.12"
        curr["schema"] = {"identity": 3, "chat": 14, "marketplace": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 7}
        manifest.validate(prev)
        manifest.validate(curr)
        manifest.check_transition(curr, prev, prev)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(prev, curr, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(prev, curr)

    def test_v4_gateway_8_ops_usage_forward_upgrade_and_rollback_guard(self):
        prev = self.modern()
        prev["manifestVersion"] = 4
        prev["version"] = "v0.5.4"
        prev["source"]["ref"] = "refs/heads/release/v0.5.4"
        prev["schema"] = {"identity": 3, "chat": 14, "marketplace": 1, "push": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 7}
        prev["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        prev["images"]["push"] = "ghcr.io/zzqdeco/teamie-push@sha256:" + "3" * 64
        curr = copy.deepcopy(prev)
        curr["version"] = "v0.5.5"
        curr["source"]["ref"] = "refs/heads/release/v0.5.5"
        curr["schema"] = {"identity": 3, "chat": 14, "marketplace": 1, "push": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 8}
        self.assertEqual(curr["schema"]["gateway"], 8)
        manifest.validate(prev)
        manifest.validate(curr)
        manifest.check_transition(curr, prev, prev)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(prev, curr, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(prev, curr)

    def test_v4_vision_schema_upgrade_and_rollback_guard(self):
        prev = self.modern()
        prev["manifestVersion"] = 4
        prev["version"] = "v0.5.10"
        prev["source"]["ref"] = "refs/heads/release/v0.5.10"
        prev["schema"] = {"identity": 4, "chat": 15, "marketplace": 1, "push": 1, "agent_control": 3, "agent_runtime": 16, "gateway": 8}
        prev["images"]["marketplace"] = "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "2" * 64
        prev["images"]["push"] = "ghcr.io/zzqdeco/teamie-push@sha256:" + "3" * 64
        curr = copy.deepcopy(prev)
        curr["version"] = "v0.5.11"
        curr["source"]["ref"] = "refs/heads/release/v0.5.11"
        curr["schema"] = dict(manifest.SCHEMA_V4)
        self.assertEqual(curr["schema"]["agent_runtime"], 17)
        self.assertEqual(curr["schema"]["gateway"], 9)
        manifest.validate(prev)
        manifest.validate(curr)
        manifest.check_transition(curr, prev, prev)
        with self.assertRaisesRegex(ValueError, "identical schema versions"):
            manifest.check_transition(prev, curr, rollback=True)
        with self.assertRaisesRegex(ValueError, "lower database schema"):
            manifest.check_transition(prev, curr)


class ProductionConfigTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.env = Path(self.directory.name) / "production.env"
        self.env.touch(mode=0o600)
        self.config = {"services": {
            "identity": {"environment": {"APP_ORIGIN": "https://192.0.2.1", "COOKIE_SECURE": "true",
                "BOOTSTRAP_INVITE_CODE": "teamie-bootstrap", "DATABASE_URL": "postgres://teamie_identity:" + "i" * 64 + "@postgres:5432/teamie_identity?sslmode=disable"}},
            "chat": {"environment": {"APP_ORIGIN": "https://192.0.2.1", "COOKIE_SECURE": "true",
                "DATABASE_URL": "postgres://teamie_chat:" + "c" * 64 + "@postgres:5432/teamie_chat?sslmode=disable"}},
            "realtime": {"environment": {"APP_ORIGIN": "https://192.0.2.1", "COOKIE_SECURE": "true"}},
            "caddy": {"environment": {"SITE_ADDRESS": "https://192.0.2.1", "TLS_SERVER_NAME": "192.0.2.1"}},
            "postgres": {"environment": {"POSTGRES_PASSWORD": "a" * 64, "POSTGRES_IDENTITY_PASSWORD": "i" * 64, "POSTGRES_CHAT_PASSWORD": "c" * 64}}
        }}

    def tearDown(self): self.directory.cleanup()

    def test_valid_secure_private_config(self):
        self.assertEqual(manifest.validate_config(self.config, self.env), "https://192.0.2.1")

    def test_no_sni_certificate_name_must_match_public_origin(self):
        for value in (None, "127.0.0.1", "https://192.0.2.1", "192.0.2.1:443"):
            candidate = copy.deepcopy(self.config)
            if value is None:
                del candidate["services"]["caddy"]["environment"]["TLS_SERVER_NAME"]
            else:
                candidate["services"]["caddy"]["environment"]["TLS_SERVER_NAME"] = value
            with self.assertRaises(ValueError): manifest.validate_config(candidate, self.env)

    def test_bootstrap_invite_accepts_default_and_short_configured_code(self):
        for code in ("teamie-bootstrap", "custom-code"):
            candidate = copy.deepcopy(self.config)
            candidate["services"]["identity"]["environment"]["BOOTSTRAP_INVITE_CODE"] = code
            manifest.validate_config(candidate, self.env)
        candidate = copy.deepcopy(self.config)
        del candidate["services"]["identity"]["environment"]["BOOTSTRAP_INVITE_CODE"]
        manifest.validate_config(candidate, self.env)

    def test_bootstrap_invite_cannot_resolve_to_blank(self):
        for code in ("", "   "):
            candidate = copy.deepcopy(self.config)
            candidate["services"]["identity"]["environment"]["BOOTSTRAP_INVITE_CODE"] = code
            with self.assertRaises(ValueError): manifest.validate_config(candidate, self.env)

    def test_database_credentials_remain_long_and_independent(self):
        candidate = copy.deepcopy(self.config)
        candidate["services"]["postgres"]["environment"]["POSTGRES_PASSWORD"] = "short"
        with self.assertRaises(ValueError): manifest.validate_config(candidate, self.env)
        candidate = copy.deepcopy(self.config)
        pg = candidate["services"]["postgres"]["environment"]
        pg["POSTGRES_CHAT_PASSWORD"] = pg["POSTGRES_IDENTITY_PASSWORD"]
        candidate["services"]["chat"]["environment"]["DATABASE_URL"] = "postgres://teamie_chat:" + "i" * 64 + "@postgres:5432/teamie_chat?sslmode=disable"
        with self.assertRaises(ValueError): manifest.validate_config(candidate, self.env)

    def test_rejects_nonsecure_cookies_cross_service_db_access_and_public_ports(self):
        for mutate in (
            lambda c: c["services"]["identity"]["environment"].update(COOKIE_SECURE="false"),
            lambda c: c["services"]["chat"]["environment"].update(DATABASE_URL=c["services"]["identity"]["environment"]["DATABASE_URL"]),
            lambda c: c["services"]["postgres"].update(ports=[{"target": 5432, "published": "5432"}]),
        ):
            candidate = copy.deepcopy(self.config); mutate(candidate)
            with self.assertRaises(ValueError): manifest.validate_config(candidate, self.env)

    def test_production_secret_file_must_be_private(self):
        self.env.chmod(0o644)
        with self.assertRaises(ValueError): manifest.validate_config(self.config, self.env)

    def test_ensure_host_env_provisions_missing_marketplace_role_once_on_same_postgres_instance(self):
        v3 = {
            "manifestVersion": 3,
            "version": "v0.4.2",
            "source": {"repository": "zzqDeco/teamie", "sha": "a" * 40, "mainSha": "a" * 40,
                       "ref": "refs/heads/release/v0.4.2"},
            "createdAt": dt.datetime.now(dt.timezone.utc).isoformat(),
            "schema": dict(manifest.SCHEMA_V3),
            "storage": {"postgresMajor": 17},
            "featureFlags": {"revision": "context-engineering-v1", "sha256": "f" * 64},
            "images": {service: "ghcr.io/zzqdeco/teamie-" + service + "@sha256:" + "0" * 64
                       for service in manifest.SERVICES_V3},
        }
        v2 = copy.deepcopy(v3)
        v2["manifestVersion"] = 2
        v2["schema"] = dict(manifest.SCHEMA_V2)
        v2["images"] = {k: v for k, v in v3["images"].items() if k in manifest.SERVICES}

        initial = (
            "POSTGRES_ADMIN_PASSWORD=" + "a" * 64 + "\n"
            "POSTGRES_IDENTITY_PASSWORD=" + "i" * 64 + "\n"
            "POSTGRES_CHAT_PASSWORD=" + "c" * 64
        )
        self.env.write_text(initial, encoding="utf-8")

        # v2 manifests without marketplace never touch production.env.
        self.assertFalse(manifest.ensure_host_env(self.env, v2))
        self.assertEqual(self.env.read_text(encoding="utf-8"), initial)

        # First v3 rollout atomically populates independent marketplace role and realtime RPC credentials.
        self.assertTrue(manifest.ensure_host_env(self.env, v3))
        self.assertEqual(self.env.stat().st_mode & 0o777, 0o600)
        after_first = self.env.read_text(encoding="utf-8")
        self.assertTrue(after_first.startswith(initial + "\n"))
        parsed = dict(line.split("=", 1) for line in after_first.splitlines() if "=" in line)
        pw = parsed["POSTGRES_MARKETPLACE_PASSWORD"]
        rt_token = parsed["REALTIME_RPC_TOKEN"]
        self.assertEqual(len(pw), 64)
        self.assertEqual(len(rt_token), 64)
        self.assertNotIn(pw, {"a" * 64, "i" * 64, "c" * 64, rt_token})
        self.assertNotIn(rt_token, {"a" * 64, "i" * 64, "c" * 64})
        self.assertEqual(
            parsed["MARKETPLACE_DATABASE_URL"],
            f"postgres://teamie_marketplace:{pw}@postgres:5432/teamie_marketplace?sslmode=disable",
        )

        # Subsequent rollouts preserve existing credentials untouched.
        self.assertFalse(manifest.ensure_host_env(self.env, v3))
        self.assertEqual(self.env.read_text(encoding="utf-8"), after_first)

        # Upgrading an existing v3 host that already has marketplace credentials provisions REALTIME_RPC_TOKEN once.
        existing_v3 = (
            initial + "\n"
            "POSTGRES_MARKETPLACE_PASSWORD=" + "m" * 64 + "\n"
            "MARKETPLACE_DATABASE_URL=postgres://teamie_marketplace:" + "m" * 64 + "@postgres:5432/teamie_marketplace?sslmode=disable\n"
        )
        self.env.write_text(existing_v3, encoding="utf-8")
        self.assertTrue(manifest.ensure_host_env(self.env, v3))
        upgraded = dict(line.split("=", 1) for line in self.env.read_text(encoding="utf-8").splitlines() if "=" in line)
        self.assertEqual(upgraded["POSTGRES_MARKETPLACE_PASSWORD"], "m" * 64)
        self.assertEqual(len(upgraded["REALTIME_RPC_TOKEN"]), 64)
        self.assertFalse(manifest.ensure_host_env(self.env, v3))

        # Partial pre-existing configuration is never overwritten silently.
        partial = initial + "\nPOSTGRES_MARKETPLACE_PASSWORD=" + "m" * 64 + "\n"
        self.env.write_text(partial, encoding="utf-8")
        self.assertFalse(manifest.ensure_host_env(self.env, v3))
        self.assertEqual(self.env.read_text(encoding="utf-8"), partial)

        # Insecure file permissions are rejected before writing.
        self.env.write_text(initial, encoding="utf-8")
        self.env.chmod(0o644)
        with self.assertRaises(ValueError):
            manifest.ensure_host_env(self.env, v3)

    def test_realtime_rpc_scoping_and_private_network_guards(self):
        base = copy.deepcopy(self.config)
        base["services"]["chat"]["environment"]["REALTIME_RPC_ADDR"] = "realtime:8883"
        base["services"]["chat"]["environment"]["REALTIME_RPC_TOKEN"] = "r" * 64
        base["services"]["realtime"]["environment"]["RPC_ADDR"] = ":8883"
        base["services"]["realtime"]["environment"]["REALTIME_RPC_TOKEN"] = "r" * 64
        self.assertEqual(manifest.validate_config(base, self.env), "https://192.0.2.1")
        for mutate in (
            lambda c: c["services"]["realtime"]["environment"].update(REALTIME_RPC_TOKEN="x" * 64),
            lambda c: c["services"]["chat"]["environment"].update(REALTIME_RPC_TOKEN="c" * 64),
            lambda c: c["services"]["identity"]["environment"].update(REALTIME_RPC_TOKEN="r" * 64),
            lambda c: c["services"]["chat"]["environment"].update(REALTIME_RPC_ADDR="realtime:9000"),
            lambda c: c["services"]["realtime"]["environment"].update(RPC_ADDR=":9000"),
            lambda c: c["services"]["realtime"].update(networks={"private": {}, "egress": {}}),
            lambda c: c["services"]["realtime"].update(ports=[{"target": 8883, "published": "8883"}]),
        ):
            candidate = copy.deepcopy(base)
            mutate(candidate)
            with self.assertRaises(ValueError):
                manifest.validate_config(candidate, self.env)

    def test_common_sh_validates_teamie_root_segments(self):
        common = str(Path(__file__).with_name("common.sh"))
        valid_roots = [
            "/srv/teamie",
            "/tmp/tmp.AbCdEf1234/cfg-host",
            "/opt/teamie-v1.0",
            "/srv/teamie.prod/instance_01",
            "/var/folders/jr/fzvjb54j1hs03jxrmmbxmlz00000gn/T/tmp.wLtdBpzwZK",
        ]
        for candidate in valid_roots:
            with self.subTest(valid=candidate):
                res = subprocess.run(
                    ["bash", "-c", 'source "$COMMON" && printf "%s" "$HOST_ENV"'],
                    env={**os.environ, "COMMON": common, "TEAMIE_ROOT": candidate},
                    capture_output=True,
                    text=True,
                )
                self.assertEqual(res.returncode, 0, res.stderr)
                self.assertEqual(res.stdout, f"{candidate}/config/production.env")

        invalid_roots = [
            "relative/teamie",
            "/",
            "//",
            "///",
            "/srv/teamie/",
            "/srv//teamie",
            "/srv/./teamie",
            "/srv/../etc",
            "/srv/teamie/.",
            "/srv/teamie/..",
            "/srv/my teamie",
            "/srv/teamie;id",
            "/srv/teamie$HOME",
        ]
        for candidate in invalid_roots:
            with self.subTest(invalid=candidate):
                res = subprocess.run(
                    ["bash", "-c", 'source "$COMMON"'],
                    env={**os.environ, "COMMON": common, "TEAMIE_ROOT": candidate},
                    capture_output=True,
                    text=True,
                )
                self.assertNotEqual(res.returncode, 0, f"expected {candidate!r} to fail")
                self.assertIn("Invalid TEAMIE_ROOT", res.stderr)


class OnlineCompatibilityAndCanaryPlanTest(unittest.TestCase):
    def _v3_manifest(self, ver="v0.5.0", sha_char="a"):
        sha = sha_char * 40
        return {
            "manifestVersion": 3,
            "onlineRollout": True,
            "version": ver,
            "source": {
                "repository": "zzqDeco/teamie",
                "sha": sha,
                "mainSha": sha,
                "ref": "refs/heads/release/" + ver,
            },
            "createdAt": dt.datetime.now(dt.timezone.utc).isoformat(),
            "schema": dict(manifest.SCHEMA_V3),
            "storage": {"postgresMajor": 17},
            "featureFlags": {"revision": "context-engineering-v1", "sha256": "f" * 64},
            "images": {
                service: f"ghcr.io/zzqdeco/teamie-{service}@sha256:" + sha_char * 64
                for service in manifest.SERVICES_V3
            },
        }

    def test_online_compatible_requires_bidirectional_schema_flags_and_min_version(self):
        cur = self._v3_manifest("v0.5.0", "a")
        nxt = self._v3_manifest("v0.5.1", "b")
        self.assertFalse(manifest.online_compatible(nxt, None))
        self.assertTrue(manifest.online_compatible(nxt, cur))
        self.assertTrue(manifest.online_compatible(cur, nxt))

        # Pre-dual-slot v3 release (e.g. v0.4.8) passes check_transition/rollback,
        # while online_compatible fences both upgrade and rollback.
        legacy_v3 = self._v3_manifest("v0.4.8", "0")
        legacy_v3.pop("onlineRollout")
        manifest.check_transition(cur, legacy_v3, legacy_v3)
        manifest.check_transition(legacy_v3, cur, rollback=True)
        self.assertFalse(manifest.online_compatible(cur, legacy_v3))
        self.assertFalse(manifest.online_compatible(legacy_v3, cur))

        invalid_rollout_flag = copy.deepcopy(nxt)
        invalid_rollout_flag["onlineRollout"] = False
        with self.assertRaisesRegex(ValueError, "onlineRollout"):
            manifest.validate(invalid_rollout_flag)

        # Forward-only schema epoch bump is valid for check_transition, NOT online_compatible.
        schema_bump = copy.deepcopy(nxt)
        schema_bump["schema"]["chat"] += 1
        manifest.check_transition(schema_bump, cur, cur)
        self.assertFalse(manifest.online_compatible(schema_bump, cur))

        # Feature flag revision change requires fenced rollout.
        flag_bump = copy.deepcopy(nxt)
        flag_bump["featureFlags"] = {"revision": "next-v2", "sha256": "e" * 64}
        self.assertFalse(manifest.online_compatible(flag_bump, cur))

        # Optional minCompatibleVersion bounds are enforced bidirectionally.
        bounded_ok = copy.deepcopy(nxt)
        bounded_ok["minCompatibleVersion"] = "v0.5.0"
        self.assertTrue(manifest.online_compatible(bounded_ok, cur))

        bounded_fence = copy.deepcopy(nxt)
        bounded_fence["minCompatibleVersion"] = "v0.5.1"
        self.assertFalse(manifest.online_compatible(bounded_fence, cur))
        with self.assertRaisesRegex(ValueError, "minCompatibleVersion"):
            manifest.check_transition(cur, bounded_fence, rollback=True)

        invalid_min = copy.deepcopy(nxt)
        invalid_min["minCompatibleVersion"] = "v0.6.0"
        with self.assertRaisesRegex(ValueError, "minCompatibleVersion"):
            manifest.validate(invalid_min)

    def test_online_compatible_cli_exit_codes(self):
        script = str(Path(__file__).with_name("manifest.py"))
        cur = self._v3_manifest("v0.5.0", "a")
        nxt = self._v3_manifest("v0.5.1", "b")
        bumped = copy.deepcopy(nxt)
        bumped["schema"]["gateway"] += 1
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            cur_p = root / "cur.json"
            nxt_p = root / "nxt.json"
            bump_p = root / "bump.json"
            import json as _json
            cur_p.write_text(_json.dumps(cur))
            nxt_p.write_text(_json.dumps(nxt))
            bump_p.write_text(_json.dumps(bumped))

            ok = subprocess.run(["python3", script, "online-compatible", str(nxt_p), str(cur_p)], capture_output=True)
            self.assertEqual(ok.returncode, 0, ok.stderr)

            missing = subprocess.run(["python3", script, "online-compatible", str(nxt_p), str(root / "missing.json")], capture_output=True)
            self.assertEqual(missing.returncode, 1)

            fenced = subprocess.run(["python3", script, "online-compatible", str(bump_p), str(cur_p)], capture_output=True)
            self.assertEqual(fenced.returncode, 1)

    def test_build_canary_plan_enforces_stateless_allowlist_and_isolation(self):
        compose_cfg = {
            "name": "teamie",
            "networks": {"private": {"internal": True}, "egress": {}},
            "services": {
                "marketplace": {
                    "image": "ghcr.io/zzqdeco/teamie-marketplace@sha256:" + "1" * 64,
                    "init": True,
                    "read_only": True,
                    "mem_limit": 67108864,
                    "memswap_limit": 67108864,
                    "pids_limit": 128,
                    "security_opt": ["no-new-privileges:true"],
                    "cap_drop": ["ALL"],
                    "tmpfs": ["/tmp:size=16m,mode=1777"],
                    "networks": {"private": None, "egress": None},
                    "environment": {
                        "HTTP_ADDR": ":8088",
                        "DATABASE_URL": "postgres://teamie_marketplace:" + "s" * 32 + "@postgres:5432/teamie_marketplace",
                    },
                    "volumes": [
                        {
                            "type": "bind",
                            "source": "/srv/teamie/config/feature-flags.json",
                            "target": "/etc/teamie/feature-flags.json",
                            "read_only": True,
                        }
                    ],
                    "healthcheck": {
                        "test": ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8088/readyz"]
                    },
                },
                "agent-runtime": {
                    "image": "ghcr.io/zzqdeco/teamie-agent-runtime@sha256:" + "2" * 64,
                    "networks": ["private", "egress"],
                },
                "sandbox": {
                    "image": "ghcr.io/zzqdeco/teamie-sandbox@sha256:" + "3" * 64,
                    "networks": ["private"],
                    "volumes": [{"type": "bind", "source": "/var/run/docker.sock", "target": "/var/run/docker.sock"}],
                },
            },
        }
        plan = manifest.build_canary_plan(compose_cfg, "marketplace")
        self.assertEqual(plan["container_name"], "teamie-marketplace-canary")
        self.assertEqual(plan["alias"], "marketplace-canary")
        self.assertEqual(plan["extra_networks"], ["teamie_egress"])
        self.assertIn("--read-only", plan["create_args"])
        self.assertIn("io.teamie.canary=true", plan["create_args"])
        self.assertNotIn("com.docker.compose.project=teamie", " ".join(plan["create_args"]))
        # Secrets must live in env_content, NEVER in create_args.
        self.assertNotIn("DATABASE_URL", " ".join(plan["create_args"]))
        self.assertIn("DATABASE_URL=", plan["env_content"])

        for forbidden in ("agent-runtime", "sandbox", "postgres", "redis", "caddy"):
            with self.subTest(forbidden=forbidden), self.assertRaises(ValueError):
                manifest.build_canary_plan(compose_cfg, forbidden)


class ServiceUpToDateRuntimeSettingsTest(unittest.TestCase):
    def _redis_base(self):
        image = "ghcr.io/zzqdeco/teamie-redis@sha256:" + "r" * 64
        config = {
            "name": "teamie",
            "networks": {"private": {"internal": True}},
            "volumes": {"redis_state": {}},
            "services": {
                "redis": {
                    "image": image,
                    "restart": "unless-stopped",
                    "read_only": True,
                    "init": False,
                    "mem_limit": 64 * 1024 * 1024,
                    "memswap_limit": 64 * 1024 * 1024,
                    "shm_size": 64 * 1024 * 1024,
                    "pids_limit": 32,
                    "cpus": 0.5,
                    "cpuset": "0",
                    "security_opt": ["no-new-privileges:true"],
                    "cap_drop": ["ALL"],
                    "cap_add": [],
                    "user": "redis",
                    "command": ["redis-server", "--save", "", "--appendonly", "no", "--maxmemory", "40mb"],
                    "tmpfs": ["/data:size=1m,mode=1777"],
                    "networks": {"private": None},
                    "environment": {"LOG_LEVEL": "info"},
                    "volumes": [{"type": "volume", "source": "redis_state", "target": "/var/lib/redis"}],
                    "logging": {"driver": "json-file", "options": {"max-size": "10m", "max-file": "3"}},
                    "healthcheck": {
                        "test": ["CMD", "redis-cli", "ping"],
                        "interval": "10s",
                        "timeout": "3s",
                        "retries": 6,
                    },
                }
            },
        }
        inspected = {
            "Id": "cid-redis",
            "State": {"Running": True, "Health": {"Status": "healthy"}},
            "Config": {
                "Image": image,
                "Env": ["PATH=/usr/local/bin:/usr/bin", "LOG_LEVEL=info"],
                "Entrypoint": ["docker-entrypoint.sh"],
                "Cmd": ["redis-server", "--save", "", "--appendonly", "no", "--maxmemory", "40mb"],
                "User": "redis",
                "WorkingDir": "/data",
                "Healthcheck": {
                    "Test": ["CMD", "redis-cli", "ping"],
                    "Interval": 10_000_000_000,
                    "Timeout": 3_000_000_000,
                    "Retries": 6,
                },
            },
            "HostConfig": {
                "Memory": 64 * 1024 * 1024,
                "MemorySwap": 64 * 1024 * 1024,
                "ShmSize": 64 * 1024 * 1024,
                "PidsLimit": 32,
                "NanoCpus": 500_000_000,
                "CpusetCpus": "0",
                "ReadonlyRootfs": True,
                "Init": False,
                "Privileged": False,
                "SecurityOpt": ["no-new-privileges:true"],
                "CapDrop": ["ALL"],
                "CapAdd": [],
                "Tmpfs": {"/data": "size=1m,mode=1777"},
                "PortBindings": {},
                "RestartPolicy": {"Name": "unless-stopped", "MaximumRetryCount": 0},
                "LogConfig": {"Type": "json-file", "Config": {"max-size": "10m", "max-file": "3"}},
            },
            "Mounts": [
                {"Type": "volume", "Name": "teamie_redis_state", "Destination": "/var/lib/redis", "RW": True}
            ],
            "NetworkSettings": {"Networks": {"teamie_private": {}}},
        }
        image_inspect = {
            "Config": {
                "Env": ["PATH=/usr/local/bin:/usr/bin"],
                "Entrypoint": ["docker-entrypoint.sh"],
                "Cmd": ["redis-server"],
                "User": "",
                "WorkingDir": "/data",
            }
        }
        return config, inspected, image_inspect

    def _eval_up_to_date(self, config, container_info, image_info):
        import json as _json
        from unittest import mock

        def fake_run(cmd, **kwargs):
            self.assertEqual(cmd[:2], ["docker", "ps"])
            return subprocess.CompletedProcess(cmd, 0, stdout="cid-redis\n", stderr="")

        def fake_check_output(cmd, **kwargs):
            if cmd[:3] == ["docker", "image", "inspect"]:
                return _json.dumps([image_info])
            if cmd[:2] == ["docker", "inspect"]:
                return _json.dumps([container_info])
            raise AssertionError(f"unexpected command {cmd}")

        with mock.patch.object(manifest.subprocess, "run", side_effect=fake_run), mock.patch.object(
            manifest.subprocess, "check_output", side_effect=fake_check_output
        ):
            return manifest.service_up_to_date(config, "redis")

    def test_detects_command_memory_and_runtime_setting_drifts(self):
        cfg, info, img_info = self._redis_base()
        self.assertTrue(self._eval_up_to_date(cfg, info, img_info))

        mutations = [
            ("command_changed", lambda s: s.update(command=["redis-server", "--maxmemory", "20mb"])),
            ("command_removed_to_image_default", lambda s: s.pop("command")),
            ("entrypoint_changed", lambda s: s.update(entrypoint=["/custom-entrypoint.sh"])),
            ("user_changed", lambda s: s.update(user="nobody")),
            ("user_removed_to_image_default", lambda s: s.pop("user")),
            ("mem_limit_changed", lambda s: s.update(mem_limit=32 * 1024 * 1024, memswap_limit=32 * 1024 * 1024)),
            ("memswap_changed", lambda s: s.update(memswap_limit=128 * 1024 * 1024)),
            ("memswap_removed", lambda s: s.pop("memswap_limit")),
            ("shm_size_changed", lambda s: s.update(shm_size=128 * 1024 * 1024)),
            ("pids_limit_changed", lambda s: s.update(pids_limit=64)),
            ("cpus_changed", lambda s: s.update(cpus=1.0)),
            ("cpuset_changed", lambda s: s.update(cpuset="0-1")),
            ("read_only_changed", lambda s: s.update(read_only=False)),
            ("init_changed", lambda s: s.update(init=True)),
            ("security_opt_changed", lambda s: s.update(security_opt=[])),
            ("cap_drop_changed", lambda s: s.update(cap_drop=[])),
            ("cap_add_changed", lambda s: s.update(cap_add=["NET_BIND_SERVICE"])),
            ("tmpfs_changed", lambda s: s.update(tmpfs=["/data:size=4m,mode=1777"])),
            ("ports_added", lambda s: s.update(ports=[{"target": 6379, "published": "6379", "protocol": "tcp"}])),
            ("restart_changed", lambda s: s.update(restart="always")),
            ("logging_changed", lambda s: s.update(logging={"driver": "json-file", "options": {"max-size": "50m"}})),
            ("healthcheck_test_changed", lambda s: s["healthcheck"].update(test=["CMD", "redis-cli", "info"])),
            ("healthcheck_interval_changed", lambda s: s["healthcheck"].update(interval="30s")),
            ("network_added", lambda s: s.update(networks={"private": None, "egress": None})),
            ("volume_ro_changed", lambda s: s.update(volumes=[{"type": "volume", "source": "redis_state", "target": "/var/lib/redis", "read_only": True}])),
            ("env_removed", lambda s: s.update(environment={})),
        ]
        for label, mut in mutations:
            with self.subTest(mutation=label):
                target_cfg = copy.deepcopy(cfg)
                mut(target_cfg["services"]["redis"])
                self.assertFalse(
                    self._eval_up_to_date(target_cfg, info, img_info),
                    f"expected service_up_to_date=False on {label}",
                )


class PushManifestV4Test(unittest.TestCase):
    def _v4_manifest(self, ver="v0.5.0", sha_char="a"):
        sha = sha_char * 40
        return {
            "manifestVersion": 4,
            "version": ver,
            "source": {
                "repository": "zzqDeco/teamie",
                "sha": sha,
                "mainSha": sha,
                "ref": "refs/heads/release/" + ver,
            },
            "createdAt": dt.datetime.now(dt.timezone.utc).isoformat(),
            "schema": dict(manifest.SCHEMA_V4),
            "storage": {"postgresMajor": 17},
            "featureFlags": {"revision": "im-collab-v2", "sha256": "f" * 64},
            "onlineRollout": True,
            "images": {
                svc: f"ghcr.io/zzqdeco/teamie-{svc}@sha256:" + sha_char * 64
                for svc in manifest.SERVICES_V4
            },
        }

    def test_v3_to_v4_transition_and_online_compatibility(self):
        v3 = self._v4_manifest("v0.4.11", "a")
        v3["manifestVersion"] = 3
        v3["schema"] = dict(manifest.SCHEMA_V3)
        del v3["images"]["push"]
        v4a = self._v4_manifest("v0.5.0", "b")
        v4b = self._v4_manifest("v0.5.1", "c")

        manifest.validate(v3)
        manifest.validate(v4a)
        manifest.check_transition(v4a, v3, v3)
        # v3 -> v4 must fence because manifestVersion and schema changed; v4 -> v4 is online-compatible.
        self.assertFalse(manifest.online_compatible(v4a, v3))
        self.assertTrue(manifest.online_compatible(v4b, v4a))
        with self.assertRaises(ValueError):
            manifest.check_transition(v3, v4a, rollback=True)

    def test_v4_identity_4_avatar_status_forward_upgrade_and_rollback_guard(self):
        previous = self._v4_manifest("v0.5.4", "a")
        previous["schema"]["identity"] = 3
        previous["schema"]["chat"] = 15
        current = self._v4_manifest("v0.5.5", "b")
        current["schema"]["identity"] = 4
        current["schema"]["chat"] = 15
        self.assertEqual(current["schema"]["identity"], 4)
        manifest.validate(previous)
        manifest.validate(current)
        manifest.check_transition(current, previous, previous)
        self.assertFalse(manifest.online_compatible(current, previous))
        with self.assertRaises(ValueError):
            manifest.check_transition(previous, current, rollback=True)

    def test_v4_identity_5_chat_16_perf_indexes_forward_upgrade_and_rollback_guard(self):
        previous = self._v4_manifest("v0.5.9", "a")
        previous["schema"]["identity"] = 4
        previous["schema"]["chat"] = 15
        current = self._v4_manifest("v0.5.10", "b")
        self.assertEqual(current["schema"]["identity"], 5)
        self.assertEqual(current["schema"]["chat"], 16)
        manifest.validate(previous)
        manifest.validate(current)
        manifest.check_transition(current, previous, previous)
        self.assertFalse(manifest.online_compatible(current, previous))
        with self.assertRaises(ValueError):
            manifest.check_transition(previous, current, rollback=True)

    def test_ensure_host_env_provisions_push_db_and_service_token(self):
        v4 = self._v4_manifest("v0.5.0", "a")
        with tempfile.TemporaryDirectory() as tmp:
            env_file = Path(tmp) / "production.env"
            env_file.write_text(
                "POSTGRES_MARKETPLACE_PASSWORD=" + "m" * 64 + "\n"
                "MARKETPLACE_DATABASE_URL=postgres://teamie_marketplace:" + "m" * 64 + "@postgres:5432/teamie_marketplace?sslmode=disable\n"
                "REALTIME_RPC_TOKEN=" + "r" * 64 + "\n",
                encoding="utf-8",
            )
            env_file.chmod(0o600)
            changed = manifest.ensure_host_env(str(env_file), v4)
            self.assertTrue(changed)
            text = env_file.read_text(encoding="utf-8")
            self.assertIn("POSTGRES_PUSH_PASSWORD=", text)
            self.assertIn("PUSH_DATABASE_URL=postgres://teamie_push:", text)
            self.assertIn("PUSH_SERVICE_TOKEN=", text)
            # Second run is idempotent.
            self.assertFalse(manifest.ensure_host_env(str(env_file), v4))

    def test_ensure_host_env_provisions_vapid_once_and_preserves_custom_values(self):
        v4 = self._v4_manifest("v0.5.3", "d")
        with tempfile.TemporaryDirectory() as tmp:
            env_file = Path(tmp) / "production.env"
            env_file.write_text(
                "APP_ORIGIN=https://teamie.example.com/\n"
                "POSTGRES_MARKETPLACE_PASSWORD=" + "m" * 64 + "\n"
                "MARKETPLACE_DATABASE_URL=postgres://teamie_marketplace:" + "m" * 64 + "@postgres:5432/teamie_marketplace?sslmode=disable\n"
                "POSTGRES_PUSH_PASSWORD=" + "p" * 64 + "\n"
                "PUSH_DATABASE_URL=postgres://teamie_push:" + "p" * 64 + "@postgres:5432/teamie_push?sslmode=disable\n"
                "PUSH_SERVICE_TOKEN=" + "s" * 64 + "\n"
                "REALTIME_RPC_TOKEN=" + "r" * 64 + "\n"
                "PUSH_VAPID_PUBLIC_KEY=\n"
                "PUSH_VAPID_PRIVATE_KEY=\n"
                "PUSH_VAPID_SUBJECT=\n",
                encoding="utf-8",
            )
            env_file.chmod(0o600)
            self.assertTrue(manifest.ensure_host_env(str(env_file), v4))
            first_text = env_file.read_text(encoding="utf-8")
            parsed = dict(
                line.split("=", 1)
                for line in first_text.splitlines()
                if "=" in line and not line.startswith("#")
            )
            pub = parsed["PUSH_VAPID_PUBLIC_KEY"]
            priv = parsed["PUSH_VAPID_PRIVATE_KEY"]
            sub = parsed["PUSH_VAPID_SUBJECT"]
            self.assertEqual(sub, "https://teamie.example.com")
            self.assertEqual(len(manifest._decode_base64url(pub, "pub")), 65)
            self.assertEqual(manifest._decode_base64url(pub, "pub")[0], 0x04)
            self.assertEqual(len(manifest._decode_base64url(priv, "priv")), 32)
            # Standard padded base64url VAPID keys remain accepted, matching Go's DecodeBase64URL.
            self.assertEqual(
                manifest._decode_base64url(pub + "==", "pub"),
                manifest._decode_base64url(pub, "pub"),
            )
            self.assertEqual(
                manifest._decode_base64url(priv + "=", "priv"),
                manifest._decode_base64url(priv, "priv"),
            )
            # Empty placeholder lines were updated in-place without duplicates.
            self.assertEqual(first_text.count("PUSH_VAPID_PUBLIC_KEY="), 1)
            self.assertEqual(first_text.count("PUSH_VAPID_PRIVATE_KEY="), 1)
            self.assertEqual(first_text.count("PUSH_VAPID_SUBJECT="), 1)
            # Subsequent deploys never rotate or rewrite VAPID keys.
            self.assertFalse(manifest.ensure_host_env(str(env_file), v4))
            self.assertEqual(env_file.read_text(encoding="utf-8"), first_text)

            # Partial VAPID config fails closed (never silently overwritten).
            env_file.write_text(
                "APP_ORIGIN=https://teamie.example.com\n"
                "POSTGRES_MARKETPLACE_PASSWORD=" + "m" * 64 + "\n"
                "MARKETPLACE_DATABASE_URL=postgres://teamie_marketplace:" + "m" * 64 + "@postgres:5432/teamie_marketplace?sslmode=disable\n"
                "POSTGRES_PUSH_PASSWORD=" + "p" * 64 + "\n"
                "PUSH_DATABASE_URL=postgres://teamie_push:" + "p" * 64 + "@postgres:5432/teamie_push?sslmode=disable\n"
                "PUSH_SERVICE_TOKEN=" + "s" * 64 + "\n"
                "REALTIME_RPC_TOKEN=" + "r" * 64 + "\n"
                "PUSH_VAPID_PUBLIC_KEY=" + pub + "\n",
                encoding="utf-8",
            )
            env_file.chmod(0o600)
            self.assertFalse(manifest.ensure_host_env(str(env_file), v4))

    def test_build_canary_plan_matches_runtime_settings_parity(self):
        cfg = {
            "name": "teamie",
            "networks": {"private": {"name": "teamie_private"}},
            "services": {
                "chat": {
                    "image": "ghcr.io/example/teamie-chat:v0.5.9",
                    "networks": ["private"],
                    "user": 0,
                    "mem_limit": "64m",
                    "mem_reservation": "32m",
                    "memswap_limit": -1,
                    "pids_limit": -1,
                    "nano_cpus": 500_000_000,
                    "cpu_shares": 512,
                    "cpu_quota": 50000,
                    "cpu_period": 100000,
                    "sysctls": {"net.core.somaxconn": "1024"},
                    "ulimits": {"nofile": {"soft": 4096, "hard": 8192}},
                    "volumes": [
                        {"type": "tmpfs", "target": "/tmp", "tmpfs": {"size": "16m", "mode": 0o1777}},
                    ],
                    "environment": ["B_VAR=two", "A_VAR=one"],
                    "healthcheck": {"test": "curl -fsS http://127.0.0.1:8082/healthz"},
                    "entrypoint": "/bin/sh -c",
                    "command": "echo ok",
                },
                "web": {
                    "image": "ghcr.io/example/teamie-web:v0.5.9",
                    "networks": ["private"],
                    "privileged": True,
                },
                "push": {
                    "image": "ghcr.io/example/teamie-push:v0.5.9",
                    "networks": ["private"],
                    "healthcheck": {"disable": True},
                    "entrypoint": "",
                },
            },
        }
        plan = manifest.build_canary_plan(cfg, "chat")
        args = plan["create_args"]
        self.assertIn("--user", args)
        self.assertEqual(args[args.index("--user") + 1], "0")
        self.assertEqual(args[args.index("--memory") + 1], str(64 * 1024 * 1024))
        self.assertEqual(args[args.index("--memory-reservation") + 1], str(32 * 1024 * 1024))
        self.assertEqual(args[args.index("--memory-swap") + 1], "-1")
        self.assertNotIn("--pids-limit", args)
        self.assertEqual(args[args.index("--cpus") + 1], "0.5")
        self.assertEqual(args[args.index("--cpu-shares") + 1], "512")
        self.assertEqual(args[args.index("--cpu-quota") + 1], "50000")
        self.assertEqual(args[args.index("--cpu-period") + 1], "100000")
        self.assertIn("net.core.somaxconn=1024", args)
        self.assertIn("nofile=4096:8192", args)
        self.assertIn(f"/tmp:size={16 * 1024 * 1024},mode=1777", args)
        self.assertEqual(args[args.index("--health-cmd") + 1], "curl -fsS http://127.0.0.1:8082/healthz")
        self.assertEqual(args[args.index("--entrypoint") + 1], "/bin/sh")
        self.assertEqual(plan["command"], ["-c", "echo", "ok"])
        self.assertEqual(plan["env_content"], "A_VAR=one\nB_VAR=two\n")

        with self.assertRaises(ValueError):
            manifest.build_canary_plan(cfg, "web")

        push_plan = manifest.build_canary_plan(cfg, "push")
        self.assertIn("--no-healthcheck", push_plan["create_args"])
        self.assertEqual(push_plan["create_args"][push_plan["create_args"].index("--entrypoint") + 1], "")


if __name__ == "__main__": unittest.main()
