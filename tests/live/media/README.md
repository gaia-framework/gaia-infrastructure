# Verify external device media

Run this on an external workstation against a **disposable** media installation. It uses the GAIA release's actual LiveKit provider, browser SDK and GAIA-issued grants. Two isolated Chromium contexts publish synthetic H.264/Opus and subscribe. The check requires decoded live frames and non-silent audio, starts and stops participant Egress, reads the MP4 from the selected private store over TLS, and requires video and audio to decode during playback. It deletes the unique recording, room and ingress and checks their absence.

1. Install the [media example](../../../gitops/examples/realtime-media/README.md). Use a publicly trusted signaling endpoint or install your private CA in Chromium. Run the viewer on another network. Verify that public WHIP and RTC traffic reaches the media edge directly. Use a dedicated staging bucket and account.
2. On the workstation, install dependencies and build backend-core in a GAIA source checkout matching the release under test. The probe resolves its dependencies from that checkout. Set `GAIA_CHECKOUT` to its absolute path and `MEDIA_TEST_CHROME` to the Chromium/Chrome executable. For SeaweedFS, also set `MEDIA_TEST_CA_FILE` to the staging CA certificate. The test hooks for browser statistics have been exercised with desktop Chrome.
3. Keep the generated `backend.env` private. For administrative API and SeaweedFS access from outside the cluster, open two **loopback-only** kubectl port forwards in separate terminals. Only the test's control requests and storage verification use these forwards.

```sh
kubectl -n "$NS" port-forward svc/media-livekit 15780:7880
kubectl -n "$NS" port-forward svc/media-seaweedfs 15783:8333
```

For Azure Blob, forward only the LiveKit administrative API. Omit the CA and S3 forward variables. Allow the workstation through the storage firewall or connect through its private network. The probe uses the account and container from the generated backend environment.

4. Run from the infrastructure repository with Node 22.18 or newer (native TypeScript support). The test verifies the **cluster service hostname** on the S3 certificate even through the loopback port forward.

```sh
export MEDIA_TEST_API_URL=http://127.0.0.1:15780
export MEDIA_TEST_S3_FORWARD_PORT=15783
node --env-file="$PRIVATE/backend.env" tests/live/media/qualify.ts
```

5. To test overlap, run the same command with `--concurrent-snapshot`. It requests a JPEG as soon as the recording becomes active, decodes the image in Chromium, checks the original recording is still active, stops it and plays its MP4 with audio. A failed snapshot still allows the probe to check recording playback before reporting failure. Stop the port forwards when finished.

6. For application acceptance, enroll a virtual or physical device with a dedicated GAIA account and obtain a viewer grant. Start recording, request a snapshot, verify that same recording is still active, then stop it and play its signed Media Library download. This exercises device authorization and GAIA's import into canonical storage.

### Acceptance coverage

### Recording destinations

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
