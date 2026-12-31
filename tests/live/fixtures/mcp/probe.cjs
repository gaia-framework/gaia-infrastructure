// Read a disposable client identity from the current pod. Print only test results.
const assert = require("node:assert/strict");
const { createHash, randomBytes } = require("node:crypto");
const fs = require("node:fs");
const https = require("node:https");
const net = require("node:net");

function tcp(host, port) {
  return new Promise((resolve, reject) => {
    const socket = net.connect(port, host);
    socket.setTimeout(2500, () => socket.destroy(new Error("timed out")));
    socket.on("error", reject);
    socket.on("connect", () => { socket.end(); resolve(); });
  });
}
function post(body, identity = true) {
  return new Promise((resolve, reject) => {
    const request = https.request("https://mcp-gateway:8443/v1/execute", {
      method: "POST", minVersion: "TLSv1.3", agent: false, ca: fs.readFileSync("/run/tls/server-ca.pem"),
      ...(identity ? { cert: fs.readFileSync("/run/tls/backend.pem"), key: fs.readFileSync("/run/tls/backend-key.pem") } : {}),
      headers: { "content-type": "application/json" }
    }, res => {
      let data = "";
      res.on("data", chunk => data += chunk);
      res.on("end", () => resolve({ status: res.statusCode, data }));
    });
    request.setTimeout(15000, () => request.destroy(new Error("timed out")));
    request.on("error", reject);
    request.end(JSON.stringify(body));
  });
}
async function waitForControl() {
  // Endpoints can take a moment to propagate after the probe's Service is created.
  for (let attempt = 1; ; attempt++) {
    try {
      await tcp("mcp-denied", 8080);
      return;
    } catch (error) {
      if (attempt === 20) throw error;
      await new Promise(resolve => setTimeout(resolve, 500));
    }
  }
}

async function run(mode) {
  if (mode === "control") {
    await waitForControl();
  } else if (mode === "unrelated") {
    await assert.rejects(tcp("mcp-gateway",8443), /timed out/);
  } else if (mode === "gateway-egress") {
    await tcp("mcp-fixture",8080);
    await assert.rejects(tcp("mcp-denied",8080), /timed out/);
  } else if (mode === "wrong") {
    assert.equal((await post({})).status,403);
  } else if (mode === "untrusted") {
    await assert.rejects(post({}), /alert|reset|hang up/i);
  } else if (mode === "authorized") {
    assert.equal((await post({})).status,400);
    await assert.rejects(post({}, false), /alert|reset|hang up/i);
    const request = { owner: "acceptance", connection: "fixture", custom: false, endpoint: { type: "http", url: "http://mcp-fixture:8080/mcp" } };
    const list = await post({ ...request, operation: { method: "list" } });
    assert.equal(list.status,200);
    assert.ok(list.data.includes('"receipt"'));
    const challenge = randomBytes(16).toString("hex");
    const result = await post({ ...request, operation: { method: "call", name: "receipt", arguments: {challenge} } });
    assert.equal(result.status,200);
    const receipt = "mcp-" + createHash("sha256").update(challenge).digest("hex");
    assert.ok(result.data.includes(receipt));
    console.log(receipt);
  } else { throw new Error("unknown test"); }
  console.log(mode, "passed");
}
run(process.argv[2]).catch(error => { console.error(error.message); process.exitCode=1; });
