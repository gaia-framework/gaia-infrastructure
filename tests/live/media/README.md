# Verify external device media

Run this on an external workstation against a **disposable** media installation. It uses the GAIA release's actual LiveKit provider, browser SDK and GAIA-issued grants. Two isolated Chromium contexts publish synthetic H.264/Opus and subscribe. The check requires decoded live frames and non-silent audio, starts and stops participant Egress, reads the MP4 from the selected private store over TLS, and requires video and audio to decode during playback. It deletes the unique recording, room and ingress and checks their absence.

1. Install the [media example](../../../gitops/examples/realtime-media/README.md). Use a publicly trusted signaling endpoint or install your private CA in Chromium. Run the viewer on another network. Verify that public WHIP and RTC traffic reaches the media edge directly. Use a dedicated staging bucket and account.
2. On the workstation, use Node 24 and a Framework source checkout matching the release. Install dependencies with Yarn and run `yarn build:backend-core` in that checkout. The probe imports GAIA's production configuration schema, LiveKit provider, authentication fixture and browser SDK from it. Start a fresh shell without production credentials or inherited `REALTIME_MEDIA_*` variables. The probe reads the stock `apps/backend/config.yaml` with disposable authentication keys.

3. Set `GAIA_CHECKOUT` to the absolute path of that checkout, `MEDIA_TEST_CHROME` to your Chrome executable and `PRIVATE` to the generated operator directory outside Git. Keep `backend.env` private. From the infrastructure checkout, check the configuration before starting any recording.

```sh
export GAIA_CHECKOUT MEDIA_TEST_CHROME
export MEDIA_TEST_CA_FILE="$PRIVATE/ca.crt"
export NODE_EXTRA_CA_CERTS="$MEDIA_TEST_CA_FILE"
node --env-file="$PRIVATE/backend.env" tests/live/media/qualify.ts --check-config
```

4. For the recommended TLS profiles, start the following loopback-only forwards in separate terminals. The viewer and publisher still use the external media edge. The probe preserves the cluster hostnames for certificate verification.

```sh
kubectl -n "$NS" port-forward svc/media-livekit 15780:8443
# SeaweedFS only
kubectl -n "$NS" port-forward svc/media-seaweedfs 15783:8333
```

5. Run the probe. For Azure Blob, omit the S3 forward and `MEDIA_TEST_S3_FORWARD_PORT`. Allow the workstation through the storage firewall or use a private route. The probe uses the same storage account and container as GAIA.

```sh
export MEDIA_TEST_API_FORWARD_PORT=15780
export MEDIA_TEST_S3_FORWARD_PORT=15783  # SeaweedFS only
node --env-file="$PRIVATE/backend.env" tests/live/media/qualify.ts
```

For a pre-existing HTTP profile, forward `15780:7880` and set `MEDIA_TEST_API_URL=http://127.0.0.1:15780` instead of `MEDIA_TEST_API_FORWARD_PORT`. Skip the CA exports for an HTTP profile with Azure Blob. With your own reachable HTTPS API, omit both API forward variables and configure CA trust on the workstation. The configuration check rejects path prefixes in `REALTIME_MEDIA_API_URL`. Your private LiveKit host must serve `/twirp/` directly.

6. To test overlap, run the same command with `--concurrent-snapshot`. It requests a JPEG as soon as the recording becomes active, decodes the image in Chromium, checks the original recording is still active, stops it and plays its MP4 with audio. A failed snapshot still allows the probe to check recording playback before reporting failure. Stop the port forwards when finished.

7. For application acceptance, enroll a virtual or physical device with a dedicated GAIA account and obtain a viewer grant. Start recording, request a snapshot, verify that same recording is still active, then stop it and play its signed Media Library download. This exercises device authorization and GAIA's import into canonical storage.

### Check the result

Wait for the process to exit. The playback message comes before cleanup. Exit code `0` means the requested checks completed. A failed recording or cleanup returns a nonzero exit code. Node can return `13` if an awaited operation is still pending when the event loop empties. This does not impose a timeout on running services.

After an interrupted or incomplete run, check the disposable LiveKit installation for a remaining recording, ingress or room. Check the staging bucket or container for the run’s MP4 and optional JPEG before repeating the test.

### Acceptance coverage

On December 21, 2026, both TLS overlays ran on disposable single-node Kubernetes with one six-CPU Egress worker. The external browser check used the stock GAIA v1.15.0 configuration and verified live video and audio, a JPEG while recording remained active, MP4 playback with audio and temporary object deletion. The separate application check used the released backend image and PostgreSQL with a WebSocket-enrolled virtual Pi. Two viewer grants, signed webhook processing and signed Media Library playback passed for both stores. The browser used synthetic 720p video and a tone. No physical camera or TURN relay was involved.

