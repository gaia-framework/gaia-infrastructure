"""Generate a fresh operator-owned media configuration outside the repository."""

import argparse
import base64
import hashlib
import ipaddress
import json
import os
import re
import secrets
import subprocess
from pathlib import Path
from urllib.parse import urlsplit


def prepare_seaweed(out, ns, write):
    def cert(*args):
        subprocess.run(
            ["openssl", *args], cwd=out, check=True, stdout=subprocess.DEVNULL
        )

    access, storage_secret = secrets.token_hex(12), secrets.token_hex(32)
    bucket = "gaia-realtime-media"
    write(
        "seaweed-s3.json",
        {
            "identities": [
                {
                    "name": "gaia-staging",
                    "credentials": [{"accessKey": access, "secretKey": storage_secret}],
                    "actions": [
                        f"{action}:{bucket}" for action in ("Read", "Write", "List")
                    ],
                }
            ]
        },
    )
    host = "media-seaweedfs." + ns + ".svc"
    cert(
        "req",
        "-x509",
        "-newkey",
        "rsa:2048",
        "-nodes",
        "-keyout",
        "ca.key",
        "-out",
        "ca.crt",
        "-days",
        "90",
        "-subj",
        "/CN=GAIA staging lab CA",
        "-addext",
        "basicConstraints=critical,CA:TRUE",
    )
    cert(
        "req",
        "-new",
        "-newkey",
        "rsa:2048",
        "-nodes",
        "-keyout",
        "private.key",
        "-out",
        "server.csr",
        "-subj",
        "/CN=media-seaweedfs",
    )
    write(
        "extensions",
        "basicConstraints=critical,CA:FALSE\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:media-seaweedfs,DNS:"
        + host
        + "\n",
    )
    cert(
        "x509",
        "-req",
        "-in",
        "server.csr",
        "-CA",
        "ca.crt",
        "-CAkey",
        "ca.key",
        "-CAcreateserial",
        "-out",
        "public.crt",
        "-days",
        "60",
        "-extfile",
        "extensions",
    )
    ca_path = "/etc/gaia/realtime-media/ca.crt"
    return {
        "REALTIME_MEDIA_STAGING_PROVIDER": "s3",
        "REALTIME_MEDIA_STAGING_ENDPOINT": "https://" + host + ":8333",
        "REALTIME_MEDIA_STAGING_REGION": "us-east-1",
        "REALTIME_MEDIA_STAGING_BUCKET": bucket,
        "REALTIME_MEDIA_STAGING_FORCE_PATH_STYLE": "true",
        "REALTIME_MEDIA_STAGING_ACCESS_KEY": access,
        "REALTIME_MEDIA_STAGING_SECRET_KEY": storage_secret,
        "REALTIME_MEDIA_STAGING_TLS_CA_PATH": ca_path,
        "NODE_EXTRA_CA_CERTS": ca_path,
    }


