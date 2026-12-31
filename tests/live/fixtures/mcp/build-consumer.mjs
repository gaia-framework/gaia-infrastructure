// Stage a private acceptance image using the matching stock backend and the pinned
// example provider. Pin the three source blobs so a fresh example-app history works.
import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import { copyFileSync, mkdirSync, writeFileSync } from "node:fs";
import { resolve, join } from "node:path";

const [framework, example, destination] = process.argv.slice(2);
if (!framework || !example || !destination) throw new Error("Supply Framework checkout, example-app checkout and new output directory");
const sources = [
  { name: "provider", path: "src/llms/example/ExampleLLMProvider.ts", blob: "3b4ea2d3c1528516852407d8422de3733ac71660" },
  { name: "tools", path: "src/tools/tools.ts", blob: "fc0ef40d8bb8a249123f70afb76cf9f355848891" },
  { name: "approvalDemoTool", path: "src/tools/approvalDemoTool.ts", blob: "b91752bd3d925467dbccfeea1d1486810f1acea5" },
];
const ts = createRequire(join(resolve(framework),"package.json"))("typescript");
function compileSource({ name, path, blob }) {
  let source;
  try {
    source = execFileSync("git", ["-C", example, "cat-file", "blob", blob], { encoding: "utf8" });
  } catch (cause) {
    throw new Error(`Missing example-app source ${path} (Git blob ${blob}). Fetch the revision in tests/live/README.md.`, { cause });
  }
  if (name === "provider") {
    const loop = "for await (const event of source)";
    if (!source.includes(loop)) throw new Error("Pinned provider has no coordinator event loop");
    source = 'import { traceReceipt } from "./trace-receipt.mjs";\n' + source.replace(loop,
      "for await (const event of traceReceipt(source, options.runId, initialRoute))");
    const hook = "function routePrompt(prompt: string): RoutedPrompt {";
    if (!source.includes(hook)) throw new Error("Pinned example provider has no expected entry point");
    source = source.replace(hook, hook + `
      const personal = /^personal docs ([a-zA-Z0-9_-]{1,128})$/.exec(prompt);
      if (personal) return { kind: "tools", preToolText: "Requesting documentation.", calls: [{
        providerCallId: "personal-docs", toolName: "user_mcp_call_tool", arguments: { id: personal[1], name: "microsoft_docs_search", arguments: {query: "Azure Functions triggers"} }
      }] };
      const receipt = /^mcp receipt ([a-f0-9]{32})$/.exec(prompt);
      if (receipt) return { kind: "tools", preToolText: "Requesting MCP receipt.", calls: [{
        providerCallId: "fixture-receipt", toolName: "mcp_fixture__receipt", arguments: { challenge: receipt[1] }
      }] };
    `);
  }
  const js = ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ES2022 }}).outputText;
  return { name, js };
}

// Check all pins and insertion points before creating the single-use staging directory.
const compiled = sources.map(compileSource);
const dir = resolve(destination);
mkdirSync(dir, { recursive: false });
mkdirSync(join(dir, "build/telemetry"), { recursive: true });
for (const { name, js } of compiled) {
  writeFileSync(join(dir, "build", name + ".js"), js);
}
copyFileSync(new URL("./trace-receipt.mjs", import.meta.url), join(dir,"build/trace-receipt.mjs"));
writeFileSync(join(dir,"build/package.json"),'{"type":"module"}\n');
writeFileSync(join(dir,"build/telemetry/instrumentation.js"),'// The fixture uses no telemetry exporter.\n');
writeFileSync(join(dir,"build/options.js"),`import {ExampleLLMProvider,exampleProviderContinuationCodec} from "./provider.js";
import {toolSpec} from "./tools.js";
export const options={tools:[toolSpec],llmProviderFactories:[{id:"example-provider",toolApprovals:{continuationCodec:exampleProviderContinuationCodec},create:rt=>new ExampleLLMProvider(rt.toolCalls)}]};
`);
writeFileSync(join(dir,"build/index.js"),`import {createGaiaBackend} from "@gaia-framework/backend-core";
import {options} from "./options.js";
await createGaiaBackend(options).start();
`);
writeFileSync(join(dir,"build/worker.js"),`import {startCombinedWorkers} from "@gaia-framework/backend-core";
import {options} from "./options.js";
await startCombinedWorkers(options);
`);
writeFileSync(join(dir,"Dockerfile"), [
  "ARG BACKEND_IMAGE",
  'FROM ${BACKEND_IMAGE}',
  "WORKDIR /app",
  "USER root",
  "RUN cp /app/apps/backend/config.yaml /app/config.yaml",
  "COPY build/ /app/build/",
  "USER 10001:10001",
  'CMD ["node", "/app/build/index.js"]',
  "",
].join("\n"));
