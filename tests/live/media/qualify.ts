import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";
import { recordingStore } from "./storage.ts";
import { publish, receivedMedia, subscribe } from "./browser.ts";

// Use the compiled provider and browser SDK versions from the GAIA checkout under test.
function requiredEnv(name: string): string {
  const value = process.env[name];
  assert(value, "Missing environment variable " + name);
  return value;
}

const root = resolve(requiredEnv("GAIA_CHECKOUT"));
const require = createRequire(join(root, "package.json"));
const core = (path: string) => import(pathToFileURL(join(root, "packages/backend-core", path)).href);
const { LiveKitRealtimeMediaProvider } = await core("build/src/modules/realtime-media/infrastructure/providers/livekit/LiveKitRealtimeMediaProvider.js");
const { LiveKitAPI, EgressStatus } = require("livekit-server-sdk");
const chromium: typeof import("puppeteer-core") = require("puppeteer-core");
const env = process.env;

// Validate the generated settings through the stock backend YAML and schema before
// redirecting control traffic through the test workstation's loopback forward.
const { loadConfigObjectFromFiles, createConfigService } = require("@gaia-framework/config");
const { BackendConfigSchema } = await core("build/src/config/schema.js");
const { createAcceptanceAuthEnvironment } = await core("test/acceptance/approvals/support/acceptanceAuthEnvironment.ts");
const backend = loadConfigObjectFromFiles({
  basePath: join(root, "apps/backend"),
  argv: ["--config", "config.yaml"],
  strictFiles: true,
  schema: BackendConfigSchema,
  inheritProcessEnv: false,
  env: {
    ...Object.fromEntries(Object.entries(env).filter(([key]) => key.startsWith("REALTIME_MEDIA_"))),
    ...createAcceptanceAuthEnvironment("https://media-test.example.com"),
    NODE_ENV: "production",
    // The provider probe does not write the permanent Media Library.
    BLOB_STORAGE_ENABLED: "true",
    BLOB_STORAGE_DELIVERY_SIGNING_KEY: randomUUID(),
  },
});
const settings = backend.realtimeMedia;
assert(settings.enabled && settings.provider === "livekit", "Enable the LiveKit realtime media provider");
assert.equal(settings.stagingProvider, requiredEnv("REALTIME_MEDIA_TEMP_STORAGE_PROVIDER"));
assert.equal(settings.staging.bucketOrContainer, requiredEnv("REALTIME_MEDIA_TEMP_STORAGE_BUCKET"));
const apiUrl = new URL(settings.apiUrl);
assert(apiUrl.pathname === "/", "The LiveKit SDK sends requests to /twirp/ at the host root. Remove the API path prefix.");
if (env.MEDIA_TEST_API_FORWARD_PORT) {
  const port = env.MEDIA_TEST_API_FORWARD_PORT;
  assert(/^\d+$/.test(port) && Number(port) > 0 && Number(port) <= 65535, "Invalid API forward port");
  assert(!env.MEDIA_TEST_API_URL, "Select just one API forward");
  assert.equal(apiUrl.protocol, "https:", "Use MEDIA_TEST_API_FORWARD_PORT with a TLS endpoint");
  const { Agent, Pool, buildConnector, setGlobalDispatcher }: typeof import("undici") = require("undici");
  const connect = buildConnector({ ca: await readFile(requiredEnv("MEDIA_TEST_CA_FILE")) });
  // The LiveKit SDK uses fetch. Forward only its API origin and retain SNI and certificate verification.
  setGlobalDispatcher(new Agent({
    factory(origin) {
      if (new URL(origin).origin !== apiUrl.origin) return new Pool(origin);
      return new Pool(origin, {
        connect(options, callback) {
          connect({ ...options, hostname: "127.0.0.1", port, servername: apiUrl.hostname }, callback);
        },
      });
    },
  }));
} else if (env.MEDIA_TEST_API_URL) {
  const forward = new URL(env.MEDIA_TEST_API_URL);
  assert(forward.protocol === "http:" && ["127.0.0.1", "[::1]"].includes(forward.hostname)
    && !forward.username && !forward.password && forward.pathname === "/" && !forward.search && !forward.hash,
    "MEDIA_TEST_API_URL must be a loopback HTTP port forward");
  assert.equal(apiUrl.protocol, "http:", "Use MEDIA_TEST_API_FORWARD_PORT for TLS");
  settings.apiUrl = forward.origin;
}
if (process.argv.includes("--check-config")) {
  console.log("Stock GAIA production media configuration passed:", settings.stagingProvider);
  process.exit(0);
}
const provider = new LiveKitRealtimeMediaProvider(createConfigService(backend), { warn: () => {} });
const api = new LiveKitAPI({ host: settings.apiUrl, apiKey: settings.apiKey, secret: settings.apiSecret });
const storage = await recordingStore(require, settings, requiredEnv);

