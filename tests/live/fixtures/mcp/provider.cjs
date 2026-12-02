// Disposable read-only MCP provider. Only the digest is written to the receipt log.
const http = require("node:http");
const { createHash } = require("node:crypto");
const schema = { type: "object", properties: { challenge: { type: "string", pattern: "^[a-f0-9]{32}$" } }, required: ["challenge"], additionalProperties: false };
http.createServer(async (req, res) => {
  if (req.url !== "/mcp" || req.method !== "POST") return res.writeHead(405).end();
  const chunks = [];
  let bytes = 0;
  for await (const chunk of req) {
    bytes += chunk.length;
    if (bytes > 16384) return res.writeHead(413).end();
    chunks.push(chunk);
  }
  try {
    const { id, method, params } = JSON.parse(Buffer.concat(chunks));
    if (id === undefined) return res.writeHead(202).end();
    let result;
    if (method === "initialize") {
      result = { protocolVersion: "2025-11-25", capabilities: { tools: {} }, serverInfo: { name: "receipt-fixture", version: "1" } };
    } else if (method === "tools/list") {
      result = { tools: [{ name: "receipt", description: "Hash a test challenge", inputSchema: schema }] };
    } else if (method === "tools/call" && params.name === "receipt" && /^[a-f0-9]{32}$/.test(params.arguments?.challenge)) {
      const receipt = "mcp-" + createHash("sha256").update(params.arguments.challenge).digest("hex");
      console.log(receipt);
      result = { content: [{ type: "text", text: receipt }] };
    } else {
      return res.writeHead(400).end();
    }
    res.writeHead(200, { "content-type": "application/json" }).end(JSON.stringify({ jsonrpc: "2.0", id, result }));
  } catch {
    res.writeHead(400).end();
  }
}).listen(8080, "0.0.0.0");
