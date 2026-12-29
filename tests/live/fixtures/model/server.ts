import http, { type ServerResponse } from "node:http";
import { setTimeout as delay } from "node:timers/promises";

const model = "gaia-acceptance";
const text = "GAIA recovery completed.";

function json(res: ServerResponse, status: number, value: unknown) {
  res.writeHead(status, { "content-type": "application/json" });
  res.end(JSON.stringify(value));
}

http.createServer(async (req, res) => {
  if (req.method === "GET" && req.url === "/api/v1/models") {
    return json(res, 200, { models: [{
      key: model, display_name: "GAIA acceptance", type: "llm", max_context_length: 32768,
      capabilities: { vision: false, reasoning: false, trained_for_tool_use: false },
      loaded_instances: [{ config: { context_length: 32768 } }],
    }] });
  }
  if (req.method !== "POST" || req.url !== "/v1/responses") return json(res, 404, {});
  try {
    let raw = "";
    for await (const chunk of req) {
      raw += chunk;
      if (raw.length > 1_000_000) return json(res, 413, {});
    }
    const input = JSON.parse(raw);
    const serialized = JSON.stringify(input.input);
    if (serialized === undefined) return json(res, 400, {});
    const marker = /gaia-recovery-[a-f0-9]{32}/.exec(serialized)?.[0];
    if (marker) {
      console.log(marker);
      await delay(20000);
    }
    const response = {
      id: "resp_gaia_fixture", model, status: "completed", created_at: Math.floor(Date.now() / 1000),
      output: [{ type: "message", role: "assistant", content: [{ type: "output_text", text }] }],
      usage: { input_tokens: 12, output_tokens: 4, total_tokens: 16 },
    };
    if (!input.stream) return json(res, 200, response);
    res.writeHead(200, { "content-type": "text/event-stream" });
    for (const event of [{ type: "response.output_text.delta", delta: text }, { type: "response.completed", response }]) {
      res.write("data: " + JSON.stringify(event) + "\n\n");
    }
    res.end();
  } catch {
    if (!res.headersSent) json(res, 400, {});
    else res.destroy();
  }
}).listen(1234, "0.0.0.0");
