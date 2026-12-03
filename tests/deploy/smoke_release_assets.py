#!/usr/bin/env python3
"""Exercise public assets on a clean Linux/amd64 consumer with no Go or network."""

from contextlib import contextmanager
from http.cookiejar import CookieJar
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import subprocess
import sys
from tempfile import TemporaryDirectory
import time
from urllib.error import URLError
from urllib.request import HTTPCookieProcessor, ProxyHandler, Request, build_opener


@contextmanager
def seeded_gate(dbguard, state, project):
    """Start the packaged server and obtain a real passport through its public API."""
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    address = f"127.0.0.1:{port}"
    url = f"http://{address}"
    metrics_token = secrets.token_hex(32)
    with (state / "server.log").open("w+", encoding="utf-8") as log:
        server = subprocess.Popen(
            [dbguard], cwd=state, stdout=log, stderr=subprocess.STDOUT,
            env=dict({k: os.environ[k] for k in ("PATH", "SYSTEMROOT") if k in os.environ},
                     CHANGEGUARD_ENV_PROFILE="development", CHANGEGUARD_LISTEN_ADDRESS=address,
                     CHANGEGUARD_STORE_MODE="file", CHANGEGUARD_ENABLE_DEMO_ACCOUNTS="true",
                     CHANGEGUARD_PASSPORT_HMAC_SECRET=secrets.token_hex(32),
                     CHANGEGUARD_METRICS_TOKEN=metrics_token, CHANGEGUARD_WORKERS="0"),
        )
        try:
            http = build_opener(ProxyHandler({}))
            for _ in range(100):
                if server.poll() is not None:
                    raise RuntimeError("packaged core exited during startup")
                try:
                    with http.open(url + "/health/ready", timeout=1):
                        break
                except URLError:
                    time.sleep(0.1)
            else:
                raise RuntimeError("packaged core did not become ready")

            def call(client, path, payload=None, csrf=""):
                data = None if payload is None else json.dumps(payload).encode()
                request = Request(url + path, data, {"Content-Type": "application/json", "X-CSRF-Token": csrf})
                with client.open(request, timeout=5) as response:
                    return json.load(response)

            def login(role):
                client = build_opener(ProxyHandler({}), HTTPCookieProcessor(CookieJar()))
                session = call(client, "/api/auth/login", {"email": f"{role}@example.com", "password": "Demo1234"})
                return client, session["csrf_token"]

            developer, developer_csrf = login("developer")
            reviewer, reviewer_csrf = login("reviewer")
            config = "debug: false\nauth_enabled: true\ntls_verify: true\n"
            (project / "app.yaml").write_bytes(config.encode())
            artifact = {"kind": "CONFIG", "name": "app.yaml", "language": "YAML", "source": "app.yaml"}
            manifest = {"environment": "production", "change_type": "配置变更",
                        "rollback_plan": "restore the previously approved configuration"}
            (project / ".changeguard.json").write_text(json.dumps(dict(
                manifest, version=1, artifacts=[dict(artifact, path="app.yaml")],
            )), encoding="utf-8")
            change = call(developer, "/api/changes", dict(
                manifest, title="Release asset smoke test", application_id="app_order",
                artifacts=[dict(artifact, content=config)], release_plan={
                    "strategy": "金丝雀发布", "observation_minutes": 15, "success_metrics": ["HTTP 5xx"],
                },
            ), developer_csrf)
            path = "/api/changes/" + change["id"]
            assert call(developer, path + "/submit", {}, developer_csrf)["status"] == "WAITING_APPROVAL"
            call(reviewer, path + "/approve", {"comment": "isolated smoke test"}, reviewer_csrf)
            credential = call(reviewer, path + "/passports", {"ttl_seconds": 180}, reviewer_csrf)

            def gate_requests():
                request = Request(url + "/metrics", headers={"Authorization": "Bearer " + metrics_token})
                with http.open(request, timeout=5) as response:
                    return [line for line in response.read().decode().splitlines()
                            if line.startswith("dbguard_http_requests_total{") and 'route="/api/gate/' in line]

            yield url, credential, gate_requests, lambda: call(reviewer, path)["status"]
        except Exception:
            log.seek(0)
            print(log.read(), file=sys.stderr)
            raise
        finally:
            server.terminate()
            try:
                server.wait(timeout=10)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()


