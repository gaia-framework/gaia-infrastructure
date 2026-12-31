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


CA_KEY = "ca.key"
CA_CERTIFICATE = "ca.crt"


def issue_certificate(out, write, service, ns, prefix=""):
    def cert(*args):
        subprocess.run(
            ["openssl", *args], cwd=out, check=True, stdout=subprocess.DEVNULL
        )

    host = f"{service}.{ns}.svc"
    # The CA key stays outside Kubernetes. Each workload gets only its own leaf key.
    if not (out / CA_KEY).exists():
        cert(
            "req",
            "-x509",
            "-newkey",
            "rsa:2048",
            "-nodes",
            "-keyout",
            CA_KEY,
            "-out",
            CA_CERTIFICATE,
            "-days",
            "90",
            "-subj",
            "/CN=GAIA media lab CA",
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
        prefix + "private.key",
        "-out",
        prefix + "server.csr",
        "-subj",
        "/CN=" + service,
    )
    write(
        "extensions",
        "basicConstraints=critical,CA:FALSE\nextendedKeyUsage=serverAuth\n"
        f"subjectAltName=DNS:{service},DNS:{host}\n",
    )
    cert(
        "x509",
        "-req",
        "-in",
        prefix + "server.csr",
        "-CA",
        CA_CERTIFICATE,
        "-CAkey",
        CA_KEY,
        "-CAcreateserial",
        "-out",
        prefix + "public.crt",
        "-days",
        "60",
        "-extfile",
        "extensions",
    )


