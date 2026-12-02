# Connected-device video and audio on Kubernetes

Choose a temporary recording destination: this guide deploys **SeaweedFS (S3)** on your cluster. For a new or existing private container, use [Azure Blob Storage for recordings and snapshots](azure-blob.md). Both use the same LiveKit publishing and viewing services.

Use this optional example to view a device live and record a clip on a Linux Kubernetes cluster. The device still pairs with GAIA and receives commands over its configured WebSocket or MQTT transport. For live media, GAIA issues a short-lived publisher grant. The device sends audio and video to LiveKit over WebRTC. An authorized viewer gets a separate, subscribe-only room grant.

| Component | Purpose |
| --- | --- |
| LiveKit Server and WHIP Ingress | Accept the device's stream and forward it to authorized viewers. Ingress proxies GAIA's non-transcoding WHIP session to the server. |
| LiveKit Egress | Joins the room to record the publisher or take a snapshot. |
| Media Redis | Private coordination between LiveKit components. The application keeps its own Redis configuration. |
| SeaweedFS | Private, TLS-protected S3 staging. GAIA imports a completed recording into the user's Media Library using its configured object store, then removes the staging object. |

### Before installing

Choose a trusted Linux cluster with a default ReadWriteOnce storage class, a CNI that enforces NetworkPolicy and CPU capacity for media processing. Select the Egress capacity for the workload you intend to run.

| Workload | Configuration |
| --- | --- |
| One recording or snapshot at a time | Use `seaweedfs`. It reserves four CPUs for one Egress worker. |
| One recording and an immediate snapshot on a compact host | Use `seaweedfs` and set the `egress` container's CPU request **and** limit to `"6"` in your deployment overlay. This passed with one synthetic 720p device. |
| One recording and a snapshot on separate workers | Use `seaweedfs-concurrent`. It starts two four-CPU workers against the same LiveKit, Redis and staging store. Allow eight schedulable CPUs for Egress plus capacity for the other services. |

GAIA requests a snapshot as a second participant Egress job. On a four-CPU worker the recording's startup reservation can leave too little capacity to admit that job before the start request times out. The original recording continues. Size for the overlap you need and repeat the [external media check](../../../tests/live/media/README.md) at your expected resolution and load. Two replicas on the same node share its failure domain. [LiveKit Egress CPU admission](https://github.com/livekit/egress/blob/v1.15.0/pkg/stats/monitor.go)

Choose your own media hostname, trusted HTTPS certificate, reachable IPv4 address and GAIA webhook URL. For a LAN installation the hostname, certificate trust and address must work on every participating device. For an internet installation verify that your firewall and any NAT forward the following traffic to the selected edge:

| Entry point | Destination |
| --- | --- |
| HTTPS on 443, `/whip` and its subpaths | `media-ingress:8080`, preserving the request path, method and authorization header |
| WSS/HTTPS on 443, `/rtc` and its subpaths | `media-livekit:7880`, with WebSocket upgrades and the original path |
| UDP 7882 and TCP 7881 | The labeled LiveKit node on the same port. The advertised IP must reach that node. |

