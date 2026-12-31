// Run on stdin from the GAIA API working directory to use its installed ioredis.
const Redis = require("ioredis");
const { randomUUID } = require("node:crypto");
const { existsSync } = require("node:fs");
const { setTimeout: delay } = require("node:timers/promises");

function connectOptions() {
  const [marker, duration, policy] = process.argv.slice(2);
  const seconds = Number(duration);
  if (!/^[a-f0-9]{32}$/.test(marker) || !Number.isInteger(seconds) || seconds < 5 || seconds > 3600) {
    throw new Error("Supply a 32-character hexadecimal rehearsal ID and a duration between 5 and 3600 seconds");
  }
  const url = new URL(process.env.REDIS_URL!);
  const clustered = policy === "OSSCluster";
  if ((!clustered && policy !== "EnterpriseCluster") || url.protocol !== "rediss:" ||
      process.env.REDIS_MODE !== (clustered ? "cluster" : "standalone") || !process.env.REDIS_PASSWORD) {
    throw new Error("TLS credentials and the matching policy/client mode are required");
  }
  const options = {
    password: process.env.REDIS_PASSWORD,
    tls: { servername: url.hostname },
    connectTimeout: 5000,
    commandTimeout: 4000,
    maxRetriesPerRequest: 1,
    enableOfflineQueue: false,
  };
  const endpoint = { host: url.hostname, port: Number(url.port) };
  const client = clustered ? new Redis.Cluster([endpoint], {
    lazyConnect: true,
    dnsLookup: (address: string, callback: (err: null, result: string) => void) => callback(null, address),
    redisOptions: options,
    enableOfflineQueue: false,
  }) : new Redis({ ...options, ...endpoint, lazyConnect: true });
  return { client, marker, policy, seconds };
}

async function observe() {
  const { client, marker, policy, seconds } = connectOptions();
  client.on("error", () => {});
  const prefix = "{gaia-amr-" + marker + "}:";
  const value = randomUUID();
  let samples = 0, errors = 0;
  let lastOK = false;
  try {
    await client.connect();
    if (await client.set(prefix + "sentinel", value, "EX", seconds + 300, "NX") !== "OK") {
      throw new Error("Unexpected existing sentinel");
    }
    const deadline = Date.now() + seconds * 1000;
    do {
      lastOK = false;
      const unavailable = Symbol();
      let stored: string | null | symbol = unavailable;
      try {
        stored = await client.get(prefix + "sentinel");
        await client.set(prefix + "heartbeat", String(samples), "EX", 90);
        lastOK = true;
      } catch { errors++; }
      if (stored !== unavailable && stored !== value) throw new Error("Previously acknowledged sentinel missing or changed");
      if (lastOK && ++samples === 1) console.log("AMR probe ready");
      if (existsSync("/tmp/gaia-amr-" + marker + ".done")) break;
      await delay(1000);
    } while (Date.now() < deadline);
    console.log(JSON.stringify({ policy, samples, errors, lastOK }));
    if (!lastOK || samples < 2) throw new Error("Redis data plane did not finish healthy");
  } finally {
    client.disconnect();
  }
}

observe().catch((error: Error) => {
  console.error(error.message);
  process.exitCode = 1;
});