def azure_settings(parser, args):
    if args.storage == "seaweedfs":
        if args.azure_account or args.container or args.azure_account_key_file:
            parser.error("Azure storage options require --storage azure-blob")
        return None
    if not re.fullmatch(r"[a-z0-9]{3,24}", args.azure_account or ""):
        parser.error("Supply a valid Azure storage account name")
    container = args.container or ""
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]{1,61}[a-z0-9]", container) or "--" in container:
        parser.error("Supply a valid Azure Blob container name")
    try:
        key = (
            args.azure_account_key_file.read_text(encoding="utf-8").strip()
            if args.azure_account_key_file
            else os.environ.get("REALTIME_MEDIA_STAGING_ACCOUNT_KEY", "")
        )
        if len(base64.b64decode(key, validate=True)) != 64:
            raise ValueError()
    except (OSError, ValueError):
        parser.error("Supply the Azure account key in a private file or REALTIME_MEDIA_STAGING_ACCOUNT_KEY")
    return {
        "REALTIME_MEDIA_STAGING_PROVIDER": "azure",
        "REALTIME_MEDIA_STAGING_ACCOUNT_NAME": args.azure_account,
        "REALTIME_MEDIA_STAGING_ACCOUNT_KEY": key,
        "REALTIME_MEDIA_STAGING_BUCKET": args.container,
    }


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--directory", required=True, type=Path)
    p.add_argument("--namespace", required=True)
    p.add_argument("--rtc-ip", required=True, type=ipaddress.IPv4Address)
    p.add_argument("--viewer-url", required=True)
    p.add_argument("--whip-url", required=True)
    p.add_argument("--webhook-url", required=True)
    p.add_argument("--storage", choices=["seaweedfs", "azure-blob"], default="seaweedfs")
    p.add_argument("--azure-account")
    p.add_argument("--container")
    p.add_argument("--azure-account-key-file", type=Path)
    args = p.parse_args()
    azure = azure_settings(p, args)
    ns = args.namespace
    if len(ns) > 63 or not re.fullmatch(r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?", ns):
        p.error("Supply a Kubernetes namespace name")
    if (
        args.rtc_ip.is_unspecified
        or args.rtc_ip.is_loopback
        or args.rtc_ip.is_multicast
    ):
        p.error("Supply the node's reachable LAN or public unicast address")
    for url, schemes in [
        (args.viewer_url, {"wss"}),
        (args.whip_url, {"https"}),
        (args.webhook_url, {"http", "https"}),
    ]:
        parsed = urlsplit(url)
        if (
            parsed.scheme not in schemes
            or not parsed.hostname
            or parsed.username
            or parsed.password
            or parsed.fragment
            or parsed.query
            or any(ord(c) < 33 for c in url)
        ):
            p.error(
                "Expected an absolute endpoint without credentials, whitespace, query or fragment"
            )
    if urlsplit(args.viewer_url).path not in ("", "/") or not urlsplit(
        args.whip_url
    ).path.endswith("/whip"):
        p.error("Supply a viewer base URL and a WHIP endpoint ending in /whip")
    out = args.directory.resolve()
    if any((d / ".git").exists() for d in [out, *out.parents]):
        p.error("Select a new private directory outside a Git checkout")
    os.umask(0o077)
    try:
        out.mkdir(mode=0o700, parents=True, exist_ok=False)
    except FileExistsError:
        p.error("Select a new directory. Existing credentials must be preserved.")

    def write(name, value):
        (out / name).write_text(
            value if isinstance(value, str) else json.dumps(value, indent=2),
            encoding="utf-8",
        )

    key, secret, password = (
        secrets.token_hex(12),
        secrets.token_hex(32),
        secrets.token_hex(32),
    )
    redis = {"address": "media-redis:6379", "password": password}
    ws = "ws://media-livekit:7880"
    write(
        "livekit.yaml",
        {
            "port": 7880,
            "redis": redis,
            "keys": {key: secret},
            "rtc": {
                "node_ip": str(args.rtc_ip),
                "use_external_ip": False,
                "advertise_internal_ip": True,
                "tcp_port": 7881,
                "udp_port": 7882,
            },
            "ingress": {"whip_base_url": args.whip_url},
            "webhook": {"api_key": key, "urls": [args.webhook_url]},
        },
    )
    common = {"api_key": key, "api_secret": secret, "ws_url": ws, "redis": redis}
    write(
        "ingress.yaml",
        {
            **common,
            "health_port": 8082,
            "whip_proxy_enabled": True,
            "rtc_config": {"force_tcp": True, "tcp_port": 7885},
            "cpu_cost": {"whip_bypass_transcoding_cpu_cost": 0.1},
        },
    )
    write("egress.yaml", {**common, "health_port": 8081})
    write(
        "users.acl",
        "user default on #"
        + hashlib.sha256(password.encode()).hexdigest()
        + " ~* &* +@all\n",
    )
    env = {
        "REALTIME_MEDIA_ENABLED": "true",
        "REALTIME_MEDIA_API_KEY": key,
        "REALTIME_MEDIA_API_SECRET": secret,
        "REALTIME_MEDIA_API_URL": f"http://media-livekit.{ns}.svc:7880",
        "REALTIME_MEDIA_WEBSOCKET_URL": args.viewer_url,
        "REALTIME_MEDIA_WEBHOOK_PUBLIC_URL": args.webhook_url,
        "REALTIME_MEDIA_ALLOW_INSECURE_CLUSTER_ENDPOINTS": "true",
    }
    env.update(azure if azure is not None else prepare_seaweed(out, ns, write))
    write("backend.env", "".join(f"{k}={v}\n" for k, v in env.items()))
    manifest = {
        "apiVersion": "kustomize.config.k8s.io/v1beta1",
        "kind": "Kustomization",
        "namespace": ns,
        "generatorOptions": {"disableNameSuffixHash": True},
        "secretGenerator": [
            {
                "name": "media-config",
                "files": ["livekit.yaml", "ingress.yaml", "egress.yaml"],
            },
            {"name": "media-redis-auth", "files": ["users.acl"]},
            {"name": "media-backend", "envs": ["backend.env"]},
        ],
    }
    if azure is None:
        manifest["secretGenerator"].extend([
            {"name": "media-seaweed-iam", "files": ["seaweed-s3.json"]},
            {
                "name": "media-staging-ca",
                "files": ["ca.crt", "public.crt", "private.key"],
            },
        ])
        manifest["configMapGenerator"] = [{"name": "media-staging-trust", "files": ["ca.crt"]}]
    write("kustomization.yaml", manifest)
    print(
        "Created private configuration. Apply it only to the selected workload cluster."
    )


if __name__ == "__main__":
    main()
