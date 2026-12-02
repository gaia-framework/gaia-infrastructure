// Runs inside the real backend container after the CSI rollout, using its
// federated identity. The synthetic read is the network and identity control.
const { WorkloadIdentityCredential } = require("@azure/identity");
const assert = require("node:assert/strict");

async function verify() {
  const [vault, clientId] = process.argv.slice(2);
  assert.match(vault, /^kv-q[0-9a-f]{10}$/);
  assert.equal(process.env.AZURE_CLIENT_ID, clientId);
  const credential = new WorkloadIdentityCredential();
  const { token } = await credential.getToken("https://vault.azure.net/.default");
  async function read(name) {
    return fetch(`https://${vault}.vault.azure.net/secrets/${name}?api-version=7.4`, {
      headers: { authorization: "Bearer " + token },
      redirect: "error", signal: AbortSignal.timeout(15000)
    });
  }
  const control = await read("gaia-runtime");
  await control.body?.cancel();
  assert.equal(control.status, 200);
  const server = await read("mcp-gateway-tls");
  if (server.status !== 403) {
    await server.body?.cancel();
    throw new Error("unexpected gateway secret read status " + server.status);
  }
  const { error } = await server.json();
  assert.equal(error?.innererror?.code, "ForbiddenByRbac");
  console.log("gaia-runtime 200; gateway secret 403 ForbiddenByRbac");
}
// Keep identity SDK errors, access tokens and all vault values out of diagnostics.
verify().catch(error => { console.error("vault boundary check failed:", error.code ?? error.name); process.exitCode = 1; });