def exercise_gate(gate, project, env, credential, gate_requests, change_status):
    def run(command):
        return json.loads(subprocess.check_output([gate, command, "-manifest", ".changeguard.json"],
                                                  cwd=project, env=env, timeout=20))

    assert run("digest")["artifact_sha256"] == credential["passport"]["artifact_sha256"]
    assert gate_requests() == [], "digest contacted Gate"
    verified = run("verify")
    assert verified["code"] == "GATE_ALLOWED" and verified["passport"]["status"] == "ACTIVE"
    assert change_status() == "APPROVED"
    consumed = run("consume")
    assert consumed["code"] == "GATE_ALLOWED" and consumed["passport"]["status"] == "CONSUMED"
    assert consumed["passport"]["consumed_by"] == env["CI_JOB_ID"]
    assert change_status() == "COMPLETED"
    assert gate_requests() == [
        'dbguard_http_requests_total{method="POST",route="/api/gate/consume",status="200"} 1',
        'dbguard_http_requests_total{method="POST",route="/api/gate/verify",status="200"} 1',
    ]
    print("Downloaded CLI: digest matched, verify left passport active, consume completed the change.")


def main(assets, tag, downloader):
    assert sys.platform == "linux" and os.uname().machine == "x86_64"
    assert shutil.which("go") is None and not Path("/usr/local/go/bin/go").exists(), "consumer must not have Go"
    assert re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag)
    release_id = "changeguard-" + tag[1:].replace(".", "-")
    archive = release_id + ".tar.gz"
    gate_asset = release_id.replace("changeguard-", "changeguard-gate-", 1) + "-linux-amd64"
    assets, downloader = Path(assets).resolve(), Path(downloader).resolve()
    with TemporaryDirectory(prefix="changeguard-release-smoke-") as temp:
        root = Path(temp)
        download, bad, good, corrupt, project, tools, state = (
            root / name for name in ("archive", "bad", "good", "corrupt", "business-repo", "tools", "state")
        )
        for directory in (download, bad, good, corrupt, project, tools, state):
            directory.mkdir()
        for name in (archive, archive + ".sha256"):
            shutil.copyfile(assets / name, download / name)
        # Use the published sidecar as-is, from a different directory.
        subprocess.run(["sha256sum", "-c", archive + ".sha256"], cwd=download, check=True)
        member = f"{release_id}/dbguard"
        subprocess.run(["tar", "-xzf", archive, member], cwd=download, check=True)

        # Only the download transport is substituted: run the GitLab installer
        # unchanged, with copies of the exact files that would be published.
        curl = tools / "curl"
        curl.write_text('''#!/bin/bash
set -euo pipefail
url="${!#}"
asset="${url##*/}"
[[ "$url" == "https://github.com/kyfd/changeguard/releases/download/$SMOKE_TAG/$asset" ]]
[[ "${@: -2:1}" == "$asset" ]]
install -m 0600 -- "$SMOKE_DOWNLOADS/$asset" "$asset"
''', encoding="utf-8")
        curl.chmod(0o755)
        (corrupt / gate_asset).write_text('#!/bin/bash\ntouch "$SMOKE_EXECUTED"\n', encoding="utf-8")
        shutil.copyfile(assets / (gate_asset + ".sha256"), corrupt / (gate_asset + ".sha256"))
        executed = root / "downloaded-payload-ran"
        with seeded_gate(download / member, state, project) as (url, credential, requests, status):
            env = dict(os.environ, PATH=f"{tools}:{os.environ['PATH']}", LC_ALL="C", NO_PROXY="127.0.0.1",
                       SMOKE_TAG=tag, SMOKE_EXECUTED=str(executed), CI_JOB_ID="1001",
                       CHANGEGUARD_URL=url, CHANGEGUARD_TOKEN=credential["token"])

            # The same fail-fast sequence as the consumer, with an executable
            # sentinel in place of the original download and its intact checksum.
            rejected = subprocess.run(
                ["bash", "-ec", 'bash "$1" "$2" "$3"\n"$3/changeguard-gate" digest -manifest .changeguard.json',
                 "smoke", downloader, tag, bad], cwd=project, capture_output=True, text=True,
                env=dict(env, SMOKE_DOWNLOADS=str(corrupt)), timeout=20,
            )
            assert rejected.returncode != 0 and f"{gate_asset}: FAILED" in rejected.stdout, rejected.stdout
            assert not executed.exists() and not (bad / "changeguard-gate").exists()
            assert not os.access(bad / gate_asset, os.X_OK) and requests() == []
            print("Corrupted CLI was rejected by SHA-256 before execution or any Gate request.")

            subprocess.run(["bash", downloader, tag, good], cwd=project, check=True, timeout=20,
                           env=dict(env, SMOKE_DOWNLOADS=str(assets)))
            assert not (project / "go.mod").exists()
            exercise_gate(good / "changeguard-gate", project, env, credential, requests, status)


if __name__ == "__main__":
    main(*sys.argv[1:])