A normal HTTPS reverse proxy handles signaling. The ICE media connection needs its own reachable route. A home network behind carrier-grade NAT may need a private network, managed LiveKit or a reachable TURN deployment. Restrictive client networks may require TURN/TLS on 443. This profile tests direct WebRTC and leaves TURN to the operator. Disable request path, query and authorization logging on media routes: the WHIP stream key is in the path. Keep the LiveKit administration API, SeaweedFS, Redis and worker health ports private. [LiveKit networking](https://docs.livekit.io/transport/self-hosting/ports-firewall/)

### Install

A reverse proxy inside the cluster can use the short service names below when it runs in the media namespace. For example, these Caddy routes preserve the path, support WebSocket upgrades and leave the administration routes private. Supply your own hostname in the Caddy environment and arrange certificate issuance and renewal. A node-level proxy needs reachable service addresses instead.

```caddyfile
{$MEDIA_HOST} {
    @whip path /whip /whip/*
    handle @whip {
        reverse_proxy media-ingress:8080
    }
    @rtc path /rtc /rtc/*
    handle @rtc {
        reverse_proxy media-livekit:7880
    }
    handle / {
        respond "LiveKit media" 200
    }
    handle {
        respond 404
    }
}
```

Use a dedicated namespace. Run from the repository root with kubectl, Python 3 and OpenSSL in a POSIX shell. Set `MEDIA_NODE`, `RTC_IP`, `MEDIA_HOST` and `GAIA_WEBHOOK_URL` for your installation. The webhook is GAIA's `/api/v1/realtime-media/livekit/webhook` route, reachable from the cluster. The server signs requests using the LiveKit API key. Select a private directory outside any Git checkout.

```sh
NS=gaia-media
PRIVATE="$HOME/.gaia/media-lab"
kubectl create namespace "$NS"
kubectl label node "$MEDIA_NODE" gaiaframework.com/media-edge=true
python3 gitops/examples/realtime-media/prepare.py \
  --directory "$PRIVATE" --namespace "$NS" --rtc-ip "$RTC_IP" \
  --viewer-url "wss://$MEDIA_HOST" --whip-url "https://$MEDIA_HOST/whip" \
  --webhook-url "$GAIA_WEBHOOK_URL"
kubectl apply --server-side -k "$PRIVATE"
MEDIA_PROFILE=seaweedfs  # choose seaweedfs-concurrent for two workers
kubectl -n "$NS" apply -k "gitops/examples/realtime-media/$MEDIA_PROFILE"
kubectl -n "$NS" wait --for=condition=available deployment \
  -l app.kubernetes.io/part-of=gaia-realtime-media --timeout=5m
kubectl -n "$NS" rollout status deployment/media-seaweedfs
```

Label exactly the node reached by `RTC_IP`. The operator directory contains signing and storage credentials and a local CA key. Keep it private. The generated staging certificate expires after 60 days; the lab CA expires after 90 days. For a long-running installation use your own certificate and secret lifecycle, roll affected pods after rotation and retain CA trust during the transition. The public media hostname needs its own publicly trusted or device-trusted certificate.

### Connect GAIA

On the API and each worker that handles realtime media, use the generated `media-backend` Secret and mount the public CA from `media-staging-trust`. The generated values target the stock GAIA backend configuration. An application with its own config maps these settings into `realtimeMedia` and enables canonical object storage. Pod template fragments for an application in the media namespace:

```yaml
metadata:
  labels:
    gaiaframework.com/media-staging-client: "true"
spec:
  containers:
    - name: api
      envFrom:
        - secretRef: {name: media-backend}
      volumeMounts:
        - {name: media-trust, mountPath: /etc/gaia/realtime-media, readOnly: true}
  volumes:
    - name: media-trust
      configMap: {name: media-staging-trust}
```

Merge those fields with your application's existing settings. If it runs in a separate namespace, deliver only the backend Secret and trust ConfigMap there through your secret manager. Extend `media-staging-access` with a peer containing **both** a namespace selector and the application pod selector. The Redis policy allows only the media workers and server. Use trusted cluster networking for the internal LiveKit HTTP API and webhook, or configure TLS for those hops as well. Keep untrusted workloads out of this namespace.

For Argo CD, put the selected overlay and operator patches in your deployment repo and set the Application destination to the media namespace. Permit Deployments, Services, PVCs and NetworkPolicies there. Install the private configuration through your existing secret delivery mechanism before syncing the workloads. For an existing S3-compatible store, use `base/`, supply the LiveKit config and Redis ACL Secrets, and configure the bucket, credentials and CA trust for Egress and GAIA yourself. With managed LiveKit, configure the provider and recording destination in GAIA and at the provider directly.

### Verify and remove

Run the [external media check](../../../tests/live/media/README.md) from a different network. Then pair a device with a disposable GAIA account, open its live view, request a recording, stop it and open the completed item in Media Library. Confirm it belongs to that account and remains available after the session stops.

To retire a dedicated installation, stop active GAIA sessions and recordings, let GAIA finish importing retained Media, then disable realtime media on the application. Remove the media Argo Application or other reconciler before deleting the media workloads. Deleting an exclusively disposable namespace removes its PVCs. Check the storage class reclaim policy for any retained volumes. Remove dedicated edge routes, DNS, firewall rules, the node label and disposable credentials you created. Production operators should preserve any required data and backups before teardown.
