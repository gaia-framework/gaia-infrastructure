// Rehearsal consumer only. Correlate an actual gateway socket error with the
// single fixture tool being executed. Only the known destination and error code are used.
import { AsyncLocalStorage } from "node:async_hooks";
import { createHash } from "node:crypto";
import { subscribe } from "node:diagnostics_channel";

const active = new AsyncLocalStorage();
subscribe("http.client.request.created", ({ request }) => {
  const trace = active.getStore();
  if (!trace || request.protocol !== "https:" || request.method !== "POST" ||
      request.getHeader("host") !== "mcp-gateway:8443" || request.path !== "/v1/execute") return;
  request.once("error", error => {
    if (["ECONNREFUSED", "ECONNRESET", "ETIMEDOUT"].includes(error.code)) {
      console.info(`fixture-gateway-failure ${trace.runId} ${trace.receipt} ${error.code}`);
    }
  });
});

export async function* traceReceipt(source, runId, route) {
  const call = route?.calls?.[0];
  const challenge = call?.arguments?.challenge;
  if (route?.calls?.length !== 1 || call.toolName !== "mcp_fixture__receipt" ||
      !/^[a-f0-9]{32}$/.test(challenge)) {
    yield* source;
    return;
  }
  const receipt = "mcp-" + createHash("sha256").update(challenge).digest("hex");
  const iterator = source[Symbol.asyncIterator]();
  try {
    for (;;) {
      const event = await active.run({ runId, receipt }, () => iterator.next());
      if (event.done) return;
      yield event.value;
    }
  } finally {
    await iterator.return?.();
  }
}
