// Run the real builder against a shallow checkout. No backend, cluster or LLM is needed.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";

const [framework, example] = process.argv.slice(2);
if (!framework || !example) throw new Error("Supply the TypeScript root and example-app checkout");
const builder = fileURLToPath(new URL("./build-consumer.mjs", import.meta.url));

function stage(t) {
  const root = mkdtempSync(join(tmpdir(), "mcp-consumer-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const destination = join(root, "consumer");
  const build = (env = process.env) => execFileSync(process.execPath, [builder, framework, example, destination], {
    stdio: "pipe", env,
  });
  return { build, destination, root };
}

test("the qualified example-app supplies a working approval and MCP provider", async t => {
  const { build, destination } = stage(t);
  build();
  const { ExampleLLMProvider, EXAMPLE_PROVIDER_MODEL } = await import(
    pathToFileURL(join(destination, "build/provider.js")).href
  );
  const challenge = "0123456789abcdef0123456789abcdef";
  for (const [prompt, name, expected] of [
    ["approval demo", "approval_required_send_demo_message"],
    [`mcp receipt ${challenge}`, "mcp_fixture__receipt", { challenge }],
    ["personal docs test-id", "user_mcp_call_tool", {
      id: "test-id", name: "microsoft_docs_search", arguments: { query: "Azure Functions triggers" },
    }],
  ]) {
    const calls = [];
    const provider = new ExampleLLMProvider({
      async *execute(request) {
        calls.push(...request.calls);
        yield { kind: "approval_required", event: { type: "approval_required" } };
      },
    });
    const events = provider.getResponseEvents({
      model: EXAMPLE_PROVIDER_MODEL, runId: "test-run", toolExecutionContext: {},
      messages: [{ role: "user", content: [{ type: "text", text: prompt }] }],
      tools: [{ name }],
    });
    const types = [];
    for await (const event of events) types.push(event.type);
    assert.equal(types.at(-1), "approval_required", prompt);
    assert.deepEqual(calls.map(call => call.toolName), [name]);
    if (expected) assert.deepEqual(calls[0].arguments, expected);
  }
});

test("missing pins fail before creating a partial staging directory", t => {
  const { build, destination, root } = stage(t);
  // Give only this child an empty Git object store. Leave the checkout intact.
  assert.throws(() => build({
    ...process.env,
    GIT_OBJECT_DIRECTORY: root,
    GIT_ALTERNATE_OBJECT_DIRECTORIES: "",
    GIT_NO_LAZY_FETCH: "1",
  }), /Missing example-app source .*ExampleLLMProvider\.ts/);
  assert.equal(existsSync(destination), false);
});