async function until(description: string, operation: () => Promise<boolean>, timeout = 90000) {
  const deadline = Date.now() + timeout;
  do {
    const result = await operation();
    if (result) return result;
    await sleep(700);
  } while (Date.now() < deadline);
  throw new Error(description + " timed out");
}

async function run() {
  const sessionId = randomUUID();
  const object = { Bucket: settings.staging.bucketOrContainer, Key: "realtime/acceptance/" + sessionId + ".mp4" };
  const browser = await chromium.launch({
    executablePath: env.MEDIA_TEST_CHROME, headless: true,
    args: ["--autoplay-policy=no-user-gesture-required", "--disable-background-timer-throttling",
      "--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows"],
  });
  type MediaSession = { roomId: string; ingressId: string; publisherParticipantId: string; whipUrl: string; whipToken: string };
  let session: MediaSession | undefined;
  let recording: { egressId: string } | undefined;
  const captureId = randomUUID();
  const snapshot = { Bucket: object.Bucket, Key: "realtime/captures/" + captureId + ".jpeg" };
  let snapshotAttempted = false;
  let snapshotFailure;
  try {
    assert((await provider.readiness()).ready, "GAIA provider readiness");
    const live: MediaSession = await provider.provisionSession({ sessionId, sourceId: "synthetic", expiresAt: new Date(Date.now() + 300000) });
    session = live;
    const origin = new URL(live.whipUrl).origin;
    const pub = await (await browser.createBrowserContext()).newPage();
    await pub.goto(origin);
    await pub.evaluate(publish, { whipUrl: session.whipUrl, whipToken: session.whipToken });
    await until("GAIA publisher reconciliation", async () => (await provider.reconcileSession({
      roomId: live.roomId, ingressId: live.ingressId, participantId: live.publisherParticipantId,
    })).publisherConnected);
    console.log("Synthetic WHIP publisher connected");
    const viewer = await (await browser.createBrowserContext()).newPage();
    await viewer.goto(origin);
    await viewer.addScriptTag({ path: join(root, "node_modules/livekit-client/dist/livekit-client.umd.js") });
    const grant = await provider.createViewerGrant({ roomId: session.roomId, sessionId, ttlSeconds: 180 });
    const claims = JSON.parse(Buffer.from(grant.token.split(".")[1], "base64url").toString("utf8")).video;
    assert(claims.canSubscribe && claims.canPublish === false && claims.room === session.roomId);
    await viewer.evaluate(subscribe, { websocketUrl: grant.websocketUrl, token: grant.token });
    const frames = await (await viewer.waitForFunction(receivedMedia, { timeout: 60000 })).jsonValue();
    console.log("Subscribe-only viewer decoded video frames and non-silent audio:", frames);

    const active: { egressId: string } = await provider.startRecording({ roomId: session.roomId, participantId: session.publisherParticipantId,
      objectKey: object.Key, sourceWidth: 320, sourceHeight: 240, framesPerSecond: 15, bitrateBps: 400000 });
    recording = active;
    async function state() {
      const [info] = await api.egress.listEgress({ egressId: active.egressId });
      if (info && info.status > EgressStatus.EGRESS_COMPLETE) throw new Error("Egress terminal failure: " + info.status);
      return info?.status;
    }
    await until("Active recording", async () => await state() === EgressStatus.EGRESS_ACTIVE);
    if (process.argv.includes("--concurrent-snapshot")) {
      snapshotAttempted = true;
      const started = performance.now();
      try {
        const frame = await provider.captureFrame({
          roomId: session.roomId, participantId: session.publisherParticipantId,
          captureId, sourceWidth: 320, sourceHeight: 240,
        });
        assert.equal(frame.objectKey, snapshot.Key);
        assert.equal(await state(), EgressStatus.EGRESS_ACTIVE, "Recording stopped during snapshot");
        const jpeg = await storage.read(snapshot.Key);
        const size = await viewer.evaluate(async (encoded: string) => {
          const bytes = Uint8Array.from(atob(encoded), c => c.charCodeAt(0));
          const image = await createImageBitmap(new Blob([bytes], { type: "image/jpeg" }));
          return [image.width, image.height];
        }, jpeg.toString("base64"));
        assert.deepEqual(size, [320, 240]);
        console.log("JPEG decoded while original recording stayed active", {
          bytes: jpeg.length, milliseconds: Math.round(performance.now() - started),
        });
      } catch (error) {
        snapshotFailure = error;
        console.error("Snapshot failed after", Math.round(performance.now() - started), "ms");
      }
    }
    await sleep(7000);
    await provider.stopRecording(recording.egressId);
    await until("Recording completion", async () => await state() === EgressStatus.EGRESS_COMPLETE);
    const bytes = await storage.read(object.Key);
    assert.equal(bytes.toString("ascii", 4, 8), "ftyp");
    const playback = await viewer.evaluate(async (base64: string) => {
      const data = Uint8Array.from(atob(base64), char => char.charCodeAt(0));
      const video = document.createElement("video");
      video.src = URL.createObjectURL(new Blob([data], { type: "video/mp4" }));
      document.body.append(video);
      await video.play();
      await new Promise<void>((done, fail) => {
        const timer = setTimeout(() => fail(new Error("MP4 playback timeout")), 12000);
        video.ontimeupdate = () => {
          if (video.currentTime >= 2) { clearTimeout(timer); done(); }
        };
      });
      return { seconds: video.duration, frames: video.getVideoPlaybackQuality().totalVideoFrames,
        audioBytes: video.webkitAudioDecodedByteCount };
    }, bytes.toString("base64"));
    assert(playback.frames > 5 && playback.seconds >= 3 && playback.audioBytes > 0);
    console.log("TLS-verified recording played in Chromium", { bytes: bytes.length, ...playback });
    if (snapshotFailure) throw snapshotFailure;
  } finally {
    try {
      if (recording) await provider.stopRecording(recording.egressId);
    } finally {
      try {
        await browser.close();
        if (session) {
          await provider.deleteSession({ roomId: session.roomId, ingressId: session.ingressId });
          assert.equal((await api.room.listRooms([session.roomId])).length, 0);
          assert.equal((await api.ingress.listIngress({ roomName: session.roomId })).length, 0);
        }
      } finally {
        const outputs = [];
        if (recording) outputs.push(object);
        if (snapshotAttempted) outputs.push(snapshot);
        for (const output of outputs) {
          await storage.remove(output.Key);
        }
        storage.close();
      }
    }
  }
}

try {
  await run();
} catch (error) {
  // Never print HTTP request URLs or SDK objects, which can carry publisher grants.
  const message = error instanceof Error ? error.message : "Media qualification failed";
  console.error(message.replace(/(?:https?|wss?):\/\/\S+/gi, "[endpoint]").replace(/eyJ[\w.-]+/g, "[token]"));
  process.exitCode = 1;
}
