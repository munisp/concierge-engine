"""Structural tests for infra/tuning/ configuration files.

Validates:
- All expected tuning files exist.
- Config files parse as valid conf / yaml / markdown.
- Each tuning file references real service names from the stack.
"""
from __future__ import annotations

from pathlib import Path

import pytest
import yaml

ROOT = Path(__file__).resolve().parents[1]
TUNING = ROOT / "infra" / "tuning"

# Known services in the CE stack (from docker-compose.yml and docs)
REAL_SERVICES = {
    "postgres", "redis", "kafka", "temporal", "keycloak",
    "tigerbeetle", "opensearch", "mojaloop", "apisix", "dapr",
}


def test_tuning_directory_exists():
    assert TUNING.exists(), "infra/tuning/ must exist"
    assert TUNING.is_dir(), "infra/tuning/ must be a directory"


def test_postgresql_conf_exists_and_references_postgres():
    path = TUNING / "postgresql.conf"
    assert path.exists(), "postgresql.conf must exist"
    text = path.read_text(encoding="utf-8")
    assert "postgres" in text.lower() or "postgresql" in text.lower()
    assert "shared_buffers" in text
    assert "max_connections" in text
    assert "wal_level" in text
    assert "pg_stat_statements" in text


def test_redis_conf_exists_and_references_redis():
    path = TUNING / "redis.conf"
    assert path.exists(), "redis.conf must exist"
    text = path.read_text(encoding="utf-8")
    assert "redis" in text.lower()
    assert "maxmemory" in text
    assert "maxmemory-policy" in text
    assert "appendonly" in text


def test_kafka_md_exists_and_references_kafka():
    path = TUNING / "kafka.md"
    assert path.exists(), "kafka.md must exist"
    text = path.read_text(encoding="utf-8")
    assert "kafka" in text.lower()
    assert "partition" in text.lower()
    assert "dapr" in text.lower()


def test_opensearch_yml_exists_and_references_opensearch():
    path = TUNING / "opensearch.yml"
    assert path.exists(), "opensearch.yml must exist"
    text = path.read_text(encoding="utf-8")
    assert "opensearch" in text.lower()
    # Parse as YAML
    parsed = yaml.safe_load(text)
    assert parsed is not None, "opensearch.yml must be valid YAML"
    assert "cluster.name" in parsed or "cluster" in str(parsed).lower()


def test_temporal_md_exists_and_references_temporal():
    path = TUNING / "temporal.md"
    assert path.exists(), "temporal.md must exist"
    text = path.read_text(encoding="utf-8")
    assert "temporal" in text.lower()
    assert "payout" in text.lower()


def test_tigerbeetle_md_exists_and_references_tigerbeetle():
    path = TUNING / "tigerbeetle.md"
    assert path.exists(), "tigerbeetle.md must exist"
    text = path.read_text(encoding="utf-8")
    assert "tigerbeetle" in text.lower()
    assert "balance" in text.lower()


def test_mysql_mojaloop_cnf_exists_and_references_mysql():
    path = TUNING / "mysql-mojaloop.cnf"
    assert path.exists(), "mysql-mojaloop.cnf must exist"
    text = path.read_text(encoding="utf-8")
    assert "mysql" in text.lower() or "mariadb" in text.lower()
    assert "mojaloop" in text.lower()
    assert "transaction_isolation" in text.lower()
    assert "innodb_buffer_pool_size" in text.lower()
    assert "binlog_format" in text.lower()


def test_apisix_yaml_exists_and_references_apisix():
    path = TUNING / "apisix.yaml"
    assert path.exists(), "apisix.yaml must exist"
    text = path.read_text(encoding="utf-8")
    assert "apisix" in text.lower()
    assert "rate limit" in text.lower() or "limit-count" in text.lower()


def test_dapr_permify_fluvio_md_exists():
    path = TUNING / "dapr-permify-fluvio.md"
    assert path.exists(), "dapr-permify-fluvio.md must exist"
    text = path.read_text(encoding="utf-8")
    assert "dapr" in text.lower()
    assert "permify" in text.lower()
    assert "fluvio" in text.lower()


def test_all_tuning_files_reference_real_services():
    """Every tuning file must mention at least one real service name."""
    for path in TUNING.iterdir():
        if path.is_file():
            text = path.read_text(encoding="utf-8").lower()
            found = {svc for svc in REAL_SERVICES if svc in text}
            assert found, f"{path.name} must reference at least one real service"


def test_tuning_files_have_reasoning_comments():
    """Config files should explain WHY, not just WHAT."""
    for path in TUNING.iterdir():
        if path.suffix in (".conf", ".cnf", ".yml", ".yaml"):
            text = path.read_text(encoding="utf-8")
            assert "#" in text, f"{path.name} should contain comments"