def prepare_seaweed(out, ns, write):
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
    issue_certificate(out, write, "media-seaweedfs", ns)
    host = "media-seaweedfs." + ns + ".svc"
    ca_path = "/etc/gaia/realtime-media/ca.crt"
    return {
        "REALTIME_MEDIA_TEMP_STORAGE_PROVIDER": "s3",
        "REALTIME_MEDIA_TEMP_STORAGE_ENDPOINT": "https://" + host + ":8333",
        "REALTIME_MEDIA_TEMP_STORAGE_REGION": "us-east-1",
        "REALTIME_MEDIA_TEMP_STORAGE_BUCKET": bucket,
        "REALTIME_MEDIA_TEMP_STORAGE_FORCE_PATH_STYLE": "true",
        "REALTIME_MEDIA_TEMP_STORAGE_ACCESS_KEY": access,
        "REALTIME_MEDIA_TEMP_STORAGE_SECRET_KEY": storage_secret,
        "REALTIME_MEDIA_TEMP_STORAGE_TLS_CA_PATH": ca_path,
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
    current = os.environ.get("REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY")
    legacy = os.environ.get("REALTIME_MEDIA_STAGING_ACCOUNT_KEY")
    if not args.azure_account_key_file and current and legacy and current != legacy:
        parser.error("Conflicting Azure account keys. Supply one value or a key file.")
    try:
        key = (
            args.azure_account_key_file.read_text(encoding="utf-8").strip()
            if args.azure_account_key_file
            else current or legacy or ""
        )
        if len(base64.b64decode(key, validate=True)) != 64:
            raise ValueError()
    except (OSError, ValueError):
        parser.error("Supply the Azure account key in a private file or REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY")
    return {
        "REALTIME_MEDIA_TEMP_STORAGE_PROVIDER": "azure",
        "REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_NAME": args.azure_account,
        "REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY": key,
        "REALTIME_MEDIA_TEMP_STORAGE_BUCKET": args.container,
    }


def endpoint(parser, url, schemes):
    try:
        parsed = urlsplit(url)
        if (
            parsed.scheme in schemes
            and parsed.hostname
            and parsed.port != 0
            and parsed.username is None
            and parsed.password is None
            and not any(c in url for c in "?#\\")
            and not any(c.isspace() or ord(c) < 32 for c in url)
        ):
            return parsed
    except ValueError:
        pass
    parser.error("Expected a valid endpoint without credentials, whitespace, query or fragment")


def cluster_service(host):
    labels = host.removesuffix(".").split(".")
    # Numeric single labels can be interpreted as IPv4 addresses by URL parsers.
    if len(labels) == 1 and re.fullmatch(r"\d+|0x[0-9a-f]*", labels[0], re.ASCII):
        return False
    if len(labels) > 1 and labels[-1] != "svc" and labels[-3:] != ["svc", "cluster", "local"]:
        return False
    return all(re.fullmatch(r"[a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?", label) for label in labels)


def parse_arguments():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--directory", required=True, type=Path)
    p.add_argument("--namespace", required=True)
    p.add_argument("--rtc-ip", required=True, type=ipaddress.IPv4Address)
    p.add_argument("--viewer-url", required=True)
    p.add_argument("--whip-url", required=True)
    p.add_argument("--webhook-url", required=True)
    p.add_argument(
        "--livekit-api-url",
        help="Use a private HTTPS origin (scheme, host and optional port) or the original mesh-protected cluster service",
    )
    p.add_argument("--storage", choices=["seaweedfs", "azure-blob"], default="seaweedfs")
    p.add_argument("--azure-account")
    p.add_argument("--container")
    p.add_argument("--azure-account-key-file", type=Path)
    return p, p.parse_args()


def validate_endpoints(p, args):
    ns = args.namespace
    if len(ns) > 63 or not re.fullmatch(r"[a-z0-9](?:[-a-z0-9]*[a-z0-9])?", ns):
        p.error("Supply a Kubernetes namespace name")
    if (
        args.rtc_ip.is_unspecified
        or args.rtc_ip.is_loopback
        or args.rtc_ip.is_multicast
    ):
        p.error("Supply the node's reachable LAN or public unicast address")
    viewer = endpoint(p, args.viewer_url, {"wss"})
    whip = endpoint(p, args.whip_url, {"https"})
    webhook = endpoint(p, args.webhook_url, {"https", "http"})
    if webhook.scheme == "http" and not cluster_service(webhook.hostname):
        p.error("Use HTTPS for webhooks outside Kubernetes")
    if viewer.path not in ("", "/") or not whip.path.endswith("/whip"):
        p.error("Supply a viewer base URL and a WHIP endpoint ending in /whip")
    api_url, issue_api_certificate, insecure_api = livekit_origin(p, ns, args.livekit_api_url)
    return api_url, issue_api_certificate, insecure_api or webhook.scheme == "http"


def livekit_origin(p, ns, api_override):
    service = f"media-livekit.{ns}.svc"
    issue_api_certificate = api_override is None
    api_url = f"https://{service}:8443" if issue_api_certificate else api_override
    api = endpoint(p, api_url, {"https", "http"})
    if api.path not in ("", "/"):
        p.error("Supply a LiveKit API origin without a path prefix. The SDK sends requests to /twirp/ at the host root.")
    if api.scheme == "http":
        if api.hostname != service or api.port != 7880:
            p.error("HTTP is restricted to the original LiveKit service on port 7880 in this namespace")
        print("Using the original cluster HTTP API. Protect transport with an encrypted service mesh.")
    return api_url, issue_api_certificate, api.scheme == "http"


def create_directory(p, directory):
    out = directory.resolve()
    if any((d / ".git").exists() for d in [out, *out.parents]):
        p.error("Select a new private directory outside a Git checkout")
    os.umask(0o077)
    try:
        out.mkdir(mode=0o700, parents=True, exist_ok=False)
    except FileExistsError:
        p.error("Select a new directory. Existing credentials must be preserved.")

    return out


def main():
    parser, args = parse_arguments()
    azure = azure_settings(parser, args)
    api_url, issue_api_certificate, insecure_cluster = validate_endpoints(parser, args)
    ns = args.namespace
    out = create_directory(parser, args.directory)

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
        "REALTIME_MEDIA_API_URL": api_url,
        "REALTIME_MEDIA_WEBSOCKET_URL": args.viewer_url,
        "REALTIME_MEDIA_WEBHOOK_PUBLIC_URL": args.webhook_url,
        "REALTIME_MEDIA_ALLOW_INSECURE_CLUSTER_ENDPOINTS": str(insecure_cluster).lower(),
    }
    env.update(azure if azure is not None else prepare_seaweed(out, ns, write))
    if issue_api_certificate:
        issue_certificate(out, write, "media-livekit", ns, "api-")
        env["NODE_EXTRA_CA_CERTS"] = "/etc/gaia/media-api/ca.crt"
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
                "files": [CA_CERTIFICATE, "public.crt", "private.key"],
            },
        ])
        manifest["configMapGenerator"] = [{"name": "media-staging-trust", "files": [CA_CERTIFICATE]}]
    if issue_api_certificate:
        manifest["secretGenerator"].append({
            "name": "media-api-tls",
            "type": "kubernetes.io/tls",
            "files": ["tls.crt=api-public.crt", "tls.key=api-private.key"],
        })
        manifest.setdefault("configMapGenerator", []).append(
            {"name": "media-api-trust", "files": [CA_CERTIFICATE]}
        )
    write("kustomization.yaml", manifest)
    print(
        "Created private configuration. Apply it only to the selected workload cluster."
    )


if __name__ == "__main__":
    main()