| Temporary destination | Provider recording | Signed library recording | Snapshot during recording |
| --- | ---: | ---: | ---: |
| SeaweedFS | 269,442 bytes | 180,467 bytes | 1024 × 576 |
| Azure Blob | 272,090 bytes | 173,673 bytes | 1024 × 576 |

For both profiles an unrelated pod could not reach the administrative or signaling ports. The labeled API client reached 8443 and was denied 7880. The public edge returned 404 for the administrative route. The signed callback used a cluster-local HTTP webhook.

For compatibility, the Azure deployment was rolled back to the original `base` profile with its HTTP listener. The original signed downloads matched byte for byte after the rollout with the saved library files on a PVC. A new recording and snapshot also passed. With `seaweedfs-concurrent`, the provider probe passed using the previous generator's credentials after renaming only the storage settings.

### Earlier recording checks

The same single-worker Egress deployment (six CPUs) was exercised with Chromium outside the cluster's network on November 25, 2026. Each run published synthetic WHIP audio/video, subscribed with a viewer grant, captured a JPEG during an active recording, played the MP4 with decoded audio and video, and verified object deletion.

| Private recording destination | Concurrent JPEG | Browser playback |
| --- | ---: | --- |
| SeaweedFS over TLS | 2,065 bytes | 275,109-byte MP4, 13.97 s |
| Azure Blob Storage | 2,082 bytes | 281,967-byte MP4, 14.16 s |

For Azure, one Terraform deployment created an account and the first private container. A second deployment added a differently named container to that existing account. GAIA and Egress used the second container. A separate application test enrolled a virtual Pi with a browser-backed synthetic publisher, issued two viewer grants, and produced a ready recording and a JPEG in Media Library. Chromium downloaded the recording through GAIA's signed URL and played the 135,896-byte file. These checks used public WebRTC and an Azure Storage service endpoint for the workload subnet.

### SeaweedFS deployment and worker capacity

On November 25, 2026, the single-node Kubernetes example ran on a disposable Azure Linux VM. Chrome on a separate residential network published through public HTTPS WHIP and received live video and tone through public WSS/WebRTC. The retrieved 185,762-byte MP4 played with both decoded video and audio.

A WebSocket-enrolled virtual Pi used a stock GAIA backend, received two viewer grants, and produced a ready recording and JPEG snapshot in GAIA Media Library. Chrome fetched the recording through its signed Media URL and played the 1,238,990-byte file. GAIA accepted signed callbacks. The staging bucket was empty afterward. An unrelated pod could resolve the services but could not open connections to Redis or to SeaweedFS S3 and master ports.

The overlap rehearsal used LiveKit Egress v1.15.0 with the default admission settings. Both operations request participant Egress. While the first job held its startup reservation the four-CPU worker reported 1.2 CPUs available against 2 required and declined the second job. Two immediate requests timed out at five seconds each. The original MP4 remained playable. A separate snapshot requested 20 seconds into the recording succeeded on that same worker. A delayed success therefore does not establish immediate capacity. [Egress admission code](https://github.com/livekit/egress/blob/v1.15.0/pkg/stats/monitor.go) · [Default CPU costs](https://github.com/livekit/egress/blob/v1.15.0/pkg/config/service.go)

| Egress resources | External Chromium provider test, immediate snapshot | Stock GAIA API, 720p virtual Pi |
| --- | --- | --- |
| One worker, 4 CPUs | Timeout reproduced twice. Recording completed and played. | Previous overlapping request returned HTTP 500. |
| One worker, 6 CPUs | JPEG decoded and MP4 with audio played. | 1024×576 JPEG in 7.4 s. Recording stayed active. Signed 3,025,324-byte MP4 played. |
| Two workers, 4 CPUs each | JPEG decoded and MP4 with audio played. Logs showed the overlapping jobs on separate workers. | 1024×576 JPEG in 8.0 s. Recording stayed active. Signed 3,343,144-byte MP4 played. |
| One worker, 8 CPUs | JPEG decoded and MP4 with audio played. | Provider test only. |

The GAIA times include completing and importing the snapshot. The five-second timeout applied to starting the provider job. The staging bucket was empty at teardown. These measurements cover one recording and one snapshot, with a synthetic source and a direct WebRTC path. Higher loads, TURN-only networks and physical capture hardware need their own checks.
